// Restart and shutdown on the Activity page (G7.5; docs/UI.md, "Restart and
// shutdown"; ADR 0011 B4, B6; ADR 0014 S3): the card, the native modal dialog
// and its focus rules, the waiting list, the one request without a password (the
// administration mode is the proof), every refusal as one sentence, the status
// view that asks only /healthz, both languages, and the power scenarios of the
// development mode.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import Activity from './Activity.svelte';
import ActivityPower from './ActivityPower.svelte';
import PowerStatus from './PowerStatus.svelte';
import App from '../App.svelte';
import { fmt, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { forgetSession, onSessionLost } from '../lib/session';
import { onPowerAccepted } from '../lib/power';
import { powerCodes } from '../lib/powerErrors';
import { everyWaitingKind, powerState } from '../lib/power.fixtures';
import { piMetrics } from '../lib/metrics.fixtures';
import { noAction, sampleList } from '../lib/services.fixtures';
import { signedIn } from '../lib/session.fixtures';
import { installServicesMock } from '../dev/servicesMock';
import { FakeEventSource } from '../lib/eventsource.fake';

// jsdom has no showModal and close. The stand-in sets and removes the open
// attribute as a browser does; the focus trap is the browser's and is not
// tested here (docs/UI.md, Verification status).
const dialogCalls: string[] = [];
beforeAll(() => {
  const proto = HTMLDialogElement.prototype as unknown as { showModal: () => void; close: () => void };
  proto.showModal = function (this: HTMLDialogElement) {
    dialogCalls.push('showModal');
    this.setAttribute('open', '');
  };
  proto.close = function (this: HTMLDialogElement) {
    dialogCalls.push('close');
    this.removeAttribute('open');
    this.dispatchEvent(new Event('close'));
  };
});

// ---- a fake server with plain response objects ----

type Reply = { status: number; body?: unknown } | 'network' | Promise<{ status: number; body?: unknown } | 'network'>;
type Handler = (body: Record<string, unknown>) => Reply;

let routes: Record<string, Handler>;
let calls: { key: string; body: string }[];

const ok = (body: unknown, status = 200) => ({ status, body });
const err = (status: number, code: string, extra: Record<string, unknown> = {}) => ({
  status,
  body: { error: { code, message: 'English server text that must not be shown', recovery: 'x', correlation_id: '0123456789abcdef', ...extra } },
});

function respond(r: { status: number; body?: unknown } | 'network'): Response {
  if (r === 'network') throw new TypeError('offline');
  return {
    ok: r.status >= 200 && r.status < 300,
    status: r.status,
    headers: new Headers(),
    json: async () => {
      if (r.body === undefined) throw new SyntaxError('no body');
      return structuredClone(r.body);
    },
  } as unknown as Response;
}

function serve(table: Record<string, Handler>): void {
  routes = table;
  calls = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit = {}) => {
      const key = `${init.method ?? 'GET'} ${url}`;
      const raw = typeof init.body === 'string' ? init.body : '';
      calls.push({ key, body: raw });
      const h = routes[key];
      return respond(h ? await h(raw ? (JSON.parse(raw) as Record<string, unknown>) : {}) : err(404, 'not_found'));
    }),
  );
}

const STATE = 'GET /api/v1/power';
const POST = 'POST /api/v1/power';
const HEALTH = 'GET /healthz';
const METRICS = 'GET /api/v1/metrics';
const HOST = { name: 'oarfish-test', address: '192.0.2.10' };
const named = (key: 'pwrRebootTitle' | 'pwrPoweroffTitle' | 'pwrRebootHeading' | 'pwrOffHeading') => fmt(key, { host: 'oarfish-test (192.0.2.10)' });
const short = (key: 'pwrRebootBody' | 'pwrPoweroffBody' | 'pwrPoweroffAfter' | 'pwrDuringPoweroff' | 'pwrAfterPoweroff' | 'pwrAfterReboot' | 'pwrRebootLate') => fmt(key, { host: 'oarfish-test' });
// The address of the default route of the synthetic metrics.
const withHost = () => {
  const m = structuredClone(piMetrics);
  m.network.find((n) => n.name === m.routing!.ipv4.interface)!.ipv4 = ['192.0.2.10'];
  return ok(m);
};
const count = (key: string) => calls.filter((c) => c.key === key).length;
const submitDialog = async () => fireEvent.submit(confirmButton().form!);

async function flush(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  await vi.advanceTimersByTimeAsync(0);
}

async function openCard(extra: Record<string, Handler> = {}, state = powerState()): Promise<void> {
  serve({ [STATE]: () => ok(state), [METRICS]: withHost, ...extra });
  render(ActivityPower);
  await flush();
}

const byTestId = (id: string) => screen.getByTestId(id);
const text = (el: Element | null) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const dialog = () => byTestId('pwr-dialog') as HTMLDialogElement;
const confirmButton = () => byTestId('pwr-confirm') as HTMLButtonElement;

async function openDialog(which: 'reboot' | 'poweroff' = 'reboot'): Promise<void> {
  await fireEvent.click(byTestId(`pwr-open-${which}`));
  await flush();
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] });
  vi.setSystemTime(new Date('2026-11-25T10:00:00Z'));
  dialogCalls.length = 0;
  adoptAdmin({ open: true, remaining_seconds: 900 }); // the mode is open: the click is the action
});
afterEach(() => {
  cleanup();
  forgetSession();
  clearAdmin();
  setLang('de');
  vi.useRealTimers();
  vi.unstubAllGlobals();
  location.hash = '';
});

describe('restart and shutdown card', () => {
  it('one named section with its h2 and two native buttons; GET /api/v1/power once on opening, nothing else', async () => {
    await openCard();
    const card = byTestId('pwr-card');
    expect(card.querySelector('h2')?.textContent).toContain(t.pwrHeading);
    expect(text(byTestId('pwr-open-reboot'))).toBe(t.pwrReboot);
    expect(text(byTestId('pwr-open-poweroff'))).toBe(t.pwrPoweroff);
    for (const b of card.querySelectorAll('button')) {
      expect(b.getAttribute('type')).toBe('button');
      expect((b as HTMLButtonElement).disabled).toBe(false);
    }
    expect(calls.map((c) => c.key)).toEqual([STATE]);
    expect(dialog().hasAttribute('open')).toBe(false);
  });

  it('on the Activity page: above the services, one h1 on the page', async () => {
    serve({ 'GET /api/v1/services': () => ok(sampleList()), 'GET /api/v1/services/action': () => ok(noAction), [STATE]: () => ok(powerState()) });
    render(Activity);
    await flush();
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    const page = byTestId('activity');
    const services = page.querySelector('[aria-labelledby="services-heading"]')!;
    const power = byTestId('pwr-card');
    expect(services.compareDocumentPosition(power) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy();
  });

  it('broker unavailable: the notice, both buttons disabled, a click opens nothing and sends nothing', async () => {
    await openCard({}, powerState([], false));
    expect(text(byTestId('pwr-broker-missing'))).toBe(t['pwrErr.unavailable']);
    for (const id of ['pwr-open-reboot', 'pwr-open-poweroff']) expect((byTestId(id) as HTMLButtonElement).disabled).toBe(true);
    await fireEvent.click(byTestId('pwr-open-reboot'));
    await flush();
    expect(dialogCalls).toEqual([]);
    expect(calls.map((c) => c.key)).toEqual([STATE]);
  });
});

describe('restart and shutdown dialog', () => {
  it('reboot: a native modal dialog with the host name and address, two sentences and the admin line; the focus is on the title', async () => {
    await openCard();
    const opener = byTestId('pwr-open-reboot');
    opener.focus();
    await openDialog('reboot');
    expect(dialogCalls).toEqual(['showModal']);
    const d = dialog();
    expect(d.tagName).toBe('DIALOG');
    expect(d.hasAttribute('open')).toBe(true);
    const title = d.querySelector('h2')!;
    expect(title.textContent).toBe(named('pwrRebootTitle'));
    expect(d.getAttribute('aria-labelledby')).toBe(title.id);
    expect(document.activeElement).toBe(title);
    expect(text(byTestId('pwr-body'))).toBe(short('pwrRebootBody'));
    expect(text(byTestId('pwr-tunnel'))).toBe(`${t.pwrRebootAfter} ${t.pwrTunnel}`);
    expect(text(byTestId('pwr-permission'))).toBe(t.pwrPermission);
    expect(d.querySelector('dl')).toBeNull();
    expect(text(confirmButton())).toBe(t.pwrReboot);
  });

  it('shutdown: its own title, body and confirm button', async () => {
    await openCard();
    await openDialog('poweroff');
    expect(dialog().querySelector('h2')!.textContent).toBe(named('pwrPoweroffTitle'));
    expect(text(byTestId('pwr-body'))).toBe(short('pwrPoweroffBody'));
    expect(text(byTestId('pwr-tunnel'))).toBe(`${short('pwrPoweroffAfter')} ${t.pwrTunnel}`);
    expect(text(confirmButton())).toBe(t.pwrPoweroff);
  });

  it('no password field: the click on the confirm button is the action, the mode is the proof', async () => {
    await openCard();
    await openDialog();
    expect(dialog().querySelector('input')).toBeNull();
    expect(screen.queryByLabelText(/Passwort|Password/)).toBeNull();
    expect(dialog().querySelector('[role="button"], [tabindex]:not([tabindex="-1"]), select')).toBeNull();
  });

  it('the waiting list is read when the dialog opens; nothing is said while it loads or when nothing waits', async () => {
    let release!: () => void;
    await openCard({ [STATE]: () => (count(STATE) === 1 ? ok(powerState()) : new Promise((r) => (release = () => r(ok(powerState()))))) });
    await openDialog();
    expect(count(STATE)).toBe(2);
    expect(text(byTestId('pwr-waiting'))).toBe('');
    release();
    await flush();
    expect(text(byTestId('pwr-waiting'))).toBe('');
  });

  it('the waiting list names every kind in words, an unknown one neutrally, never the raw word', async () => {
    const items = [...everyWaitingKind(), { kind: '<img src=x onerror=alert(1)>' }];
    await openCard({}, powerState(items));
    await openDialog();
    const lis = [...byTestId('pwr-waiting').querySelectorAll('li')].map((li) => li.textContent);
    expect(lis).toEqual([
      t['pwrWait.update_staged'],
      t['pwrWait.update_running'],
      t['pwrWait.service_action_running'],
      fmt('pwrWait.other_sessions.many', { count: 2 }),
      fmt('pwrWait.other_views.many', { count: 3 }),
      t['pwrWait.other'],
      t['pwrWait.other'],
    ]);
    expect(dialog().querySelector('img')).toBeNull();
    expect(text(dialog())).not.toContain('future_kind');
    expect(text(dialog())).not.toContain('onerror');
  });

  it('the waiting list could not be read: says so, and the dialog still works', async () => {
    await openCard({ [STATE]: () => (count(STATE) === 1 ? ok(powerState()) : 'network'), [POST]: () => ok({ schema_version: 1, accepted: true }) });
    await openDialog();
    expect(text(byTestId('pwr-waiting'))).toContain(t.pwrWaitingError);
    expect(confirmButton().disabled).toBe(false);
  });

  it('the confirm button is enabled, and disabled while the request runs; a second submit sends nothing', async () => {
    let release!: () => void;
    await openCard({ [POST]: () => new Promise((r) => (release = () => r(err(409, 'busy')))) });
    await openDialog();
    expect(confirmButton().disabled).toBe(false);
    await submitDialog();
    await flush();
    expect(confirmButton().disabled).toBe(true);
    expect(text(confirmButton())).toBe(t.pwrWorking);
    expect((byTestId('pwr-cancel') as HTMLButtonElement).disabled).toBe(true);
    await submitDialog();
    await flush();
    expect(count(POST)).toBe(1);
    release();
    await flush();
    expect(confirmButton().disabled).toBe(false);
    expect(text(byTestId('pwr-error'))).toBe(t['pwrErr.busy']);
  });

  it('Abbrechen and Escape close it and give the focus back to the button that opened it', async () => {
    await openCard();
    for (const [which, how] of [
      ['reboot', 'cancel'],
      ['poweroff', 'escape'],
      ['reboot', 'native-cancel'],
    ] as const) {
      const opener = byTestId(`pwr-open-${which}`);
      opener.focus();
      await openDialog(which);
      if (how === 'cancel') await fireEvent.click(byTestId('pwr-cancel'));
      else if (how === 'escape') await fireEvent.keyDown(dialog(), { key: 'Escape' });
      else await fireEvent(dialog(), new Event('cancel', { cancelable: true }));
      await flush();
      expect(dialog().hasAttribute('open'), how).toBe(false);
      expect(document.activeElement, how).toBe(opener);
    }
    expect(count(POST)).toBe(0);
  });

  it('Escape does nothing while the request runs', async () => {
    let release!: () => void;
    await openCard({ [POST]: () => new Promise((r) => (release = () => r(err(409, 'busy')))) });
    await openDialog();
    await submitDialog();
    await flush();
    await fireEvent.keyDown(dialog(), { key: 'Escape' });
    await flush();
    expect(dialog().hasAttribute('open')).toBe(true);
    release();
    await flush();
    expect(dialog().hasAttribute('open')).toBe(true);
  });

  it('sends the action alone in one request, closes and reports accepted', async () => {
    const accepted = vi.fn();
    const off = onPowerAccepted(accepted);
    await openCard({ [POST]: () => ok({ schema_version: 1, accepted: true }) });
    await openDialog('poweroff');
    await submitDialog();
    await flush();
    expect(calls.filter((c) => c.key === POST).map((c) => JSON.parse(c.body))).toEqual([{ action: 'poweroff' }]);
    expect(dialog().hasAttribute('open')).toBe(false);
    expect(accepted.mock.calls).toEqual([['poweroff', HOST]]);
    off();
  });

  it('every refusal is one sentence in the dialog; the dialog stays open', async () => {
    const cases: [ReturnType<typeof err> | 'network', string][] = [
      [err(429, 'rate_limited', { retry_after_seconds: 37 }), fmt('errorRateLimitedSeconds', { seconds: 37 })],
      ...powerCodes.filter((c) => c !== 'admin_required').map((c) => [err(c === 'unavailable' ? 503 : 409, c), t[`pwrErr.${c}`]] as [ReturnType<typeof err>, string]),
      [err(403, 'csrf_failed'), t['updErr.request_rejected']],
      [err(502, 'something_new'), t.errorGeneric],
      ['network', t.errorNetwork],
    ];
    for (const [reply, sentence] of cases) {
      cleanup();
      await openCard({ [POST]: () => reply });
      await openDialog();
      await submitDialog();
      await flush();
      const e = byTestId('pwr-error');
      expect(text(e)).toBe(sentence);
      expect(e.getAttribute('role')).toBe('alert');
      expect(dialog().hasAttribute('open')).toBe(true);
      expect(document.activeElement).toBe(dialog().querySelector('h2'));
      expect(text(dialog())).not.toContain('English server text');
    }
  });

  it('unavailable from the route also disables the buttons of the card', async () => {
    await openCard({ [POST]: () => err(503, 'unavailable') });
    await openDialog();
    await submitDialog();
    await flush();
    await fireEvent.click(byTestId('pwr-cancel'));
    await flush();
    expect(byTestId('pwr-broker-missing')).toBeTruthy();
    expect((byTestId('pwr-open-reboot') as HTMLButtonElement).disabled).toBe(true);
  });

  it('a 401 takes the existing session-loss path', async () => {
    const lost = vi.fn();
    const off = onSessionLost(lost);
    await openCard({ [POST]: () => err(401, 'unauthenticated') });
    await openDialog();
    await submitDialog();
    await flush();
    expect(lost).toHaveBeenCalledWith('expired');
    off();
  });

  it('nothing of a password or a grant is requested, stored or shown: one POST with the action only', async () => {
    await openCard({ [POST]: () => err(409, 'busy') });
    await openDialog();
    await submitDialog();
    await flush();
    await fireEvent.click(byTestId('pwr-cancel'));
    await flush();
    expect(calls.filter((c) => c.key === POST).map((c) => c.body)).toEqual(['{"action":"reboot"}']);
    expect(JSON.stringify({ ...localStorage })).not.toMatch(/grant|password/i);
    expect(JSON.stringify({ ...sessionStorage })).not.toMatch(/grant|password/i);
    expect(document.body.innerHTML).not.toMatch(/current_password|type="password"/);
  });

  it('works without a native showModal (an older browser): the open attribute instead', async () => {
    const proto = HTMLDialogElement.prototype as unknown as Record<string, unknown>;
    const saved = { showModal: proto.showModal, close: proto.close };
    delete proto.showModal;
    delete proto.close;
    try {
      await openCard();
      await openDialog();
      expect(dialog().hasAttribute('open')).toBe(true);
      await fireEvent.click(byTestId('pwr-cancel'));
      await flush();
      expect(dialog().hasAttribute('open')).toBe(false);
    } finally {
      Object.assign(proto, saved);
    }
  });

  it('English: the same dialog in the other language', async () => {
    setLang('en');
    await openCard({}, powerState([{ kind: 'update_staged' }]));
    await openDialog('poweroff');
    expect(dialog().querySelector('h2')!.textContent).toBe('Shut down oarfish-test (192.0.2.10)?');
    expect(text(byTestId('pwr-tunnel'))).toBe('Until then oarfish-test cannot be reached. If you are connected through an SSH tunnel, set it up again afterwards.');
    expect(text(byTestId('pwr-waiting'))).toContain('A prepared update will be discarded.');
    expect(text(confirmButton())).toBe('Shut down');
  });
});

describe('power status view', () => {
  function healthSequence(seq: (boolean | 'hang')[]): void {
    let i = 0;
    serve({
      [HEALTH]: () => {
        const v = seq[Math.min(i++, seq.length - 1)];
        return v === 'hang' ? new Promise(() => {}) : v ? ok({ status: 'ok' }) : 'network';
      },
    });
  }
  const statusText = () => text(byTestId('pwr-status-text'));
  const phase = () => byTestId('pwr-status').getAttribute('data-phase');
  const heading = () => screen.getByRole('heading', { level: 1 }).textContent;
  const view = (action: 'reboot' | 'poweroff', open = vi.fn()) => ({ open, ...render(PowerStatus, { action, host: HOST, open }) });

  it('restart: named heading with the focus, seconds left; /healthz every 3 s; back after a failure opens the sign-in', async () => {
    healthSequence([true, false, false, true]);
    const { open } = view('reboot');
    await flush();
    expect(heading()).toBe(named('pwrRebootHeading'));
    expect(document.activeElement).toBe(screen.getByRole('heading', { level: 1 }));
    expect(screen.getAllByRole('status')).toHaveLength(1);
    expect(byTestId('pwr-status-text').getAttribute('aria-live')).toBe('polite');
    expect(text(byTestId('pwr-status-tunnel'))).toBe(t.pwrTunnel);
    expect(statusText()).toBe(t.pwrRebootAfter);
    expect(text(byTestId('pwr-status-left'))).toBe(fmt('pwrSecondsLeft', { seconds: 120 }));
    await flush(3000);
    expect(count(HEALTH)).toBe(1); // answered: not restarted yet
    expect(text(byTestId('pwr-status-left'))).toBe(fmt('pwrSecondsLeft', { seconds: 117 }));
    await flush(6000);
    expect(open).not.toHaveBeenCalled();
    await flush(3000);
    expect(count(HEALTH)).toBe(4);
    expect(statusText()).toBe(short('pwrAfterReboot'));
    expect(open.mock.calls).toEqual([[location.pathname + location.search]]);
    expect(byTestId('pwr-sign-in').getAttribute('href')).toBe(location.pathname + location.search);
    expect(screen.queryByTestId('pwr-status-left')).toBeNull();
    await flush(60_000);
    expect(count(HEALTH)).toBe(4);
    expect(calls.every((c) => c.key === HEALTH)).toBe(true);
  });

  it('restart: after 120 s without an answer it stops and offers another try', async () => {
    let back = false;
    serve({ [HEALTH]: () => (back ? ok({ status: 'ok' }) : 'network') });
    const { open } = view('reboot');
    await flush(117_000);
    expect(phase()).toBe('waiting');
    await flush(3000);
    expect(phase()).toBe('late');
    expect(statusText()).toBe(short('pwrRebootLate'));
    const n = count(HEALTH);
    await flush(60_000);
    expect(count(HEALTH)).toBe(n);
    back = true;
    await fireEvent.click(byTestId('pwr-retry'));
    expect(phase()).toBe('waiting');
    await flush(3000);
    expect(phase()).toBe('back');
    expect(open).toHaveBeenCalledOnce();
  });

  it('restart never seen as gone (a sleeping tab): after 120 s an answer opens the sign-in', async () => {
    healthSequence([true]);
    const { open } = view('reboot');
    await flush(117_000);
    expect(open).not.toHaveBeenCalled();
    await flush(3000);
    expect(open).toHaveBeenCalledOnce();
  });

  it('shutdown: at the first failed answer the expected sentence, and the polling stops', async () => {
    healthSequence([true, true, false, true]);
    const { open } = view('poweroff');
    await flush();
    expect(heading()).toBe(named('pwrOffHeading'));
    expect(statusText()).toBe(short('pwrDuringPoweroff'));
    expect(screen.queryByTestId('pwr-status-left')).toBeNull();
    await flush(6000);
    expect(statusText()).toBe(short('pwrDuringPoweroff'));
    await flush(3000);
    expect(statusText()).toBe(short('pwrAfterPoweroff'));
    expect(screen.queryByTestId('pwr-sign-in')).toBeNull();
    await flush(60_000);
    expect(count(HEALTH)).toBe(3);
    expect(open).not.toHaveBeenCalled();
  });

  it('a poll that hangs is given up by its own timeout and counts as no answer', async () => {
    healthSequence(['hang']);
    view('poweroff');
    await flush(3000);
    // AbortSignal.timeout is not faked; the fake server never answers, so the
    // text stays until the probe gives up (in a browser after 4 s).
    expect(statusText()).toBe(short('pwrDuringPoweroff'));
    expect(count(HEALTH)).toBe(1);
  });

  it('the component cleanup stops the polling', async () => {
    healthSequence([false]);
    const { unmount } = view('reboot');
    await flush(9000);
    const n = count(HEALTH);
    unmount();
    await flush(60_000);
    expect(count(HEALTH)).toBe(n);
  });

  it('English: the same view in the other language', async () => {
    setLang('en');
    healthSequence([false, true]);
    view('reboot');
    await flush();
    expect(heading()).toBe('oarfish-test (192.0.2.10) is restarting');
    expect(statusText()).toBe('This page reconnects by itself and opens the sign-in.');
    await flush(6000);
    expect(statusText()).toBe('oarfish-test can be reached again. Opening the sign-in …');
  });
});

describe('the whole app after accepted', () => {
  beforeEach(() => {
    FakeEventSource.reset();
    vi.stubGlobal('EventSource', FakeEventSource);
  });

  it('the status view replaces the shell: no navigation, no page, and only /healthz is requested', async () => {
    location.hash = '#/activity';
    let health = 0;
    serve({
      'GET /api/v1/session': () => ok({ ...signedIn, admin: { open: true, remaining_seconds: 900 } }),
      'GET /api/v1/services': () => ok(sampleList()),
      'GET /api/v1/services/action': () => ok(noAction),
      [STATE]: () => ok(powerState()),
      [POST]: () => ok({ schema_version: 1, accepted: true }),
      [METRICS]: withHost,
      [HEALTH]: () => (++health > 2 ? 'network' : ok({ status: 'ok', version: '0.0.0', pid: 1 })),
    });
    render(App);
    await flush(100);
    expect(byTestId('activity')).toBeTruthy();
    expect(screen.getByRole('navigation')).toBeTruthy();
    await openDialog('reboot');
    await submitDialog();
    await flush();
    const at = calls.length;
    expect(calls[at - 1]!.key).toBe(POST);
    expect(screen.queryByRole('navigation')).toBeNull();
    expect(screen.queryByTestId('activity')).toBeNull();
    expect(byTestId('pwr-status')).toBeTruthy();
    expect(screen.getAllByRole('heading', { level: 1 }).map((h) => h.textContent)).toEqual([named('pwrRebootHeading')]);
    expect(document.title).toBe(`${t.pwrStatusReboot} · ${t.brandName}`);
    // Navigation by address changes nothing now.
    location.hash = '#/settings/update';
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    await flush(60_000);
    const after = calls.slice(at).map((c) => c.key);
    expect(after.length).toBeGreaterThan(5);
    expect(new Set(after)).toEqual(new Set([HEALTH]));
    expect(byTestId('pwr-status')).toBeTruthy();
    expect(FakeEventSource.instances.every((es) => es.closed)).toBe(true);
  });
});

describe('power scenario mode', () => {
  const names = [
    'power-dialog-reboot',
    'power-dialog-shutdown',
    'power-waiting-list',
    'power-too-early',
    'power-update-running',
    'power-already-requested',
    'power-broker-unavailable',
    'power-reboot-flow',
    'power-reboot-too-long',
    'power-shutdown-flow',
    'power-session-lost',
  ];

  for (const name of names) {
    it(`scenario ${name} shows its state, and nothing leaves the mock`, async () => {
      const real = vi.fn(async () => new Response('{}', { status: 404 }));
      vi.stubGlobal('fetch', real);
      const lost = vi.fn();
      const offLost = onSessionLost(lost);
      let accepted: string | null = null;
      const offAccepted = onPowerAccepted((a) => (accepted = a));
      expect(installServicesMock(name)).toBe(true);
      render(Activity);
      await flush(500);
      if (name === 'power-broker-unavailable') {
        expect(byTestId('pwr-broker-missing')).toBeTruthy();
        expect((byTestId('pwr-open-reboot') as HTMLButtonElement).disabled).toBe(true);
      } else {
        const which = name.includes('shutdown') ? 'poweroff' : 'reboot';
        await fireEvent.click(byTestId(`pwr-open-${which}`));
        await flush(500);
        expect(dialog().hasAttribute('open')).toBe(true);
        const waiting = text(byTestId('pwr-waiting'));
        if (name === 'power-waiting-list') expect(waiting).toContain(fmt('pwrWait.other_sessions.many', { count: 2 }));
        else if (name === 'power-update-running') expect(waiting).toContain(t['pwrWait.update_running']);
        else expect(waiting).toBe('');
        await submitDialog();
        await flush(500);
        const want: Record<string, string> = {
          'power-too-early': t['pwrErr.too_early'],
          'power-update-running': t['pwrErr.update_running'],
          'power-already-requested': t['pwrErr.already_requested'],
        };
        if (want[name]) expect(text(byTestId('pwr-error'))).toBe(want[name]);
        else if (name === 'power-session-lost') expect(lost).toHaveBeenCalled();
        else expect(accepted).toBe(which);
      }
      // The mock answered everything itself: no request reached the real fetch.
      expect(real).not.toHaveBeenCalled();
      offLost();
      offAccepted();
    });
  }

  it('the flow scenarios run their course in the status view, with /healthz from the mock', async () => {
    for (const [name, action, steps, want] of [
      ['power-reboot-flow', 'reboot', 6, short('pwrAfterReboot')],
      ['power-reboot-too-long', 'reboot', 40, short('pwrRebootLate')],
      ['power-shutdown-flow', 'poweroff', 2, short('pwrAfterPoweroff')],
    ] as const) {
      cleanup();
      const real = vi.fn(async () => new Response('{}', { status: 404 }));
      vi.stubGlobal('fetch', real);
      expect(installServicesMock(name)).toBe(true);
      // Accept through the mock, then show the view as App.svelte does.
      const pending = fetch('/api/v1/power', { method: 'POST', body: JSON.stringify({ action }) });
      await flush(200);
      expect((await pending).status).toBe(200);
      render(PowerStatus, { action, host: HOST, open: vi.fn() });
      for (let i = 0; i < steps; i++) await flush(3150); // the interval plus the mock's 150 ms answer time
      await flush(500);
      expect(text(byTestId('pwr-status-text')), name).toBe(want);
      expect(real).not.toHaveBeenCalled();
    }
  });
});
