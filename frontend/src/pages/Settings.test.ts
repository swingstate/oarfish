// The page Einstellungen (SET1; docs/UI.md, "Settings page"): every state and
// refusal of the settings API, the countdown, the notice of a change that was
// taken back, language, the switch of the update notice, About.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import Settings from './Settings.svelte';
import { adminAnswered, adminAsked } from '../lib/admin.svelte';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { textOf } from '../lib/harness.fake';
import { de, en, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';
import { colonHex, lanUrl, type SettingsView } from '../lib/settings';
import { aboutBuild, certHex, keyHex, lanOff, lanOn, lanOnFromLan, rolledBack, tailnetOff, tailnetOn, waiting, withName } from '../lib/settings.fixtures';
import { clearUpdateNotice, noticeVersion } from '../lib/updateNotice.svelte';

type Reply = SettingsView | { status: number; code: string } | 'network';

let current: SettingsView;
let sent: { method: string; url: string; body: unknown }[];
let replies: Reply[];
let reads: number;

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

function serve(state: SettingsView, ...next: Reply[]): void {
  current = state;
  replies = next;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET';
      if (url === '/api/v1/about') return json(aboutBuild);
      if (url === '/api/v1/update/notice') return json({ schema_version: 1, installed_version: 'v0.0.0', available: { version: 'v9.9.9', channel: 'stable' } });
      // The cards Dateien and Admin-Modus have their own tests.
      if (url.endsWith('/api/v1/files/settings') || url === '/api/v1/account') return json({}, 503);
      if (method === 'GET') {
        reads++;
        return json(current);
      }
      sent.push({ method, url, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      const r = replies.shift() ?? current;
      if (r === 'network') throw new TypeError('offline');
      if ('status' in r) return json({ error: { code: r.code } }, r.status);
      current = r;
      return json(r);
    }),
  );
}

async function open(state: SettingsView, ...next: Reply[]): Promise<void> {
  serve(state, ...next);
  render(Settings);
  await screen.findByTestId('lan-addresses').catch(() => undefined);
  await waitFor(() => expect(screen.queryByText(t.setLoading)).toBeNull());
}

const button = (name: string) => screen.getByRole('button', { name });
const press = (name: string) => fireEvent.click(button(name));
const message = async () => (await screen.findByTestId('lan-message')).textContent?.trim();

beforeEach(() => {
  sent = [];
  reads = 0;
  adoptAdmin({ open: true, remaining_seconds: 900 });
});

afterEach(() => {
  cleanup();
  clearAdmin();
  clearUpdateNotice();
  setLang('de');
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('settings page: LAN access', () => {
  it('off: the state, the hint and the switch; no address and no fingerprint', async () => {
    await open(lanOff, waiting('lan_on', lanOn));
    expect(screen.getByRole('heading', { level: 1, name: de.settingsTitle })).toBeTruthy();
    expect(screen.getByText(de.setLanOffHint)).toBeTruthy();
    expect(screen.queryByTestId('lan-addresses')).toBeNull();
    expect(screen.queryByTestId('cert-fingerprint')).toBeNull();
    await press(de.setLanSwitchOn);
    await screen.findByTestId('pending');
    expect(sent).toEqual([{ method: 'POST', url: '/api/v1/settings', body: { op: 'set_lan', lan: 'on' } }]);
  });

  it('on: the addresses and both fingerprints in upper case with colons', async () => {
    await open(lanOn);
    const shown = Array.from(screen.getByTestId('lan-addresses').querySelectorAll('li'), (li) => li.textContent?.trim());
    expect(shown).toEqual([lanUrl('192.0.2.7'), lanUrl('fd00::7')]);
    expect(textOf('cert-fingerprint')).toBe(colonHex(certHex));
    expect(textOf('cert-fingerprint')).toMatch(/^([0-9A-F]{2}:){31}[0-9A-F]{2}$/);
    expect(textOf('key-fingerprint')).toBe(colonHex(keyHex));
    expect(button(de.setLanSwitchOff)).toBeTruthy();
    expect(button(de.setCertNew)).toBeTruthy();
    expect(screen.queryByTestId('lan-off-path')).toBeNull();
  });

  it('from the local network: switching off is not offered and one sentence says why', async () => {
    await open(lanOnFromLan);
    expect(screen.queryByRole('button', { name: de.setLanSwitchOff })).toBeNull();
    expect(textOf('lan-off-path')).toBe(de.setLanOffPath);
  });

  it('a change asks for the administration mode first; cancelled means nothing is sent', async () => {
    clearAdmin();
    await open(lanOff);
    await press(de.setLanSwitchOn);
    await waitFor(() => expect(adminAsked()).toBe(true));
    adminAnswered(false);
    await waitFor(() => expect((button(de.setLanSwitchOn) as HTMLButtonElement).disabled).toBe(false));
    expect(sent).toEqual([]);
  });

  it('admin_required opens the dialog again; when it is still refused, a sentence says so', async () => {
    const refused = { status: 403, code: 'admin_required' };
    await open(lanOff, refused, refused);
    await press(de.setLanSwitchOn);
    await waitFor(() => expect(adminAsked()).toBe(true));
    adoptAdmin({ open: true, remaining_seconds: 900 });
    adminAnswered(true);
    expect(await message()).toBe(de.setErrAdmin);
    expect(sent).toHaveLength(2);
  });

  it('pending: the seconds left count down, confirm keeps the change', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    await open(waiting('lan_on', lanOn, 175), lanOn);
    expect(textOf('countdown')).toBe(de.setPendingSeconds.replace('{seconds}', '175'));
    // No other change while one waits.
    expect(screen.queryByRole('button', { name: de.setCertNew })).toBeNull();
    await vi.advanceTimersByTimeAsync(5000);
    expect(textOf('countdown')).toBe(de.setPendingSeconds.replace('{seconds}', '170'));
    await press(de.setConfirm);
    expect(await message()).toBe(de.setConfirmed);
    expect(sent).toEqual([{ method: 'POST', url: '/api/v1/settings/confirm', body: {} }]);
    expect(screen.queryByTestId('pending')).toBeNull();
  });

  it('when the time is over the page reads the state again and shows what was taken back', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    await open(waiting('lan_on', lanOn, 2));
    current = rolledBack;
    const before = reads;
    await vi.advanceTimersByTimeAsync(3000);
    await screen.findByTestId('rollback-notice');
    expect(reads).toBe(before + 1);
    expect(screen.queryByTestId('pending')).toBeNull();
  });

  it('a waiting LAN off cannot be confirmed from the local network', async () => {
    await open(waiting('lan_off', { ...lanOff, from_lan: true, lan_off_available: false }));
    expect(screen.queryByRole('button', { name: de.setConfirm })).toBeNull();
    expect(textOf('confirm-path')).toBe(de.setConfirmElsewhere);
  });

  it('new certificate: a confirmation first, then the new fingerprints to compare', async () => {
    const next = waiting('certificate', { ...lanOn, cert_sha256: keyHex, key_sha256: certHex });
    await open(lanOn, next);
    await press(de.setCertNew);
    expect(textOf('cert-confirm')).toContain(de.setCertWarning);
    expect(textOf('cert-confirm')).not.toContain(de.setCertFromLan);
    expect(sent).toEqual([]);
    await press(de.setCertMake);
    await screen.findByTestId('pending');
    expect(sent[0]?.body).toEqual({ op: 'new_certificate' });
    expect(textOf('pending')).toContain(de.setCertCompare);
    expect(textOf('cert-fingerprint')).toBe(colonHex(keyHex));
  });

  it('new certificate from the local network: the lost answer is explained, not shown as a failure to answer', async () => {
    await open(lanOnFromLan, 'network');
    await press(de.setCertNew);
    expect(textOf('cert-confirm')).toContain(de.setCertFromLan);
    await press(de.setCertMake);
    expect(await message()).toBe(de.setCertConnectionEnded);
  });

  it('cancel closes the certificate confirmation without a request', async () => {
    await open(lanOn);
    await press(de.setCertNew);
    await press(de.setCancel);
    expect(screen.queryByTestId('cert-confirm')).toBeNull();
    expect(sent).toEqual([]);
  });

  it.each([
    ['path_required', 409, 'setErrPath'],
    ['change_pending', 409, 'setErrPending'],
    ['already_in_state', 409, 'setErrAlready'],
    ['lan_off', 409, 'setErrLanOff'],
    ['apply_failed', 500, 'setErrApply'],
    ['io_error', 500, 'setErrStorage'],
    ['settings_unavailable', 503, 'setErrUnavailable'],
    ['something_new', 500, 'setErrUnknown'],
  ] as const)('the refusal %s has its sentence, as an alert, and the state is read again', async (code, status, key) => {
    await open(lanOff, { status, code });
    const before = reads;
    await press(de.setLanSwitchOn);
    expect(await message()).toBe(de[key]);
    expect(screen.getByTestId('lan-message').getAttribute('role')).toBe('alert');
    await waitFor(() => expect(reads).toBe(before + 1));
  });

  it('nothing_pending on confirm says so', async () => {
    await open(waiting('lan_on', lanOn), { status: 409, code: 'nothing_pending' });
    await press(de.setConfirm);
    expect(await message()).toBe(de.setErrNothingPending);
  });

  it('no answer to a change', async () => {
    await open(lanOff, 'network');
    await press(de.setLanSwitchOn);
    expect(await message()).toBe(de.setErrNetwork);
  });

  it('a state that cannot be read, or has another shape, is a load error with a retry', async () => {
    serve({ ...lanOff, schema_version: 2 } as unknown as SettingsView);
    render(Settings);
    await screen.findByRole('button', { name: de.dashboardRetry });
    current = lanOff;
    await press(de.dashboardRetry);
    await screen.findByRole('button', { name: de.setLanSwitchOn });
  });
});

describe('settings page: the notice of a change that was taken back', () => {
  it('shows the kind and the time, and dismisses it', async () => {
    await open(rolledBack, lanOff);
    expect(textOf('rollback-notice')).toContain(de.setKindLanOn);
    expect(textOf('rollback-notice')).toMatch(/2027/);
    await press(de.setDismiss);
    await waitFor(() => expect(screen.queryByTestId('rollback-notice')).toBeNull());
    expect(sent).toEqual([{ method: 'DELETE', url: '/api/v1/settings/notice', body: undefined }]);
  });

  it('keeps it when it cannot be removed', async () => {
    await open(rolledBack, { status: 500, code: 'io_error' });
    await press(de.setDismiss);
    expect(await message()).toBe(de.setErrStorage);
    expect(screen.getByTestId('rollback-notice')).toBeTruthy();
  });
});

describe('settings page: language, update notice, About', () => {
  afterEach(() => {
    location.hash = '';
  });

  const box = () => screen.getByRole('switch', { name: t.setNoticeSwitch }) as HTMLInputElement;

  it('has the language switch, and the page follows it', async () => {
    await open(lanOn);
    await fireEvent.click(button('English'));
    expect(screen.getByRole('heading', { level: 1, name: en.settingsTitle })).toBeTruthy();
    expect(button(en.setLanSwitchOff)).toBeTruthy();
  });

  it('switches the update notice off and on without the administration mode', async () => {
    location.hash = '#/settings/update';
    clearAdmin();
    await open(lanOff, { ...lanOff, update_notice: 'off' }, lanOff);
    expect(box().checked).toBe(true);
    await fireEvent.click(box());
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.body).toEqual({ op: 'set_update_notice', update_notice: 'off' });
    expect(adminAsked()).toBe(false);
    await waitFor(() => expect(box().checked).toBe(false));
    await fireEvent.click(box());
    await waitFor(() => expect(noticeVersion()).toBe('v9.9.9'));
    expect(sent[1]?.body).toEqual({ op: 'set_update_notice', update_notice: 'on' });
  });

  it('a refused switch goes back and says why', async () => {
    location.hash = '#/settings/update';
    await open(lanOff, { status: 500, code: 'io_error' });
    await fireEvent.click(box());
    await screen.findByText(de.setErrStorage);
    expect(box().checked).toBe(true);
  });

  it('About shows version, commit and the release key id', async () => {
    await open(lanOff);
    await waitFor(() => expect(textOf('about-keys')).toBe('0123456789ABCDEF'));
    expect(screen.getByText(aboutBuild.version)).toBeTruthy();
    expect(screen.getByText(aboutBuild.commit)).toBeTruthy();
  });

  it('has one h1, a named region per card and native, named controls', async () => {
    await open(lanOn);
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    for (const name of [de.setLanHeading, de.themeHeading, de.setAboutHeading]) {
      expect(screen.getByRole('region', { name })).toBeTruthy();
    }
    for (const control of document.querySelectorAll('button, input')) {
      expect(control.getAttribute('tabindex')).toBeNull();
    }
  });
});

describe('settings page: access through the tailnet (ADR 0012 A6)', () => {
  const card = () => screen.getByTestId('tailnet-card');

  it('is not shown where the service has no such setting', async () => {
    await open(lanOn);
    expect(screen.queryByTestId('tailnet-card')).toBeNull();
  });

  it('off: the dialog names SSH, the certificate and the firewall before anything is sent', async () => {
    await open({ ...lanOn, tailnet: tailnetOff }, waiting('tailnet_on', { ...lanOn, tailnet: tailnetOn }));
    await press(de.setTailnetSwitchOn);
    const dialog = screen.getByTestId('tailnet-confirm');
    for (const text of [de.setTailnetHint, de.setTailnetWarning, de.setTailnetCert, de.setTailnetFirewall, de.setTailnetConfirmHint]) {
      expect((dialog.textContent ?? '')).toContain(text);
    }
    expect(sent).toHaveLength(0);
    await fireEvent.click(within(dialog).getByRole('button', { name: de.setTailnetSwitchOn }));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toEqual({ method: 'POST', url: '/api/v1/settings', body: { op: 'set_tailnet', tailnet: 'on' } });
    const p = await screen.findByTestId('pending');
    expect(card().contains(p)).toBe(true);
    expect((p.textContent ?? '')).toContain(de.setKindTailnetOn);
    expect(screen.getByTestId('tailnet-addresses').textContent).toContain(lanUrl('100.64.0.7'));
    // The LAN card offers nothing while the change waits.
    expect(screen.queryByRole('button', { name: de.setLanSwitchOff })).toBeNull();
  });

  it('shows why it cannot be switched on', async () => {
    for (const [reason, text] of [
      ['needs_component_set', de.setTailnetReason_needs_component_set],
      ['not_managed', de.setTailnetReason_not_managed],
      ['plugin_inactive', de.setTailnetReason_plugin_inactive],
      ['not_connected', de.setTailnetReason_not_connected],
    ] as const) {
      await open({ ...lanOn, tailnet: { ...tailnetOff, reason } });
      expect(screen.getByTestId('tailnet-reason').textContent).toBe(text);
      expect(screen.queryByRole('button', { name: de.setTailnetSwitchOn })).toBeNull();
      cleanup();
    }
    await open({ ...lanOff, tailnet: tailnetOff });
    expect(screen.getByTestId('tailnet-reason').textContent).toBe(de.setTailnetReasonLan);
  });

  it('on: off is sent at once, and not offered over the tailnet', async () => {
    await open({ ...lanOn, tailnet: tailnetOn }, { ...lanOn, tailnet: tailnetOff });
    await press(de.setTailnetSwitchOff);
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0].body).toEqual({ op: 'set_tailnet', tailnet: 'off' });
    cleanup();
    await open({ ...lanOnFromLan, tailnet: { ...tailnetOn, from_tailnet: true, off_available: false } });
    expect(screen.queryByRole('button', { name: de.setTailnetSwitchOff })).toBeNull();
    expect(screen.getByTestId('tailnet-off-path').textContent).toBe(de.setTailnetOffPath);
  });

  it('a refusal is shown in its own card', async () => {
    await open({ ...lanOn, tailnet: tailnetOff }, { status: 409, code: 'tailnet_unavailable' });
    await press(de.setTailnetSwitchOn);
    await fireEvent.click(within(screen.getByTestId('tailnet-confirm')).getByRole('button', { name: de.setTailnetSwitchOn }));
    expect((await screen.findByTestId('tailnet-message')).textContent?.trim()).toBe(de.setErrTailnetUnavailable);
    expect(screen.queryByTestId('lan-message')).toBeNull();
  });

  it('LAN off while tailnet access is on is refused with its own text', async () => {
    await open({ ...lanOn, tailnet: tailnetOn }, { status: 409, code: 'tailnet_on' });
    await press(de.setLanSwitchOff);
    expect(await message()).toBe(de.setErrTailnetOn);
  });

  it('refuses a view with a tailnet member of another shape', async () => {
    const { isSettingsView } = await import('../lib/settings');
    expect(isSettingsView({ ...lanOn, tailnet: tailnetOn })).toBe(true);
    expect(isSettingsView({ ...lanOn, tailnet: null })).toBe(true);
    expect(isSettingsView({ ...lanOn, tailnet: { ...tailnetOn, reason: 'other' } })).toBe(false);
    expect(isSettingsView({ ...lanOn, tailnet: { ...tailnetOn, addresses: ['x y'] } })).toBe(false);
    expect(isSettingsView({ ...lanOn, tailnet: { ...tailnetOn, state: 'maybe' } })).toBe(false);
  });

  it('has every text in English too', () => {
    for (const k of Object.keys(de).filter((k) => k.startsWith('setTailnet'))) {
      expect(en[k as keyof typeof en], k).toBeTruthy();
    }
  });
});

describe('areas of the page (D-C135)', () => {
  afterEach(() => {
    location.hash = '';
  });

  it('has the general area at #/settings and no update area content', async () => {
    location.hash = '#/settings';
    await open(lanOff);
    const nav = screen.getByRole('list', { name: t.setAreasLabel });
    expect(within(nav).getByRole('link', { name: t.setAreaGeneral }).getAttribute('aria-current')).toBe('page');
    expect(within(nav).getByRole('link', { name: t.setAreaUpdate }).getAttribute('href')).toBe('#/settings/update');
    expect(within(nav).getByRole('link', { name: t.setAreaUpdate }).getAttribute('aria-current')).toBeNull();
    expect(screen.getByTestId('settings-page')).toBeTruthy();
    expect(screen.queryByTestId('update')).toBeNull();
  });

  it('shows the update controls, under the one heading of the page, at #/settings/update, and follows the address', async () => {
    location.hash = '#/settings/update';
    await open(lanOff);
    expect(screen.getByTestId('update')).toBeTruthy();
    expect(screen.queryByTestId('settings-page')).toBeNull();
    expect(screen.getAllByRole('heading', { level: 1 }).map((h) => h.textContent)).toEqual([t.settingsTitle]);
    expect(screen.getByRole('link', { name: t.setAreaUpdate }).getAttribute('aria-current')).toBe('page');

    location.hash = '#/settings';
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    expect(await screen.findByTestId('settings-page')).toBeTruthy();
    expect(screen.queryByTestId('update')).toBeNull();
    expect(screen.getByRole('link', { name: t.setAreaGeneral }).getAttribute('aria-current')).toBe('page');
  });
});

describe('settings page: the device name (ONB2, ADR 0012 A7)', () => {
  const part = () => screen.getByTestId('device-name');
  const ask = async () => fireEvent.click(await screen.findByRole('button', { name: t.hnDialogTitle }));
  const type = async (value: string) => {
    await fireEvent.input(screen.getByLabelText(t.hnField), { target: { value } });
  };
  const send = () => press(t.hnSubmit);
  const renamed = (base: SettingsView, seconds?: number) => waiting('hostname', withName(base, { name: 'oarfish-test-a', local: true }), seconds);

  it('is not shown where the service has no such function', async () => {
    await open(lanOn);
    expect(screen.queryByTestId('device-name')).toBeNull();
  });

  it.each(['broker_unavailable', 'needs_component_set', 'not_supported'] as const)('shows the name without a button and says why: %s', async (reason) => {
    await open(withName(lanOn, { reason }));
    expect(screen.getByTestId('device-name-value').textContent).toBe('oarfish-test');
    expect(within(part()).queryByRole('button')).toBeNull();
    expect(screen.getByTestId('device-name-reason').textContent).toBe(t[`hnReason_${reason}`]);
  });

  it('says before the change what happens, and only what is true here', async () => {
    await open(withName(lanOn, { local: true, tailscale: true }));
    await ask();
    await type('oarfish-test-a');
    const facts = screen.getByTestId('device-name-facts').textContent!;
    expect(facts).toContain('https://oarfish-test-a.local:8484');
    for (const a of lanOn.addresses) expect(facts).toContain(lanUrl(a));
    for (const x of [t.hnCertificate, t.hnTailscale, t.hnConfirmHint]) expect(facts).toContain(x);
    expect(sent).toEqual([]);
    cleanup();
    await open(withName(lanOff));
    await ask();
    await type('oarfish-test-a');
    expect(screen.getByTestId('device-name-facts').textContent!.trim()).toBe(t.hnConfirmHint);
  });

  it('refuses a wrong name and the same name at the field, and sends nothing', async () => {
    await open(withName(lanOn));
    await ask();
    for (const [value, text] of [
      ['oar fish', t.hnInvalid],
      ['-a', t.hnInvalid],
      ['', t.hnInvalid],
      ['Oarfish-Test', t.hnSame],
    ] as const) {
      await type(value);
      await send();
      const field = screen.getByLabelText(t.hnField);
      expect(field.getAttribute('aria-invalid'), value).toBe('true');
      expect(document.getElementById('device-name-input-error')?.textContent).toBe(text);
      expect(document.activeElement).toBe(field);
    }
    expect(sent).toEqual([]);
  });

  it('sends the name in lower case, counts down, and keeps it', async () => {
    await open(withName(lanOn), renamed(lanOn), withName(lanOn, { name: 'oarfish-test-a' }));
    await ask();
    await type(' Oarfish-Test-A ');
    await send();
    await screen.findByTestId('device-name-pending');
    expect(sent).toEqual([{ method: 'POST', url: '/api/v1/settings', body: { op: 'set_hostname', hostname: 'oarfish-test-a' } }]);
    await waitFor(() => expect(document.activeElement?.textContent).toBe('Neuer Name: oarfish-test-a'));
    expect(screen.getByTestId('device-name-countdown').textContent).toContain('175');
    // It waits in its own part only, and nothing else can be changed meanwhile.
    expect(screen.queryByTestId('pending')).toBeNull();
    expect(screen.queryByRole('button', { name: t.setCertNew })).toBeNull();
    await press(t.hnConfirm);
    await waitFor(() => expect(screen.queryByTestId('device-name-pending')).toBeNull());
    expect(sent[1]).toEqual({ method: 'POST', url: '/api/v1/settings/confirm', body: {} });
    expect(screen.getByTestId('device-name-message').textContent?.trim()).toBe(t.hnConfirmed);
    expect(screen.getByTestId('device-name-value').textContent).toBe('oarfish-test-a');
  });

  it('asks for the administration mode; cancelled means nothing is sent and the dialog stays', async () => {
    clearAdmin();
    await open(withName(lanOn));
    await ask();
    await type('oarfish-test-a');
    await send();
    await waitFor(() => expect(adminAsked()).toBe(true));
    adminAnswered(false);
    await waitFor(() => expect((button(t.hnSubmit) as HTMLButtonElement).disabled).toBe(false));
    expect(sent).toEqual([]);
  });

  it.each([
    ['hostname_failed', 'hnErrFailed'],
    ['hostname_unavailable', 'hnErrUnavailable'],
    ['hostname_invalid', 'hnInvalid'],
    ['already_in_state', 'hnSame'],
    ['rate_limited', 'hnErrRateLimited'],
    ['update_running', 'hnErrUpdateRunning'],
    ['busy', 'hnErrBusy'],
    ['change_pending', 'setErrPending'],
  ] as const)('shows the refusal %s in the dialog', async (code, key) => {
    await open(withName(lanOn), { status: 409, code });
    await ask();
    await type('oarfish-test-a');
    await send();
    expect((await screen.findByTestId('device-name-error')).textContent).toBe(t[key]);
    expect(screen.queryByTestId('device-name-pending')).toBeNull();
  });

  it('opened under the old name: links instead of the button, because the old name is refused now', async () => {
    vi.stubGlobal('location', { hostname: 'oarfish-test.local', hash: '' });
    await open(renamed(lanOn));
    expect(screen.queryByRole('button', { name: t.hnConfirm })).toBeNull();
    const links = within(screen.getByTestId('device-name-links')).getAllByRole('link');
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['https://oarfish-test-a.local:8484', ...lanOn.addresses.map(lanUrl)].map((u) => `${u}/#/settings`));
  });

  it('reads the state again when the time is over, and says that the old name is back or that it is not', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    await open(renamed(lanOn, 2));
    current = { ...withName(lanOn), notice: { kind: 'hostname', at: '2027-01-02T03:04:05Z' } };
    await vi.advanceTimersByTimeAsync(3000);
    await waitFor(() => expect(screen.getByTestId('rollback-notice').textContent).toContain('Der alte Name gilt wieder'));
    expect(reads).toBe(2);
    cleanup();
    await open({ ...withName(lanOn), notice: { kind: 'hostname_kept', at: '2027-01-02T03:04:05Z' } });
    expect(screen.getByTestId('rollback-notice').textContent).toContain('Der neue Name bleibt');
  });

  it('says what to do when the page cannot reach the service after the time, without the button to keep the name', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const reload = vi.fn();
    vi.stubGlobal('location', { hostname: '192.0.2.10', hash: '', reload });
    await open(renamed(lanOn, 2));
    vi.stubGlobal('fetch', vi.fn(async () => Promise.reject(new TypeError('certificate'))));
    await vi.advanceTimersByTimeAsync(3000);
    expect((await screen.findByTestId('device-name-over')).textContent).toBe(t.hnOver);
    expect(screen.queryByTestId('device-name-countdown')).toBeNull();
    expect(screen.queryByRole('button', { name: t.hnConfirm })).toBeNull();
    expect(screen.queryByText(t.setReadFailed)).toBeNull();
    await press(t.hnReload);
    expect(reload).toHaveBeenCalledOnce();
  });

  it('refuses a view with a hostname member of another shape', async () => {
    await open({ ...lanOn, hostname: { name: 'oarfish-test', reason: 'other', local: true, tailscale: false } } as unknown as SettingsView);
    expect(await screen.findByText(t.setLoadError)).toBeTruthy();
  });
});
