import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import HostPackage from './lazy/HostPackage.svelte';
import { adoptAdmin, clearAdmin } from '../../lib/adminState.svelte';
import { fmt, t } from '../../lib/i18n';
import type { PluginEntry } from '../../lib/plugins.svelte';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const fail = (code: string, status: number) => json({ error: { code, message: 'x', recovery: 'y', correlation_id: 'c' } }, status);
const preflight = 'a'.repeat(64);
const planId = 'b'.repeat(64);
const id = '0123456789abcdef';

const plugin: PluginEntry = {
  id: 'tailscale',
  name_key: 'plg.tailscale.name',
  state: 'active',
  failures: 0,
  host_software: ['tailscale'],
  contributions: [],
  texts: { de: { 'plg.tailscale.name': 'Tailscale' }, en: { 'plg.tailscale.name': 'Tailscale' } },
};

const plan = {
  id: planId,
  distribution: 'debian trixie',
  packages: [
    { name: 'iptables', version: '1.8.11', upgrade: true },
    { name: 'tailscale', version: '1.106.6', upgrade: false },
  ],
  download_bytes: 37_800_000,
  installed_kib: 70_000,
  free_bytes: 2_000_000_000,
};
const absent = { ref: 'tailscale', state: 'absent', confirmable: false, preflight };
const managed = { ...absent, state: 'managed' };
const object = (o: object, actions: string[], operation?: string) => ({ schema_version: 1, object: o, actions, operation });
const step = (name: string, extra: object) => ({ schema_version: 1, operation: { name, done: false, phase: '', step: 0, steps: 5, ...extra } });
const done = (name: string, result: string, extra: object = {}) => step(name, { done: true, step: 5, result, ...extra });

// The service side: the object answers in order, the last one stays.
function stub(objects: object[], operations: object[], start: () => Response = () => json({ schema_version: 1, code: 'accepted', operation: id })) {
  const next = (list: object[]) => (list.length > 1 ? list.shift() : list[0]);
  const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
    void init;
    if (url.startsWith('/api/v1/plugins/object?')) return json(next(objects));
    if (url === '/api/v1/plugins/package') return start();
    if (url.startsWith('/api/v1/plugins/operation?')) return json(next(operations));
    return Promise.reject(new TypeError('offline'));
  });
  vi.stubGlobal('fetch', fetchFn);
  return fetchFn;
}

const posts = (f: ReturnType<typeof stub>) => f.mock.calls.filter((c) => c[0] === '/api/v1/plugins/package').map((c) => JSON.parse(String(c[1]?.body)));
const show = (onchanged = vi.fn()) => render(HostPackage, { plugin, onchanged, pollMs: 1 });

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  clearAdmin();
});

describe('installation and removal of the package (ADR 0016 T2, T9)', () => {
  it('plans, shows the plan with what it means in a dialog of the core, installs and reports the end', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    const f = stub(
      [object(absent, ['install']), object(absent, ['install']), object(managed, ['remove'])],
      [done('tailscale.plan', 'success', { plan }), done('tailscale.install', 'success')],
    );
    const onchanged = vi.fn();
    show(onchanged);
    await fireEvent.click(await screen.findByTestId('pkg-install'));
    expect(await screen.findByTestId('pkg-install-confirm')).toBeTruthy();
    expect(posts(f)).toEqual([{ id: 'tailscale', action: 'plan', plan: '', preflight }]);
    for (const key of ['pkgIptables', 'pkgAutostart', 'pkgLogs', 'pkgSystem', 'pkgSettings', 'pkgFirewall']) {
      expect(screen.getByText(fmt(key, { object: 'Tailscale' }))).toBeTruthy();
    }
    expect(screen.getByText(fmt('pkgSource', { distribution: 'debian trixie' }))).toBeTruthy();
    expect(screen.getByTestId('pkg-packages').textContent).toContain(fmt('pkgUpgrade', { name: 'iptables', version: '1.8.11' }));
    expect(screen.getByText(fmt('pkgSizes', { download: 37.8, installed: 71.7, free: 2000 }))).toBeTruthy();
    expect(onchanged).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByTestId('pkg-install-confirm'));
    expect(await screen.findByText(fmt('pkgInstalled', { object: 'Tailscale' }))).toBeTruthy();
    expect(posts(f)[1]).toEqual({ id: 'tailscale', action: 'install', plan: planId, preflight });
    await waitFor(() => expect(onchanged).toHaveBeenCalledOnce());
    expect(await screen.findByTestId('pkg-remove')).toBeTruthy();
    expect(screen.queryByTestId('pkg-install')).toBeNull();
  });

  it('names in the removal dialog what stays, and removes only after the confirmation', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    const f = stub([object(managed, ['remove']), object(absent, ['install'])], [done('tailscale.remove', 'success')]);
    show();
    await fireEvent.click(await screen.findByTestId('pkg-remove'));
    expect(screen.getByText(fmt('pkgRemoveKeeps', { object: 'Tailscale' }))).toBeTruthy();
    expect(screen.getByText(fmt('pkgRemoveMasked', { object: 'Tailscale' }))).toBeTruthy();
    expect(posts(f)).toHaveLength(0);
    await fireEvent.click(screen.getByTestId('pkg-remove-confirm'));
    expect(await screen.findByText(fmt('pkgRemoved', { object: 'Tailscale' }))).toBeTruthy();
    expect(posts(f)).toEqual([{ id: 'tailscale', action: 'remove', plan: '', preflight }]);
  });

  it('offers the sign-out first while the device is signed in (T9)', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    const f = stub([object(managed, ['remove'])], []);
    const inner = f.getMockImplementation()!;
    f.mockImplementation(async (url: string, init?: RequestInit) => {
      if (url.startsWith('/api/v1/plugins/control?')) return json({ schema_version: 1, object_state: 'managed', code: 'success', state: 'Running', connected: true, actions: ['down', 'logout'] });
      if (url === '/api/v1/plugins/control') return json({ schema_version: 1, code: 'success' });
      return inner(url, init);
    });
    const onchanged = vi.fn();
    show(onchanged);
    await fireEvent.click(await screen.findByTestId('pkg-remove'));
    await fireEvent.click(await screen.findByTestId('pkg-sign-out'));
    expect(await screen.findByText(t.ctlLoggedOut)).toBeTruthy();
    expect(screen.queryByTestId('pkg-sign-out')).toBeNull();
    expect(screen.getByTestId('pkg-remove-confirm')).toBeTruthy();
    const sent = f.mock.calls.filter((c) => c[0] === '/api/v1/plugins/control').map((c) => JSON.parse(String(c[1]?.body)));
    expect(sent).toEqual([{ id: 'tailscale', action: 'logout' }]);
    expect(posts(f)).toHaveLength(0);
    expect(onchanged).toHaveBeenCalledOnce();
  });

  it('shows the sentence of a refusal at the start and of a failed end', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    stub([object(absent, ['install'])], [done('tailscale.plan', 'source_unreachable')]);
    show();
    await fireEvent.click(await screen.findByTestId('pkg-install'));
    expect(await screen.findByText(fmt('hostErr.source_unreachable', { object: 'Tailscale' }))).toBeTruthy();
    expect(screen.queryByTestId('pkg-install-confirm')).toBeNull();
    cleanup();
    stub([object(absent, ['install'])], [], () => fail('os_busy', 409));
    show();
    await fireEvent.click(await screen.findByTestId('pkg-install'));
    expect(await screen.findByText(fmt('hostErr.os_busy', { object: 'Tailscale' }))).toBeTruthy();
  });

  it('follows an operation that runs when the page is opened', async () => {
    const f = stub(
      [object(absent, [], id), object(managed, ['remove'])],
      [step('tailscale.install', { phase: 'installing', step: 4 }), step('tailscale.install', { phase: 'installing', step: 4 }), done('tailscale.install', 'partial')],
    );
    show();
    expect((await screen.findAllByText(fmt('pkgPhaseInstalling', { object: 'Tailscale' }))).length).toBeGreaterThan(0);
    expect(screen.getByText(t.pkgTakesTime)).toBeTruthy();
    expect(screen.queryByRole('button')).toBeNull();
    expect(await screen.findByText(fmt('hostErr.partial', { object: 'Tailscale' }))).toBeTruthy();
    expect(posts(f)).toHaveLength(0);
  });

  it('offers nothing and asks nothing further where the core offers nothing', async () => {
    const f = stub([object({ ...absent, state: 'foreign' }, [])], []);
    show();
    await waitFor(() => expect(f).toHaveBeenCalledTimes(1));
    expect(screen.queryByRole('button')).toBeNull();
    await new Promise((r) => setTimeout(r, 20));
    expect(f).toHaveBeenCalledTimes(1);
  });
});

describe('complete removal (D-C130)', () => {
  it('asks in its own dialog and sends purge', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    const foreign = { ...absent, state: 'foreign' };
    const f = stub([object(foreign, ['adopt', 'purge']), object(absent, ['install'])], [done('tailscale.purge', 'success')]);
    show();
    await fireEvent.click(await screen.findByTestId('pkg-purge'));
    expect(screen.getByText(fmt('pkgPurgeText', { object: 'Tailscale' }))).toBeTruthy();
    await fireEvent.click(screen.getByTestId('pkg-remove-confirm'));
    expect(await screen.findByText(fmt('pkgRemoved', { object: 'Tailscale' }))).toBeTruthy();
    expect(posts(f)).toEqual([{ id: 'tailscale', action: 'purge', plan: '', preflight }]);
    expect(await screen.findByTestId('pkg-install')).toBeTruthy();
  });
});
