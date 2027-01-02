// The card of the operating system and the row of Tailscale on the page Update
// (OSU1), and what the page says right after an update.
import Toaster from '../Toaster.svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import Update from '../../pages/Update.svelte';
import { adoptAdmin, clearAdmin } from '../../lib/adminState.svelte';
import { fmt, t } from '../../lib/i18n';
import { forgetSession } from '../../lib/session';
import { upToDate, updateScenarios, withState } from '../../lib/update.fixtures';
import { forgetPageVersion, noteUpdateStarted, updatedSinceStarted } from '../../lib/version';

const pkg = (name: string, kind: string) => ({ name, from: '1.0', to: '1.1', kind, bytes: 1024 });
const plan = (over: Record<string, unknown> = {}) => ({
  id: 'a'.repeat(64),
  checked_at: new Date().toISOString(),
  refreshed_at: new Date().toISOString(),
  incomplete: false,
  broken: false,
  reboot: false,
  total: 4,
  kept_back: 0,
  free_bytes: 1 << 30,
  packages: [pkg('openssl', 'security'), pkg('nano', 'regular'), pkg('linux-image-rpi', 'system'), pkg('tailscale', 'tailscale')],
  ...over,
});

let posted: unknown[] = [];

function serve(os: unknown, routes: Record<string, () => [number, unknown]> = {}, state: unknown = upToDate()): void {
  posted = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit = {}) => {
      const key = `${init.method ?? 'GET'} ${url.split('?')[0]}`;
      if (key === 'POST /api/v1/os/action') posted.push(JSON.parse(init.body as string));
      const table: Record<string, () => [number, unknown]> = {
        'GET /api/v1/update': () => [200, state],
        'POST /api/v1/update/check': () => [200, state],
        'GET /api/v1/os': () => [200, os],
        'POST /api/v1/os/action': () => [200, { schema_version: 1, code: 'accepted', operation: '0123456789abcdef' }],
        ...routes,
      };
      const [status, body] = table[key]?.() ?? [404, { error: { code: 'not_found' } }];
      return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
    }),
  );
}

const state = (over: Record<string, unknown> = {}) => ({ schema_version: 1, reason: '', plan: plan(), running: null, ...over });

afterEach(() => {
  cleanup();
  forgetSession();
  clearAdmin();
  forgetPageVersion();
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

describe('updates of the operating system', () => {
  it('offers the kernel only where the hardware can go back, and says the risk first', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    serve(state({ plan: plan({ boot: 'ready', packages: [pkg('linux-raspi', 'kernel'), pkg('rpi-eeprom', 'system')] }) }));
    render(Update);
    await fireEvent.click(await screen.findByTestId('os-apply-kernel'));
    expect(screen.getByTestId('os-kernel-risk').textContent).toBe(t.osKernelRisk);
    expect(posted).toEqual([]);
    await fireEvent.click(screen.getByTestId('os-confirm-submit'));
    await waitFor(() => expect(posted).toEqual([{ action: 'apply', plan: 'a'.repeat(64), group: 'kernel' }]));
  });

  it('shows the kernel only, where there is no way back', async () => {
    serve(state({ plan: plan({ boot: '' }) }));
    render(Update);
    const system = await screen.findByTestId('os-system');
    expect(system.textContent).toContain(t.osSystemNoFallback);
    expect(screen.queryByTestId('os-apply-kernel')).toBeNull();
  });

  it('warns that Raspberry Pi OS has no way back', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    serve(state({ plan: plan({ boot: 'direct', reboot: true, packages: [pkg('linux-image-rpi-v8', 'kernel')] }) }));
    render(Update);
    expect((await screen.findByTestId('os-kernel-direct')).textContent).toContain(t.osDirectWaiting);
    await fireEvent.click(screen.getByTestId('os-apply-kernel'));
    expect(screen.getByTestId('os-kernel-risk').textContent).toBe(t.osDirectRisk);
  });

  it('says that the new kernel did not start', async () => {
    serve(state({ plan: plan({ boot: 'failed' }) }));
    render(Update);
    expect((await screen.findByTestId('os-kernel-failed')).textContent).toContain(t.osKernelFailed);
  });

  it('lists security, other and kernel packages, and installs without the kernel', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    serve(state());
    render(Update);
    await waitFor(() => expect(screen.getByTestId('os-state').textContent).toBe(fmt('osCount', { n: 2 })));
    expect(screen.getByTestId('os-system').textContent).toContain('linux-image-rpi');
    await fireEvent.click(screen.getByTestId('os-apply-all'));
    expect(posted).toEqual([]); // asks first
    await fireEvent.click(screen.getByTestId('os-confirm-submit'));
    await waitFor(() => expect(posted).toEqual([{ action: 'apply', plan: 'a'.repeat(64), group: 'all' }]));
  });

  it('updates Tailscale from the row under the plugins', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    serve(state());
    render(Update);
    await fireEvent.click(await screen.findByTestId('upd-tailscale'));
    await waitFor(() => expect(posted).toEqual([{ action: 'apply', plan: 'a'.repeat(64), group: 'tailscale' }]));
  });

  it('says in words what a check found, and shows no size when there is nothing', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    serve(state({ plan: plan({ packages: [] }) }), {
      'GET /api/v1/os/operation': () => [200, { schema_version: 1, operation: { name: 'os.refresh', done: true, phase: '', step: 2, steps: 2, result: 'success' } }],
    });
    render(Toaster);
    render(Update);
    await fireEvent.click(await screen.findByTestId('os-refresh'));
    await waitFor(() => expect(screen.getByTestId('os-message').textContent).toContain(t.osFoundNone), { timeout: 4000 });
    expect(screen.getByTestId('os-card').textContent).not.toContain(t.updDownloadSize);
  });

  it('calls lists older than a day unknown', async () => {
    serve(state({ plan: plan({ refreshed_at: '2020-01-01T00:00:00Z' }) }));
    render(Update);
    await waitFor(() => expect(screen.getByTestId('os-state').textContent).toBe(t.osUnknown));
  });

  it('says what is missing when the root side is older', async () => {
    serve(state({ reason: 'needs_component_set', plan: null }));
    render(Update);
    await waitFor(() => expect(screen.getByTestId('os-unavailable').textContent).toBe(t.osNeedsSet));
  });
});

describe('right after an update', () => {
  it('says nothing about a wait that holds nothing back', async () => {
    serve(state(), {}, withState(upToDate(), (s) => (s.helper.cooldown_remaining_s = 5)));
    render(Update);
    await waitFor(() => expect(screen.getByTestId('upd-up-to-date')).toBeTruthy());
    expect(screen.queryByTestId('upd-cooldown')).toBeNull();
  });

  it('keeps quiet when its own check meets the helper at work', async () => {
    const checked = vi.fn((): [number, unknown] => [409, { error: { code: 'busy' } }]);
    serve(state(), { 'POST /api/v1/update/check': checked }, updateScenarios(Date.now())['never']);
    render(Update);
    await waitFor(() => expect(checked).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByTestId('os-state')).toBeTruthy());
    expect(screen.queryByTestId('upd-check-message')).toBeNull();
  });

  it('knows once that another version runs than the one that started the update', async () => {
    let version = '1.0.0';
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ version }))));
    await noteUpdateStarted();
    version = '1.1.0';
    expect(await updatedSinceStarted()).toBe(true);
    expect(await updatedSinceStarted()).toBe(false);
    forgetPageVersion();
    await noteUpdateStarted();
    expect(await updatedSinceStarted()).toBe(false); // rolled back: the same version
  });
});
