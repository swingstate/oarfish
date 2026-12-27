import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import HostControl from './lazy/HostControl.svelte';
import { adoptAdmin, clearAdmin } from '../../lib/adminState.svelte';
import { fmt, t } from '../../lib/i18n';
import { fetchControl, type PluginEntry } from '../../lib/plugins.svelte';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const fail = (code: string, status: number) => json({ error: { code, message: 'x', recovery: 'y', correlation_id: 'c' } }, status);
const address = 'https://login.tailscale.com/a/0123456789abc';

const plugin: PluginEntry = {
  id: 'tailscale',
  name_key: 'plg.tailscale.name',
  state: 'active',
  failures: 0,
  host_software: ['tailscale'],
  contributions: [],
  texts: { de: { 'plg.tailscale.name': 'Tailscale' }, en: { 'plg.tailscale.name': 'Tailscale' } },
};

const state = (daemon: string, actions: string[], extra: object = {}, objectState = 'managed') => ({
  schema_version: 1,
  object_state: objectState,
  code: 'success',
  state: daemon,
  connected: daemon === 'Running',
  actions,
  ...extra,
});
const needsLogin = state('NeedsLogin', ['login_start']);
const open = state('NeedsLogin', ['login_start'], { login_url: address });
const running = state('Running', ['down', 'logout']);

// The service side: the states answer in order, the last one stays.
function stub(states: object[], post: () => Response = () => json({ schema_version: 1, code: 'success' })) {
  const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
    void init;
    if (url.startsWith('/api/v1/plugins/control?')) return json(states.length > 1 ? states.shift() : states[0]);
    if (url === '/api/v1/plugins/control') return post();
    if (url.startsWith('/api/v1/plugins/object?')) {
      return json({ schema_version: 1, object: { ref: 'tailscale', state: 'managed', version: '1.106.6', confirmable: false, preflight: 'a'.repeat(64) }, actions: [] });
    }
    return Promise.reject(new TypeError('offline'));
  });
  vi.stubGlobal('fetch', fetchFn);
  return fetchFn;
}

const posts = (f: ReturnType<typeof stub>) => f.mock.calls.filter((c) => c[0] === '/api/v1/plugins/control').map((c) => JSON.parse(String(c[1]?.body)));
const reads = (f: ReturnType<typeof stub>) => f.mock.calls.filter((c) => c[0].startsWith('/api/v1/plugins/control?')).length;
const show = (props: { maxPolls?: number; pollMs?: number } = {}, onchanged = vi.fn()) => {
  adoptAdmin({ open: true, remaining_seconds: 600 });
  render(HostControl, { plugin, onchanged, pollMs: 1, ...props });
  return onchanged;
};
const pause = () => new Promise((r) => setTimeout(r, 30));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  clearAdmin();
});

describe('sign-in and control beside the section (ADR 0016 T2, T3)', () => {
  it('names the consequence before the sign-in, shows the address and says connected only when read so', async () => {
    const f = stub([needsLogin, open, open, running]);
    const onchanged = show({ pollMs: 20 });
    await fireEvent.click(await screen.findByTestId('ctl-login_start'));
    const dialog = screen.getByRole('dialog');
    expect(dialog.textContent).toContain(fmt('ctlLoginJoin'));
    expect(dialog.textContent).toContain(fmt('ctlSettings', { object: 'Tailscale' }));
    expect(await within(dialog).findByText(fmt('ctlInstalled', { object: 'Tailscale', version: '1.106.6' }))).toBeTruthy();
    expect(posts(f)).toHaveLength(0);
    await fireEvent.click(screen.getByTestId('ctl-confirm'));
    expect(await screen.findByText(address)).toBeTruthy();
    expect(screen.getByText(t.ctlLoginOpen)).toBeTruthy();
    expect(screen.getByText(fmt('ctlLoginHost', { host: 'login.tailscale.com' }))).toBeTruthy();
    expect(screen.queryByText(t.ctlConnected)).toBeNull();
    // Leaving goes through the core's dialog; the link gives nothing along.
    await fireEvent.click(screen.getByTestId('ctl-link'));
    const link = within(screen.getByRole('dialog')).getByRole('link', { name: t.plgLeaveOpen });
    expect(link.getAttribute('href')).toBe(address);
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
    expect(link.getAttribute('referrerpolicy')).toBe('no-referrer');
    expect(await screen.findByText(t.ctlConnected)).toBeTruthy();
    expect(screen.queryByText(address)).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(posts(f)).toEqual([{ id: 'tailscale', action: 'login_start' }]);
    expect(onchanged).toHaveBeenCalledOnce();
  });

  it('stops asking after the last question, and on cancel', async () => {
    const f = stub([needsLogin, open]);
    show({ maxPolls: 3 });
    await fireEvent.click(await screen.findByTestId('ctl-login_start'));
    await fireEvent.click(screen.getByTestId('ctl-confirm'));
    expect(await screen.findByText(t.ctlExpired)).toBeTruthy();
    expect(screen.queryByText(address)).toBeNull();
    const after = reads(f);
    expect(after).toBe(5); // on opening, after the start and three times
    await pause();
    expect(reads(f)).toBe(after);
    // Start again, then cancel.
    await fireEvent.click(screen.getByTestId('ctl-login_start'));
    cleanup();
    const g = stub([needsLogin, open]);
    show({ pollMs: 10_000 });
    await fireEvent.click(await screen.findByTestId('ctl-login_start'));
    await fireEvent.click(screen.getByTestId('ctl-confirm'));
    await fireEvent.click(await screen.findByTestId('ctl-cancel'));
    expect(screen.queryByText(address)).toBeNull();
    expect(screen.getByTestId('ctl-login_start')).toBeTruthy();
    expect(reads(g)).toBe(2);
  });

  it('reads once and nothing more without a sign-in, and offers only what the service names', async () => {
    const f = stub([state('Running', [], {}, 'foreign')]);
    show();
    await pause();
    expect(screen.queryByRole('button')).toBeNull();
    expect(reads(f)).toBe(1);
    expect(f).toHaveBeenCalledTimes(1);
  });

  it('words the dialogs by what Oarfish may change', async () => {
    const f = stub([state('Stopped', ['up'], {}, 'in_use'), state('Running', ['down'], {}, 'in_use')]);
    const onchanged = show();
    await fireEvent.click(await screen.findByTestId('ctl-up'));
    let dialog = screen.getByRole('dialog');
    expect(dialog.textContent).toContain(fmt('ctlUpKeeps'));
    expect(dialog.textContent).not.toContain(fmt('ctlSettings', { object: 'Tailscale' }));
    await fireEvent.click(screen.getByTestId('ctl-confirm'));
    expect(await screen.findByText(t.ctlConnected)).toBeTruthy();
    await fireEvent.click(screen.getByTestId('ctl-down'));
    dialog = screen.getByRole('dialog');
    expect(dialog.textContent).toContain(fmt('ctlDownText', { object: 'Tailscale' }));
    // Only signing out leaves an entry in the tailnet's administration.
    expect(dialog.textContent).not.toContain(fmt('ctlListed'));
    expect(posts(f)).toEqual([{ id: 'tailscale', action: 'up' }]);
    await waitFor(() => expect(onchanged).toHaveBeenCalledOnce());
  });

  it('signs out after the dialog and shows the sentence of a refusal', async () => {
    let answer = () => json({ schema_version: 1, code: 'success' });
    const f = stub([running], () => answer());
    show();
    await fireEvent.click(await screen.findByTestId('ctl-logout'));
    expect(screen.getByRole('dialog').textContent).toContain(fmt('ctlListed'));
    await fireEvent.click(screen.getByTestId('ctl-confirm'));
    expect(await screen.findByText(t.ctlLoggedOut)).toBeTruthy();
    answer = () => fail('tailscale_state', 409);
    await fireEvent.click(screen.getByTestId('ctl-down'));
    await fireEvent.click(screen.getByTestId('ctl-confirm'));
    expect(await screen.findByText(fmt('hostErr.tailscale_state', { object: 'Tailscale' }))).toBeTruthy();
    expect(screen.queryByText(t.ctlDisconnected)).toBeNull();
    expect(posts(f)).toHaveLength(2);
  });

  it('says Getrennt in the line Verbindung, not below the line Anmeldung', async () => {
    stub([running, state('Stopped', ['up', 'logout'])]);
    show();
    await fireEvent.click(await screen.findByTestId('ctl-down'));
    await fireEvent.click(screen.getByTestId('ctl-confirm'));
    const line = (await screen.findByText(t.ctlDisconnected)).closest('.action-row');
    expect(line?.querySelector('[data-testid=ctl-up]')).toBeTruthy();
  });

  it('takes no other address than one of the sign-in host', async () => {
    for (const url of ['https://example.invalid/a/0123456789abc', 'javascript:alert(1)', address + '?x=1']) {
      stub([{ ...open, login_url: url }]);
      const r = await fetchControl('tailscale');
      expect(r.ok && r.value.login_url).toBeUndefined();
    }
  });
});
