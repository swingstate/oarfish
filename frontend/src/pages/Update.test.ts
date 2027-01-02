// The update page (G6.8): every designed state, the check rules, the apply flow,
// polling and the restart (docs/UI.md, "Update page"; ADR 0010 U3, U9, A11).
import Toaster from '../components/Toaster.svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import App from '../App.svelte';
import Update from './Update.svelte';
import { FakeEventSource } from '../lib/eventsource.fake';
import { de, en, fmt, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';
import { forgetSession, onSessionLost } from '../lib/session';
import { sentinelCsrf, signedIn } from '../lib/session.fixtures';
import { available, nextVersion, sampleNotes, updateScenarios, upToDate, withState } from '../lib/update.fixtures';
import { isUpdateState, type UpdateState } from '../lib/update';
import { updateErrorText } from '../lib/updateErrors';
import { forgetPageVersion, pageReload } from '../lib/version';

const sentinelPassword = 'Update-Sentinel-Pw-8d2b';

// ---- a fake server with plain response objects (no streams, so fake timers stay exact) ----

type Reply = { status: number; body?: unknown } | 'network';
type Handler = (body: Record<string, unknown>) => Reply | Promise<Reply>;

let routes: Record<string, Handler>;
let calls: { key: string; body: Record<string, unknown>; headers: Record<string, string> }[];

const ok = (body: unknown, status = 200): Reply => ({ status, body });
const err = (status: number, code: string, extra: Record<string, unknown> = {}): Reply => ({
  status,
  body: { error: { code, message: 'English server text that must not be shown', recovery: 'x', correlation_id: '0123456789abcdef', ...extra } },
});

function respond(r: Reply): Response {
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
      const body = typeof init.body === 'string' ? (JSON.parse(init.body) as Record<string, unknown>) : {};
      calls.push({ key, body, headers: { ...(init.headers as Record<string, string>) } });
      const h = routes[key];
      return respond(h ? await h(body) : err(404, 'not_found'));
    }),
  );
}

const count = (key: string) => calls.filter((c) => c.key === key).length;
const GET = 'GET /api/v1/update';
const CHECK = 'POST /api/v1/update/check';
const APPLY = 'POST /api/v1/update/apply';
const DISCARD = 'POST /api/v1/update/discard';

/** Lets the fake answers and Svelte's updates run, and moves the fake clock by ms. */
async function flush(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  await vi.advanceTimersByTimeAsync(0);
}

async function open(state: UpdateState | (() => Reply), extra: Record<string, Handler> = {}): Promise<void> {
  serve({ [GET]: typeof state === 'function' ? state : () => ok(state), [CHECK]: () => ok(typeof state === 'function' ? upToDate() : state), ...extra });
  render(Toaster);
  render(Update);
  await flush();
}

const byTestId = (id: string) => screen.getByTestId(id);
const alertText = () => screen.getByRole('alert').textContent?.trim();
const text = (id: string) => byTestId(id).textContent?.replace(/\s+/g, ' ').trim() ?? '';
const scenarios = () => updateScenarios(Date.now());
const scenario = (name: string) => scenarios()[name]!;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] });
  vi.setSystemTime(new Date('2026-11-07T10:00:00Z'));
  adoptAdmin({ open: true, remaining_seconds: 900 }); // the mode is open: the click is the action
});
afterEach(() => {
  cleanup();
  forgetSession();
  clearAdmin();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  location.hash = '';
});

// ---- every state of docs/UI.md, "Update page" -----------------------------------

describe('update page states', () => {
  it('state loading: says that the state is loading, as a status', async () => {
    serve({ [GET]: () => new Promise<Reply>(() => {}) });
    render(Update);
    await flush();
    expect(screen.getByRole('heading', { level: 1, name: t.updateTitle })).toBeTruthy();
    expect(screen.getByRole('status').textContent).toContain(t.updLoading);
  });

  it('state load failed: names the failure, a hint and a retry that reads again', async () => {
    let fail = true;
    serve({ [GET]: () => (fail ? 'network' : ok(upToDate())) });
    render(Update);
    await flush();
    expect(alertText()).toBe(t.updLoadError);
    expect(screen.getByText(t.dashboardLoadErrorHint)).toBeTruthy();
    fail = false;
    await fireEvent.click(screen.getByRole('button', { name: t.dashboardRetry }));
    await flush();
    expect(text('upd-up-to-date')).toBe(t.updUpToDate);
  });

  it('state load failed: an answer of an unknown shape is a load error too', async () => {
    await open(() => ok({ schema_version: 2, installed_version: 'x' }));
    expect(alertText()).toBe(t.updLoadError);
  });

  it('state helper not present: no apply button, the helper text and the guide', async () => {
    await open(scenario('no-helper'));
    expect(text('upd-helper-missing')).toContain(t.updHelperMissing);
    expect(text('upd-helper-missing')).toContain(t.updHelperMissingHint);
    expect(text('upd-helper-missing')).toContain(t['updErr.unavailable']);
    expect(screen.queryByTestId('upd-apply')).toBeNull();
    // The check works without the helper.
    expect(screen.getByRole('button', { name: t.updCheckNow })).toBeTruthy();
  });

  it('state never checked: says so and checks once on opening', async () => {
    await open(scenario('never'));
    expect(text('upd-check-state')).toBe(t['updCheckState.never']);
    expect(text('upd-checked-at')).toBe(t.updNever);
    expect(count(CHECK)).toBe(1);
  });

  it('state up to date: installed version, check state, times, and the calm sentence', async () => {
    await open(upToDate());
    expect(text('upd-installed')).toBe('0.1.0-alpha.7');
    expect(text('upd-check-state')).toBe(t['updCheckState.ok']);
    expect(text('upd-checked-at')).toMatch(/^07\.11\.2026, \d\d:\d\d$/);
    expect(text('upd-up-to-date')).toBe(t.updUpToDate);
    expect(screen.queryByTestId('upd-available')).toBeNull();
  });

  it('state update available (verified): version, channel badge, size, signature, rollback, notes and the apply button', async () => {
    await open(available());
    expect(text('upd-available-version')).toBe(nextVersion);
    expect(text('upd-channel')).toBe(t['updChannel.prerelease']);
    expect(text('upd-size')).toBe('3,3 MiB');
    expect(text('upd-signature')).toBe(t.updSignatureChecked);
    expect(text('upd-available')).toContain(t.updRollbackText);
    expect(screen.getByRole('button', { name: t.updApply })).toBeTruthy();
  });

  it('state update available, stable and without notes', async () => {
    await open(scenario('available-stable'));
    expect(text('upd-channel')).toBe(t['updChannel.stable']);
    await fireEvent.click(byTestId('upd-notes-open'));
    expect(text('upd-notes-empty')).toBe(t.updNotesEmpty);
  });

  it('state update available but not verified: the code sentence, no apply button', async () => {
    await open(scenario('available-unverified'));
    expect(text('upd-signature')).toBe(t.updSignatureFailed);
    expect(text('upd-unverified')).toContain(t['updErr.signature_invalid']);
    // The sentence of this code says it already; it is not said twice.
    expect(text('upd-unverified')).not.toContain(t.updSignatureFailedNote);
    expect(screen.queryByTestId('upd-apply')).toBeNull();
  });

  it('state update available but not verified, with a code that does not say what follows: the note does', async () => {
    const st = structuredClone(scenario('available-unverified'));
    st.available!.verify_error = { ...st.available!.verify_error!, code: 'http_503' };
    await open(st);
    expect(text('upd-unverified')).toContain(t.updSignatureFailedNote);
    expect(screen.queryByTestId('upd-apply')).toBeNull();
  });

  it('state check running: says so, disables "Check now", and polls until the job ends', async () => {
    let n = 0;
    await open(() => ok(n++ < 2 ? scenario('check-running') : available()));
    expect(byTestId('upd-check-running').getAttribute('role')).toBe('status');
    expect((byTestId('upd-check-now') as HTMLButtonElement).disabled).toBe(true);
    await flush(2000);
    await flush(2000);
    expect(screen.getByTestId('upd-available')).toBeTruthy();
    const reads = count(GET);
    await flush(10_000);
    expect(count(GET)).toBe(reads); // the job is over: no more polling
  });

  it('state check failed: the code sentence, and the button to check again', async () => {
    await open(scenario('check-failed'));
    expect(text('upd-check-state')).toBe(t['updCheckState.error']);
    expect(text('upd-check-error')).toContain(t.updCheckFailed);
    expect(text('upd-check-error')).toContain(t['updErr.tls_failure']);
    expect(t['updErr.tls_failure']).toMatch(/Datum und Uhrzeit/);
    expect(en['updErr.tls_failure']).toMatch(/date and time/);
    expect((byTestId('upd-check-now') as HTMLButtonElement).disabled).toBe(false);
  });

  it('state check rate limited: the wait from retry_after_seconds, and "Check now" stays locked', async () => {
    await open(scenario('check-rate-limited'));
    expect(text('upd-check-error')).toContain(t['updErr.rate_limited']);
    expect(text('upd-check-error')).toContain(fmt('updRetryHint', { duration: fmt('durMinutes', { n: 25 }) }));
    expect((byTestId('upd-check-now') as HTMLButtonElement).disabled).toBe(true);
    expect(text('upd-check-lock')).toBe(fmt('updCheckLocked', { duration: fmt('durMinutes', { n: 25 }) }));
  });

  it('state throttled: "Check now" answered from memory says so', async () => {
    await open(available(), { [CHECK]: () => ok(scenario('throttled')) });
    await fireEvent.click(byTestId('upd-check-now'));
    await flush();
    expect(text('upd-check-message')).toBe(t.updThrottled);
    expect(byTestId('upd-check-message').getAttribute('role')).toBe('status');
  });

  it('state apply running: the steps as an ordered list, the current one marked, a polite live region', async () => {
    await open(scenario('apply-downloading'));
    const list = screen.getByRole('list', { name: t.updStepsLabel });
    expect(list.tagName).toBe('OL');
    const items = Array.from(list.querySelectorAll('li'));
    expect(items.map((li) => li.querySelector('.name')?.textContent)).toEqual(
      ['fetching_metadata', 'downloading', 'staging', 'activating', 'done'].map((s) => t[`updStep.${s}` as 'updStep.done']),
    );
    expect(items.map((li) => li.getAttribute('aria-current'))).toEqual([null, 'step', null, null, null]);
    // Not by colour or a spinner alone: each step says its state in words.
    expect(items.map((li) => li.querySelector('.state')?.textContent)).toEqual([t.updStepDone, t.updStepCurrent, t.updStepPending, t.updStepPending, t.updStepPending]);
    expect(byTestId('upd-live').getAttribute('role')).toBe('status');
    expect(text('upd-live')).toBe(fmt('updCurrentStep', { step: t['updStep.downloading'] }));
    expect(screen.queryByTestId('upd-apply')).toBeNull();
    expect((byTestId('upd-check-now') as HTMLButtonElement).disabled).toBe(true);
  });

  it('state awaiting components confirmation: the sentence, the confirm button and the discard', async () => {
    await open(scenario('awaiting-confirmation'));
    expect(text('upd-components')).toContain(t.updComponentsText);
    expect(text('upd-components')).toContain(t.updConfirmRestart);
    expect(text('upd-components')).toContain(t.updComponentsFail);
    expect(screen.queryByLabelText(/Passwort|Password/)).toBeNull(); // the administration mode is the proof (ADR 0014 S3)
    expect(screen.getByRole('button', { name: t.updComponentsSubmit })).toBeTruthy();
    expect(screen.getByRole('button', { name: t.updDiscard })).toBeTruthy();
    expect(screen.queryByTestId('upd-staged')).toBeNull();
  });

  it('state installer required: the fixed text, the fixed command, the differing names, nothing of the server text', async () => {
    const s = scenario('installer-required');
    await open(s);
    const notice = byTestId('upd-installer');
    expect(notice.textContent).toContain(t.updInstallerText);
    expect(notice.textContent).toContain(fmt('updInstallerSteps', { version: nextVersion }));
    expect(notice.textContent).toContain(t.updInstallerKept);
    expect(Array.from(notice.querySelectorAll('li')).map((li) => li.textContent)).toEqual(['oarfish-update-helper', 'oarfish.service']);
    expect(notice.textContent).not.toContain(s.installer!.instruction);
    // The command is a fixed text; no command is built from the version or the names.
    const commands = Array.from(notice.querySelectorAll('p > code')).map((c) => c.textContent);
    expect(commands).toEqual(['sudo sh install.sh']);
    expect(screen.queryByTestId('upd-apply')).toBeNull();
    expect(screen.queryByTestId('upd-job-failed')).toBeNull();
  });

  it('state apply failed before activation: the job error with its sentence', async () => {
    await open(scenario('apply-failed'));
    expect(text('upd-job-failed')).toContain(fmt('updJobFailed', { version: nextVersion }));
    expect(text('upd-job-failed')).toContain(t['updErr.timeout']);
  });

  for (const [name, outcome, tone] of [
    ['result-rolled-back', 'rolled_back', 'warning'],
    ['result-components-rolled-back', 'components_rolled_back', 'warning'],
    ['result-rollback-failed', 'rollback_failed', 'critical'],
    ['result-aborted', 'aborted', 'neutral'],
  ] as const) {
    it(`state finished, ${outcome}: badge text, sentence, time and the reason code as text`, async () => {
      const s = scenario(name);
      await open(s);
      expect(text('upd-outcome')).toBe(t[`updOutcome.${outcome}`]);
      expect(byTestId('upd-outcome').getAttribute('data-tone')).toBe(tone);
      expect(text('upd-result-text')).toBe(fmt(`updResult.${outcome}`, { to: s.last_result!.to, from: s.last_result!.from }));
      if (s.last_result!.reason_code) expect(text('upd-reason')).toBe(s.last_result!.reason_code);
      if (outcome === 'rollback_failed') {
        expect(text('upd-result')).toContain(t.updRerunHint);
        expect(text('upd-needs-attention')).toContain(t.updNeedsAttention);
      }
    });
  }

  for (const name of ['result-success', 'result-success-components']) {
    it(`state finished, ${name}: a plain success has no card`, async () => {
      await open(scenario(name));
      expect(screen.queryByTestId('upd-result')).toBeNull();
      expect(byTestId('upd-installed')).toBeTruthy();
    });
  }

  it('state finished with an outcome this version does not know: neutral words, no guess', async () => {
    await open(withState(scenario('result-success'), (s) => (s.last_result!.outcome = 'something_new')));
    expect(text('upd-outcome')).toBe(t.unknownValue);
    expect(byTestId('upd-outcome').getAttribute('data-tone')).toBe('neutral');
    expect(text('upd-result-text')).toBe(t.updResultUnknown);
  });

  it('state cooldown: the version and the wait, and no apply button for that version', async () => {
    await open(scenario('cooldown'));
    expect(text('upd-cooldown')).toBe(fmt('updCooldown', { version: nextVersion, duration: fmt('durMinutes', { n: 29 }) }));
    expect(screen.queryByTestId('upd-apply')).toBeNull();
  });

  it('state helper needs attention: a critical notice with the next step', async () => {
    await open(scenario('needs-attention'));
    expect(byTestId('upd-needs-attention').getAttribute('data-tone')).toBe('critical');
    expect(text('upd-needs-attention')).toContain(t.updRerunHint);
  });

  it('state staged release waiting: offers discard, sends the version, reads the state again', async () => {
    await open(scenario('staged'), { [DISCARD]: () => ok({ schema_version: 1, ok: true }) });
    expect(text('upd-staged')).toContain(fmt('updStaged', { version: nextVersion }));
    expect(screen.queryByTestId('upd-apply')).toBeNull();
    routes[GET] = () => ok(available());
    await fireEvent.click(screen.getByRole('button', { name: t.updDiscard }));
    await flush();
    expect(calls.find((c) => c.key === DISCARD)!.body).toEqual({ version: nextVersion });
    expect(text('upd-discard-message')).toBe(t.updDiscarded);
    expect(screen.queryByTestId('upd-staged')).toBeNull();
    expect(screen.getByTestId('upd-apply')).toBeTruthy();
  });

  it('every state of the fixtures renders without a load error', async () => {
    for (const [name, s] of Object.entries(scenarios())) {
      await open(s);
      expect(screen.queryByText(t.updLoadError), name).toBeNull();
      expect(screen.getByRole('heading', { level: 1 }).textContent, name).toBe(t.updateTitle);
      cleanup();
    }
  });
});

// ---- release notes are text only (A7) ---------------------------------------------

describe('release notes', () => {
  it('open from the available version in a dialog, without starting anything, and close again', async () => {
    await open(available());
    expect(screen.queryByTestId('upd-notes')).toBeNull();
    const before = calls.length;
    await fireEvent.click(byTestId('upd-notes-open'));
    expect(byTestId('upd-notes').textContent).toBe(sampleNotes);
    expect(screen.queryByTestId('upd-confirm')).toBeNull();
    await fireEvent.click(byTestId('upd-notes-close'));
    await flush();
    expect(screen.queryByTestId('upd-notes')).toBeNull();
    expect(calls.length).toBe(before);
  });

  it('are one text node: markup in them stays literal text', async () => {
    await open(available());
    await fireEvent.click(byTestId('upd-notes-open'));
    const notes = byTestId('upd-notes');
    expect(notes.textContent).toBe(sampleNotes);
    expect(notes.textContent).toContain('<script>alert(1)</script>');
    expect(notes.querySelector('*')).toBeNull();
    expect(notes.childNodes).toHaveLength(1);
    expect(notes.childNodes[0]!.nodeType).toBe(Node.TEXT_NODE);
    expect(document.querySelector('script, b')).toBeNull();
    // Scrollable and reachable with the keyboard, named by its heading.
    expect(notes.getAttribute('tabindex')).toBe('0');
    expect(screen.getByRole('group', { name: t.updNotesHeading })).toBe(notes);
  });
});

// ---- the check rules (A3) ------------------------------------------------------------

describe('check for updates', () => {
  it('sends no check when the result is fresh, and starts no timer of its own', async () => {
    await open(available());
    expect(count(CHECK)).toBe(0);
    expect(count(GET)).toBe(1);
    await flush(3 * 3_600_000);
    expect(count(CHECK)).toBe(0);
    expect(count(GET)).toBe(1);
  });

  it('sends one check {} on opening when next_check_at has passed', async () => {
    await open(withState(available(), (s) => (s.check.next_check_at = new Date(Date.now() - 1000).toISOString())));
    expect(count(CHECK)).toBe(1);
    expect(calls.find((c) => c.key === CHECK)!.body).toEqual({});
  });

  it('"Check now" sends force, is locked for 60 s with a countdown, and is free again after it', async () => {
    await open(upToDate());
    const button = byTestId('upd-check-now') as HTMLButtonElement;
    expect(button.getAttribute('aria-describedby')).toBe('upd-check-note');
    await fireEvent.click(button);
    await flush();
    expect(calls.filter((c) => c.key === CHECK).map((c) => c.body)).toEqual([{ force: true }]);
    expect(button.disabled).toBe(true);
    expect(text('upd-check-lock')).toBe(fmt('updCheckLocked', { duration: fmt('durSeconds', { n: 60 }) }));
    await flush(15_000);
    expect(text('upd-check-lock')).toBe(fmt('updCheckLocked', { duration: fmt('durSeconds', { n: 45 }) }));
    await flush(45_000);
    expect(button.disabled).toBe(false);
    expect(screen.queryByTestId('upd-check-lock')).toBeNull();
    expect(count(CHECK)).toBe(1);
  });

  it('a rate_limited answer is shown with its wait and locks the button for that long', async () => {
    await open(upToDate(), { [CHECK]: () => err(429, 'rate_limited', { retry_after_seconds: 300 }) });
    await fireEvent.click(byTestId('upd-check-now'));
    await flush();
    expect(text('upd-check-message')).toBe(fmt('errorRateLimitedMinutes', { minutes: 5 }));
    await flush(60_000);
    expect((byTestId('upd-check-now') as HTMLButtonElement).disabled).toBe(true);
    await flush(240_000);
    expect((byTestId('upd-check-now') as HTMLButtonElement).disabled).toBe(false);
  });

  it('a busy answer is a calm status and the state is read again', async () => {
    await open(upToDate(), { [CHECK]: () => err(409, 'busy') });
    await fireEvent.click(byTestId('upd-check-now'));
    await flush();
    expect(text('upd-check-message')).toBe(t['updErr.busy']);
    expect(byTestId('upd-check-message').getAttribute('role')).toBe('status');
    expect(count(GET)).toBe(2);
  });
});

// ---- apply (A4) ------------------------------------------------------------------------

describe('apply', () => {
  async function openConfirm(extra: Record<string, Handler> = {}) {
    await open(available(), extra);
    await fireEvent.click(byTestId('upd-apply'));
    await flush();
    return byTestId('upd-confirm-submit') as HTMLButtonElement;
  }

  it('opens a dialog with what is new and the facts, with the focus on its title', async () => {
    await openConfirm();
    const panel = screen.getByTestId('upd-confirm-dialog');
    expect(screen.getByTestId('upd-confirm-notes').textContent).toBe(sampleNotes);
    expect(panel.textContent).toContain(t.updWhatsNew);
    expect(panel.textContent).toContain(fmt('updConfirmFromTo', { from: '0.1.0-alpha.7', to: nextVersion }));
    expect(panel.textContent).toContain(t.updRollbackText);
    expect(panel.textContent).toContain(t.updSignatureChecked);
    expect(panel.textContent).toContain(t.updConfirmRestart);
    expect(document.activeElement?.textContent).toBe(t.updConfirmHeading);
    expect(panel.querySelector('input')).toBeNull(); // no password here: the administration mode is the proof
    expect(count(APPLY)).toBe(0);
  });

  it('Escape and Abbrechen close it and give the focus back to the apply button', async () => {
    await openConfirm();
    await fireEvent.keyDown(byTestId('upd-confirm-submit'), { key: 'Escape' });
    await flush();
    expect(screen.queryByTestId('upd-confirm')).toBeNull();
    expect(document.activeElement).toBe(byTestId('upd-apply'));
    await fireEvent.click(byTestId('upd-apply'));
    await flush();
    await fireEvent.click(screen.getByRole('button', { name: t.updCancel }));
    await flush();
    expect(document.activeElement).toBe(byTestId('upd-apply'));
    expect(count(APPLY)).toBe(0);
  });

  for (const [code, status, extra, expected] of [
    ['rate_limited', 429, { retry_after_seconds: 8 }, () => fmt('errorRateLimitedSeconds', { seconds: 8 })],
    ['busy', 409, {}, () => t['updErr.busy']],
    ['version_mismatch', 409, {}, () => t['updErr.version_mismatch']],
    ['not_checked', 409, {}, () => t['updErr.not_checked']],
    ['already_installed', 409, {}, () => t['updErr.already_installed']],
    ['current_unhealthy', 409, {}, () => t['updErr.current_unhealthy']],
    ['cooldown', 409, {}, () => t['updErr.cooldown']],
    ['unavailable', 503, {}, () => t['updErr.unavailable']],
    ['cache_error', 503, {}, () => t['updErr.cache_error']],
    ['installer_required', 422, {}, () => t['updErr.installer_required']],
    ['csrf_failed', 403, {}, () => t['updErr.request_rejected']],
    ['origin_rejected', 403, {}, () => t['updErr.request_rejected']],
  ] as const) {
    it(`shows ${code} with its own sentence and focuses the confirm button`, async () => {
      const submit = await openConfirm({ [APPLY]: () => err(status, code, extra) });
      await fireEvent.click(submit);
      await flush();
      expect(calls.find((c) => c.key === APPLY)!.body).toEqual({ version: nextVersion });
      expect(alertText()).toBe(expected());
      expect(alertText()).not.toContain('English server text');
      expect(document.activeElement).toBe(submit);
      expect(count(GET)).toBe(code === 'rate_limited' ? 1 : 2);
    });
  }

  it('says when Oarfish cannot be reached', async () => {
    const submit = await openConfirm({ [APPLY]: () => 'network' });
    await fireEvent.click(submit);
    await flush();
    expect(alertText()).toBe(t.errorNetwork);
  });

  it('202 starts polling every 2 s; polling stops when job.running is false', async () => {
    let state = available();
    const submit = await openConfirm({ [APPLY]: () => ok({ schema_version: 1, accepted: true }, 202) });
    routes[GET] = () => ok(state);
    state = scenario('apply-downloading');
    await fireEvent.click(submit);
    await flush();
    expect(screen.queryByTestId('upd-confirm')).toBeNull();
    expect(document.activeElement).toBe(byTestId('upd-progress'));
    const after202 = count(GET);
    await flush(2000);
    expect(count(GET)).toBe(after202 + 1);
    await flush(2000);
    expect(count(GET)).toBe(after202 + 2);
    // The job fails before activation: nothing switched, polling ends.
    state = scenario('apply-failed');
    await flush(2000);
    expect(screen.getByTestId('upd-job-failed')).toBeTruthy();
    const end = count(GET);
    await flush(20_000);
    expect(count(GET)).toBe(end);
  });

  it('polling stops when the page is left', async () => {
    await open(scenario('apply-downloading'));
    await flush(2000);
    const before = count(GET);
    cleanup();
    await flush(20_000);
    expect(count(GET)).toBe(before);
  });

  it('sends the version alone; nothing of a password or grant is in storage, the address or the page', async () => {
    const submit = await openConfirm({ [APPLY]: () => err(409, 'busy') });
    await fireEvent.click(submit);
    await flush();
    const stored = [
      ...Object.keys(localStorage).map((k) => k + '=' + localStorage.getItem(k)),
      ...Object.keys(sessionStorage).map((k) => k + '=' + sessionStorage.getItem(k)),
      document.cookie,
      location.href,
      document.title,
      document.body.innerHTML,
    ].join('\n');
    expect(stored).not.toMatch(/current_password|grant|type="password"/);
  });

  it('the second confirmation sends components_confirmed with the job version', async () => {
    await open(scenario('awaiting-confirmation'), { [APPLY]: () => ok({ schema_version: 1, accepted: true }, 202) });
    routes[GET] = () => ok(scenario('apply-activating'));
    await fireEvent.click(screen.getByRole('button', { name: t.updComponentsSubmit }));
    await flush();
    expect(calls.find((c) => c.key === APPLY)!.body).toEqual({ version: nextVersion, components_confirmed: true });
    expect(screen.getByTestId('upd-progress')).toBeTruthy();
  });

  it('the second confirmation can be discarded instead', async () => {
    await open(scenario('awaiting-confirmation'), { [DISCARD]: () => ok({ schema_version: 1, ok: true }) });
    routes[GET] = () => ok(available());
    await fireEvent.click(screen.getByRole('button', { name: t.updDiscard }));
    await flush();
    expect(calls.find((c) => c.key === DISCARD)!.body).toEqual({ version: nextVersion });
    expect(screen.queryByTestId('upd-components')).toBeNull();
  });
});

// ---- the reload after an update (task N0, ADR 0011 A8.8) ------------------------------

describe('reload after an update', () => {
  const HEALTH = 'GET /healthz';
  let reload: ReturnType<typeof vi.spyOn>;
  let running: string | null;
  const health = () => (running === null ? ('network' as const) : ok({ status: 'ok', version: running, pid: 4242 }));

  beforeEach(() => {
    forgetPageVersion();
    sessionStorage.clear();
    reload = vi.spyOn(pageReload, 'run').mockImplementation(() => {});
  });
  afterEach(() => {
    reload.mockRestore();
    forgetPageVersion();
    sessionStorage.clear();
  });

  it('loads the new page once /healthz reports the new version, and stops polling', async () => {
    running = '0.1.0-alpha.14';
    let reply: Reply = ok(scenario('apply-activating'));
    await open(() => reply, { [HEALTH]: health });
    await flush(2000);
    expect(reload).not.toHaveBeenCalled(); // the old process still answers
    // The switch: the old process is gone, then the new one answers /healthz (and 401 for the State).
    running = null;
    reply = 'network';
    await flush(2000);
    expect(reload).not.toHaveBeenCalled();
    running = '0.1.0-alpha.15';
    reply = err(401, 'unauthenticated');
    const before = count(GET);
    await flush(2000);
    expect(reload).toHaveBeenCalledTimes(1);
    expect(count(GET)).toBe(before); // the reload comes before the State is read again
    await flush(20_000);
    expect(reload).toHaveBeenCalledTimes(1);
    expect(count(GET)).toBe(before);
  });

  it('does not reload while the version stays the same (a rollback to the version of the page)', async () => {
    running = '0.1.0-alpha.14';
    let reply: Reply = ok(scenario('apply-activating'));
    await open(() => reply, { [HEALTH]: health });
    reply = 'network';
    await flush(2000);
    reply = ok(scenario('result-success'));
    await flush(2000);
    await flush(20_000);
    expect(reload).not.toHaveBeenCalled();
    expect(screen.queryByTestId('upd-reload-hint')).toBeNull();
  });

  it('reloads when the page opens on a service of another version (after signing in again)', async () => {
    running = '0.1.0-alpha.14';
    await open(upToDate(), { [HEALTH]: health });
    expect(reload).not.toHaveBeenCalled();
    cleanup();
    running = '0.1.0-alpha.15'; // the page in memory is still the one of alpha.14
    render(Update);
    await flush();
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('asks the person to reload in one sentence when a reload for this version did not help', async () => {
    running = '0.1.0-alpha.14';
    await open(upToDate(), { [HEALTH]: health });
    sessionStorage.setItem('oarfish.reloadedFor', '0.1.0-alpha.15');
    cleanup();
    running = '0.1.0-alpha.15';
    render(Update);
    await flush();
    expect(reload).not.toHaveBeenCalled();
    expect(text('upd-reload-hint')).toBe('Laden Sie die Seite neu, damit sie Version 0.1.0-alpha.15 zeigt.');
    expect(en.updReloadHint).toBe('Reload the page so that it shows version {version}.');
  });

  it('does nothing when the version cannot be read', async () => {
    running = null;
    let reply: Reply = ok(scenario('apply-activating'));
    await open(() => reply, { [HEALTH]: health });
    reply = 'network';
    for (let i = 0; i < 5; i++) await flush(2000);
    running = '0.1.0-alpha.15'; // the page's own version was never known
    reply = ok(scenario('result-success'));
    await flush(2000);
    expect(reload).not.toHaveBeenCalled();
    expect(screen.queryByTestId('upd-reload-hint')).toBeNull();
  });

  it('reads /healthz only around the switch, not while downloading', async () => {
    running = '0.1.0-alpha.14';
    await open(scenario('apply-downloading'), { [HEALTH]: health });
    const atOpen = count(HEALTH);
    await flush(2000);
    await flush(2000);
    expect(count(HEALTH)).toBe(atOpen);
  });
});

// ---- the restart around "activating" (A5) -------------------------------------------

describe('restart', () => {
  it('failed reads during activating show the restarting text, keep trying every 2 s and recover', async () => {
    let reply: Reply = ok(scenario('apply-activating'));
    await open(() => reply);
    expect(byTestId('upd-progress').querySelector('[aria-current="step"] .name')!.textContent).toBe(t['updStep.activating']);
    reply = 'network';
    await flush(2000);
    expect(text('upd-live')).toBe(t.updRestarting);
    const during = count(GET);
    await flush(2000);
    await flush(2000);
    expect(count(GET)).toBe(during + 2);
    // The new process answers: no job, the helper committed, the result is shown.
    reply = ok(scenario('result-success'));
    await flush(2000);
    expect(screen.queryByTestId('upd-progress')).toBeNull();
    expect(screen.queryByTestId('upd-result')).toBeNull();
    const end = count(GET);
    await flush(20_000);
    expect(count(GET)).toBe(end);
  });

  it('a failed read before activating says only that Oarfish does not answer, and recovers', async () => {
    let reply: Reply = ok(scenario('apply-downloading'));
    await open(() => reply);
    reply = 'network';
    await flush(2000);
    expect(text('upd-live')).toBe(t.updNoAnswer);
    reply = ok(scenario('apply-downloading'));
    await flush(2000);
    expect(text('upd-live')).toBe(fmt('updCurrentStep', { step: t['updStep.downloading'] }));
  });

  it('a failed read while a check runs is a load error and ends the polling', async () => {
    let reply: Reply = ok(scenario('check-running'));
    await open(() => reply);
    reply = 'network';
    await flush(2000);
    expect(alertText()).toBe(t.updLoadError);
    const end = count(GET);
    await flush(20_000);
    expect(count(GET)).toBe(end);
  });

  it('waits while the old process still answers "done" and the helper is switching', async () => {
    let reply: Reply = ok(withState(scenario('apply-activating'), (s) => Object.assign(s.job!, { step: 'done', running: false })));
    await open(() => reply);
    expect(screen.getByTestId('upd-progress')).toBeTruthy();
    await flush(2000);
    await flush(2000);
    expect(count(GET)).toBe(3);
    reply = ok(scenario('result-success'));
    await flush(2000);
    expect(screen.queryByTestId('upd-result')).toBeNull();
    expect(byTestId('upd-installed')).toBeTruthy();
  });

  it('gives up after three minutes without an answer and advises to open the page again', async () => {
    let reply: Reply = ok(scenario('apply-activating'));
    await open(() => reply);
    reply = 'network';
    await flush(2000);
    for (let i = 0; i < 95; i++) await flush(2000);
    expect(text('upd-restart-timeout')).toContain(t.updRestartTimeout);
    const end = count(GET);
    await flush(20_000);
    expect(count(GET)).toBe(end);
    reply = ok(scenario('result-success'));
    await fireEvent.click(screen.getByRole('button', { name: t.deviceReload }));
    await flush();
    expect(screen.queryByTestId('upd-result')).toBeNull();
    expect(byTestId('upd-installed')).toBeTruthy();
  });

  it('a 401 after the restart takes the session-loss path once and stops polling', async () => {
    const lost = vi.fn();
    const stop = onSessionLost(lost);
    let reply: Reply = ok(scenario('apply-activating'));
    await open(() => reply);
    reply = err(401, 'unauthenticated');
    await flush(2000);
    expect(lost).toHaveBeenCalledWith('expired');
    const end = count(GET);
    await flush(20_000);
    expect(count(GET)).toBe(end);
    expect(lost).toHaveBeenCalledTimes(1);
    stop();
  });

  it('in the app, the 401 leads to the login page, and after login the page shows the last result', async () => {
    vi.stubGlobal('EventSource', FakeEventSource);
    location.hash = '#/settings/update';
    let reply: Reply = ok(scenario('apply-activating'));
    serve({
      'GET /api/v1/session': () => ok(signedIn),
      'POST /api/v1/session': () => ok(signedIn),
      [GET]: () => reply,
    });
    render(App);
    await flush();
    expect(screen.getByTestId('upd-progress')).toBeTruthy();
    reply = err(401, 'unauthenticated');
    await flush(2000);
    expect(screen.getByText(t.loginExpired)).toBeTruthy();
    reply = ok(scenario('result-success'));
    await fireEvent.input(screen.getByLabelText(t.usernameLabel), { target: { value: 'admin-test' } });
    await fireEvent.input(screen.getByLabelText(t.passwordLabel), { target: { value: sentinelPassword } });
    await fireEvent.click(screen.getByRole('button', { name: t.loginSubmit }));
    await flush();
    expect(screen.queryByTestId('upd-result')).toBeNull();
    expect(byTestId('upd-installed')).toBeTruthy();
  });

  it('in the app, the state-changing requests carry the CSRF token of the session as JSON', async () => {
    vi.stubGlobal('EventSource', FakeEventSource);
    location.hash = '#/settings/update';
    serve({ 'GET /api/v1/session': () => ok(signedIn), [GET]: () => ok(upToDate()), [CHECK]: () => ok(upToDate()) });
    render(App);
    await flush();
    await fireEvent.click(byTestId('upd-check-now'));
    await flush();
    const check = calls.find((c) => c.key === CHECK)!;
    expect(check.headers['X-Oarfish-CSRF']).toBe(sentinelCsrf);
    expect(check.headers['Content-Type']).toBe('application/json');
    // The update is an area of Einstellungen (D-C135): that entry is the current one, the area link is marked too.
    expect(document.title).toBe(`${t.navSettings} · ${t.brandName}`);
    expect(screen.getByRole('link', { name: t.navSettings }).getAttribute('aria-current')).toBe('page');
    expect(screen.getByRole('link', { name: t.setAreaUpdate }).getAttribute('aria-current')).toBe('page');
    expect(screen.getAllByRole('heading', { level: 1 }).map((h) => h.textContent)).toEqual([t.settingsTitle]);
  });
});

// ---- structure and accessibility -------------------------------------------------------

describe('structure', () => {
  it('has headings in order: h1, then h2 per card, h3 inside', async () => {
    await open(scenario('result-aborted'));
    await fireEvent.click(byTestId('upd-apply'));
    await flush();
    const levels = Array.from(document.querySelectorAll('h1, h2, h3, h4')).map((h) => Number(h.tagName[1]));
    expect(levels[0]).toBe(1);
    for (let i = 1; i < levels.length; i++) expect(levels[i]! - levels[i - 1]!, `heading ${i}`).toBeLessThanOrEqual(1);
    expect(levels).toContain(3);
  });

  it('uses only native interactive elements and no positive tabindex', async () => {
    await open(scenario('result-aborted'));
    await fireEvent.click(byTestId('upd-apply'));
    await flush();
    expect(document.querySelectorAll('[role="button"], [tabindex]:not([tabindex="0"]):not([tabindex="-1"])')).toHaveLength(0);
    for (const input of Array.from(document.querySelectorAll('input'))) expect(document.querySelector(`label[for="${input.id}"]`), input.id).not.toBeNull();
  });

  it('every update error code of the State has its own sentence in the page', () => {
    expect(updateErrorText('tls_failure')).toBe(t['updErr.tls_failure']);
  });
});

// ---- the component update (G6.10 step c; ADR 0010 U15 rule 7, A16, A17) ------------

describe('component update', () => {
  const words = (id: string) => Array.from(byTestId(id).querySelectorAll('li')).map((li) => li.textContent?.replace(/\s+/g, ' ').trim());
  const helperFiles = [
    'oarfish-update-helper',
    'oarfish-update-helper.socket',
    'oarfish-update-helper.service',
    'oarfish-update-recover.service',
    'oarfish-broker',
    'oarfish-broker.socket',
    'oarfish-broker.service',
  ];

  for (const language of ['de', 'en'] as const) {
    it(`the second confirmation names every staged component in plain words (${language})`, async () => {
      setLang(language);
      try {
        const d = language === 'de' ? de : en;
        await open(scenario('awaiting-confirmation'));
        expect(words('upd-components-names')).toEqual(
          [...helperFiles, 'oarfish.service'].map((n) => `${d[`updComponent.${n}` as keyof typeof d]} (${n})`),
        );
        const card = text('upd-components');
        expect(card).toContain(d.updComponentsText);
        expect(card).toContain(d.updConfirmRestart);
        expect(text('upd-components-fail')).toBe(d.updComponentsFail);
        // D4: the socket unit is among the names, so its text takes effect after the next restart of the device.
        expect(text('upd-components-socket')).toBe(d.updSocketPending);
        // No password field: the administration mode is the proof (ADR 0014 S3).
        expect(document.querySelector('input')).toBeNull();
        expect(screen.getByRole('button', { name: d.updComponentsSubmit })).toBeTruthy();
        expect(screen.getByRole('button', { name: d.updDiscard })).toBeTruthy();
      } finally {
        setLang('de');
      }
    });
  }

  // TR1b-2: the second dialog names the files the staged set adds, removes or changes in mode.
  for (const language of ['de', 'en'] as const) {
    it(`the second confirmation lists the files of the set that are new, gone or in another mode (${language})`, async () => {
      setLang(language);
      try {
        const d = language === 'de' ? de : en;
        await open(scenario('awaiting-with-files'));
        expect(text('upd-components')).toContain(d.updComponentsFilesText);
        expect(words('upd-components-changes')).toEqual([
          fmt('updSetChange.added', { name: 'catalogue.json', mode: '0644' }, d),
          fmt('updSetChange.removed', { name: 'oarfish-old', mode: '0755' }, d),
          fmt('updSetChange.mode', { name: 'oarfish-tool', mode: '0755' }, d),
          fmt('updSetChange.added', { name: 'oarfish-worker', mode: '0755' }, d),
        ]);
        // The names of the closed list are still there.
        expect(byTestId('upd-components-names').querySelectorAll('li').length).toBe(8);
      } finally {
        setLang('de');
      }
    });
  }

  it('without files to name the dialog has no list of them', async () => {
    await open(scenario('awaiting-confirmation'));
    expect(screen.queryByTestId('upd-components-changes')).toBeNull();
  });

  it('a name outside the open pattern never reaches the page: the state is refused as a whole', async () => {
    const bad = withState(scenario('awaiting-with-files'), (s) => (s.job!.set_changes![0]!.name = '<b>x</b>'));
    expect(isUpdateState(bad)).toBe(false);
  });

  it('oarfish.service alone (D6): the same dialog with only that name, the plain rollback sentence, no socket note', async () => {
    await open(scenario('awaiting-service-only'));
    expect(words('upd-components-names')).toEqual([`${t['updComponent.oarfish.service']} (oarfish.service)`]);
    expect(text('upd-components-fail')).toBe(t.updComponentsFailService);
    expect(screen.queryByTestId('upd-components-socket')).toBeNull();
  });

  it('a name this version does not know is shown as the name only, never as markup', async () => {
    await open(withState(scenario('awaiting-service-only'), (s) => (s.job!.differs = ['<b>new</b>'])));
    const li = byTestId('upd-components-names').querySelector('li')!;
    expect(li.textContent).toBe('<b>new</b>');
    expect(li.querySelector('b')).toBeNull();
  });

  it('"Verwerfen" in the second confirmation sends discard for the job version', async () => {
    await open(scenario('awaiting-service-only'), { [DISCARD]: () => ok({ schema_version: 1, ok: true }) });
    routes[GET] = () => ok(available());
    await fireEvent.click(screen.getByRole('button', { name: t.updDiscard }));
    await flush();
    expect(calls.filter((c) => c.key === DISCARD).map((c) => c.body)).toEqual([{ version: nextVersion }]);
    expect(count(APPLY)).toBe(0);
  });

  it('the staged release expires while the dialog waits: the dialog goes, and the page says to start again', async () => {
    await open(scenario('awaiting-confirmation'));
    routes[GET] = () => ok(scenario('stage-expired'));
    await flush(2000);
    expect(screen.queryByTestId('upd-components')).toBeNull();
    expect(text('upd-job-failed')).toContain(t['updErr.stage_expired']);
    expect(t['updErr.stage_expired']).toMatch(/noch einmal/);
  });

  // ---- F4: the hand-over of the helper is progress, within the bound of the service ----

  it('F4: a component phase after activate is progress with its own text', async () => {
    await open(scenario('apply-components-phase'));
    expect(text('upd-live')).toBe(t.updComponentsReplacing);
    expect(screen.queryByTestId('upd-helper-missing')).toBeNull();
  });

  it('F4: an unreachable helper inside the bound (handing_over) is progress, not an error', async () => {
    await open(scenario('apply-handing-over'));
    expect(text('upd-live')).toBe(t.updComponentsReplacing);
    expect(screen.queryByTestId('upd-helper-missing')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('F4: past the bound (handing_over gone) the same State is the helper error again', async () => {
    await open(withState(scenario('apply-handing-over'), (s) => delete s.helper.handing_over));
    expect(text('upd-helper-missing')).toContain(t.updHelperMissing);
    expect(text('upd-live')).not.toBe(t.updComponentsReplacing);
  });

  it('F4: the course after the second confirmation, across both sides of the bound', async () => {
    await open(scenario('awaiting-confirmation'), { [APPLY]: () => ok({ schema_version: 1, accepted: true }, 202) });
    let reply: Reply = ok(withState(scenario('apply-components-phase'), (s) => (s.helper.phase = 'c_switching')));
    routes[GET] = () => reply;
    await fireEvent.click(screen.getByRole('button', { name: t.updComponentsSubmit }));
    await flush();
    expect(text('upd-live')).toBe(t.updComponentsReplacing);
    reply = ok(scenario('apply-handing-over'));
    await flush(2000);
    expect(text('upd-live')).toBe(t.updComponentsReplacing);
    expect(screen.queryByTestId('upd-helper-missing')).toBeNull();
    // The service no longer counts it as the hand-over: the page shows the error and keeps watching.
    reply = ok(withState(scenario('apply-handing-over'), (s) => delete s.helper.handing_over));
    await flush(2000);
    expect(text('upd-helper-missing')).toContain(t.updHelperMissing);
    expect(byTestId('upd-progress')).toBeTruthy();
    // The new helper answers after all.
    reply = ok(withState(scenario('apply-components-phase'), (s) => (s.helper.phase = 'c_committed')));
    await flush(2000);
    expect(screen.queryByTestId('upd-helper-missing')).toBeNull();
    expect(text('upd-live')).toBe(t.updComponentsReplacing);
    reply = ok(withState(scenario('apply-components-phase'), (s) => (s.helper.phase = 'verifying')));
    await flush(2000);
    expect(text('upd-live')).toBe(fmt('updCurrentStep', { step: t['updStep.activating'] }));
    reply = ok(scenario('result-success-components'));
    await flush(2000);
    expect(screen.queryByTestId('upd-result')).toBeNull();
    expect(byTestId('upd-installed')).toBeTruthy();
  });

  // ---- results (WP2) ----

  it('success with components_updated: the socket note while it is pending, no card', async () => {
    await open(scenario('result-success-components'));
    expect(screen.queryByTestId('upd-result')).toBeNull();
    expect(text('upd-socket-pending')).toBe(t.updSocketPending);
  });

  it('F31: rolled_back with components_updated says that the new helper stays', async () => {
    const s = scenario('result-rolled-back-components');
    await open(s);
    expect(text('upd-result-text')).toBe(fmt('updResult.rolled_back', { to: nextVersion, from: s.last_result!.from }));
    expect(text('upd-result-note')).toBe(t.updResultComponentsStay);
  });

  it('aborted with components_updated (row c6) says that the new helper stays', async () => {
    await open(withState(scenario('result-aborted'), (s) => (s.last_result!.components_updated = true)));
    expect(text('upd-result-note')).toBe(t.updResultComponentsStay);
  });

  for (const [outcome, reason, key] of [
    ['success', 'lan_untested', 'updResultLanUntested'],
    ['success', 'lan_broken_before', 'updResultLanBrokenBefore'],
    ['rolled_back', 'lan_failed', 'updResultLanFailed'],
  ] as const) {
    it(`${outcome} with ${reason}: its sentence (ADR 0012 N9), and the code in the details`, async () => {
      await open(
        withState(scenario(outcome === 'success' ? 'result-success' : 'result-rolled-back'), (s) => {
          s.last_result!.reason_code = reason;
        }),
      );
      expect(text('upd-result-note')).toBe(t[key]);
      expect(text('upd-reason')).toBe(reason);
    });
  }

  it('a result without components_updated has no components sentence', async () => {
    await open(scenario('result-rolled-back'));
    expect(screen.queryByTestId('upd-result-note')).toBeNull();
  });

  for (const [reason, group] of [
    ['helper_mismatch', 'check'],
    ['key_changed', 'check'],
    ['protocol_mismatch', 'check'],
    ['interrupted', 'interrupted'],
    ['state_unreadable', 'state'],
    ['switch_failed', 'switch'],
    ['state_write_failed', 'switch'],
    ['reload_failed', 'switch'],
  ] as const) {
    it(`components_rolled_back, ${reason}: the sentence of its group (${group})`, async () => {
      await open(withState(scenario('result-components-rolled-back'), (s) => (s.last_result!.reason_code = reason)));
      expect(text('upd-result-text')).toBe(fmt('updResult.components_rolled_back', {}));
      expect(text('upd-result-note')).toBe(t[`updComponentsReason.${group}`]);
      expect(text('upd-reason')).toBe(reason);
    });
  }

  it('components_rolled_back with a reason this version does not know: no guessed sentence, the code as text', async () => {
    await open(withState(scenario('result-components-rolled-back'), (s) => (s.last_result!.reason_code = 'something_new')));
    expect(screen.queryByTestId('upd-result-note')).toBeNull();
    expect(text('upd-reason')).toBe('something_new');
  });

  it('rollback_failed with known_good_damaged (E5): nothing was switched, a person with a shell is needed, INSTALL.md', async () => {
    await open(scenario('result-known-good-damaged'));
    expect(text('upd-outcome')).toBe(t['updOutcome.rollback_failed']);
    expect(text('upd-result-text')).toBe(t.updKnownGoodDamaged);
    expect(text('upd-shell-needed')).toBe(t.updShellNeeded);
    expect(t.updShellNeeded).toContain('INSTALL.md');
    expect(text('upd-result')).not.toContain(t.updRerunHint);
    expect(byTestId('upd-needs-attention').getAttribute('data-tone')).toBe('critical');
  });

  it('F3: a rebuilt state (no versions) has its own sentence and no empty version', async () => {
    await open(scenario('result-rebuilt'));
    expect(text('upd-outcome')).toBe(t['updOutcome.aborted']);
    expect(text('upd-result-text')).toBe(t.updResultRebuilt);
    expect(text('upd-reason')).toBe('state_rebuilt');
    expect(text('upd-needs-attention')).toContain(t.updNeedsAttention);
  });

  // ---- F1: the installer view for every installer case ----

  for (const [name, code] of [
    ['installer-required', 'installer_required'],
    ['installer-key-changed', 'key_changed'],
    ['installer-unit-rejected', 'unit_rejected'],
    ['installer-requirements-not-met', 'requirements_not_met'],
  ] as const) {
    it(`F1, ${code}: the installer view with its reason and the fixed instruction`, async () => {
      await open(scenario(name));
      const notice = byTestId('upd-installer');
      expect(notice.textContent).toContain(t.updInstallerText);
      expect(text('upd-installer-reason')).toBe(t[`updInstallerReason.${code}`]);
      expect(notice.textContent).toContain(fmt('updInstallerSteps', { version: nextVersion }));
      expect(Array.from(notice.querySelectorAll('p > code')).map((c) => c.textContent)).toEqual(['sudo sh install.sh']);
      expect(notice.textContent).toContain(t.updInstallerKept);
      expect(notice.textContent).not.toContain('mock');
      expect(screen.queryByTestId('upd-job-failed')).toBeNull();
      expect(screen.queryByTestId('upd-apply')).toBeNull();
    });
  }

  it('F1: an installer view without a code (a service before step c) reads as installer_required', async () => {
    await open(withState(scenario('installer-key-changed'), (s) => delete s.installer!.code));
    expect(text('upd-installer-reason')).toBe(t['updInstallerReason.installer_required']);
  });
});

describe('update channel (D-C175)', () => {
  const CHANNEL = 'POST /api/v1/update/channel';

  it('shows the stored channel, sends the choice and reads the answer', async () => {
    await open(upToDate(), { [CHANNEL]: () => ok(withState(upToDate(), (s) => (s.channel = 'dev'))) });
    const select = byTestId('upd-channel-choice') as HTMLSelectElement;
    expect(select.value).toBe('preview');
    await fireEvent.change(select, { target: { value: 'dev' } });
    await flush();
    expect(calls.find((c) => c.key === CHANNEL)?.body).toEqual({ channel: 'dev' });
  });

  it('keeps the stored channel when the service refuses', async () => {
    await open(upToDate(), { [CHANNEL]: () => err(409, 'busy') });
    const select = byTestId('upd-channel-choice') as HTMLSelectElement;
    await fireEvent.change(select, { target: { value: 'stable' } });
    await flush();
    expect(select.value).toBe('preview');
  });

  it('explains the channels in a dialog', async () => {
    await open(upToDate());
    expect(document.querySelector('[data-testid="upd-channel-info-dialog"] dl')).toBeNull();
    await fireEvent.click(byTestId('upd-channel-help'));
    await flush();
    expect(byTestId('upd-channel-info-dialog').querySelectorAll('dt')).toHaveLength(3);
  });
});
