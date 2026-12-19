import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import PluginParts from './PluginParts.svelte';
import PluginsPage from './lazy/PluginsPage.svelte';
import { adoptAdmin, clearAdmin } from '../../lib/adminState.svelte';
import { fmt, t } from '../../lib/i18n';
import { overviewOf, viewOf } from '../../lib/plugins.fixtures';
import { forgetPlugins, loadPlugins, type PluginEntry } from '../../lib/plugins.svelte';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const fail = (code: string, status: number) => json({ error: { code, message: 'x', recovery: 'y', correlation_id: 'c' } }, status);
const preflight = 'a'.repeat(64);

const entry = (extra: Partial<PluginEntry> = {}): PluginEntry => ({
  id: 'tailscale',
  version: '0.1.0',
  name_key: 'plg.tailscale.name',
  summary_key: 'plg.tailscale.summary',
  state: 'active',
  failures: 0,
  host_software: ['tailscale'],
  contributions: [
    { point: 'section', page: 'network', view: 'network' },
    { point: 'dashboard.card', view: 'card' },
  ],
  texts: {
    de: { 'plg.tailscale.name': 'Tailscale', 'plg.tailscale.summary': 'Zeigt den Zustand.' },
    en: { 'plg.tailscale.name': 'Tailscale', 'plg.tailscale.summary': 'Shows the state.' },
  },
  ...extra,
});

const view = viewOf([{ type: 'status', tone: 'information', data: '' }]);

// The service side: the object, the confirmation and the views.
function stub(object: Record<string, unknown>, use: () => Response = () => json({ schema_version: 1, code: 'success' }), e = entry(), actions: string[] = []) {
  const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
    void init;
    if (url.startsWith('/api/v1/plugins/object?')) return json({ schema_version: 1, object, actions });
    if (url === '/api/v1/plugins/use') return use();
    if (url.startsWith('/api/v1/plugins/view?')) return json(view);
    if (url.startsWith('/api/v1/plugins/detail?')) return fail('plugin_unknown', 404);
    if (url.startsWith('/api/v1/plugins')) return json(overviewOf([e]));
    return Promise.reject(new TypeError('offline'));
  });
  vi.stubGlobal('fetch', fetchFn);
  return fetchFn;
}

const calls = (f: ReturnType<typeof vi.fn>, prefix: string) => f.mock.calls.map((c) => String(c[0])).filter((u) => u.startsWith(prefix));
const foreign = { ref: 'tailscale', state: 'foreign', version: '1.104.6', unit: 'active', confirmable: true, preflight };

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  forgetPlugins();
  clearAdmin();
});

describe('confirmation of a foreign object (ADR 0015 P10 H4)', () => {
  it('names the object in a core dialog, sends the id of the facts and asks the view again', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    const f = stub(foreign);
    await loadPlugins();
    render(PluginParts, { point: 'section', page: 'network' });
    await fireEvent.click(await screen.findByTestId('host-use'));
    expect(screen.getByText(fmt('hostUseRunning', { object: 'Tailscale' }))).toBeTruthy();
    expect(screen.getByText(fmt('hostUseText', { object: 'Tailscale' }))).toBeTruthy();
    expect(calls(f, '/api/v1/plugins/use')).toHaveLength(0);
    const before = calls(f, '/api/v1/plugins/view').length;
    await fireEvent.click(screen.getByTestId('host-use-confirm'));
    await waitFor(() => expect(calls(f, '/api/v1/plugins/view').length).toBeGreaterThan(before));
    const sent = f.mock.calls.find((c) => c[0] === '/api/v1/plugins/use')?.[1]?.body;
    expect(JSON.parse(String(sent))).toEqual({ id: 'tailscale', preflight });
  });

  it('says installed when the service does not run, and cancel sends nothing', async () => {
    const f = stub({ ...foreign, unit: 'inactive' });
    await loadPlugins();
    render(PluginParts, { point: 'section', page: 'network' });
    await fireEvent.click(await screen.findByTestId('host-use'));
    expect(screen.getByText(fmt('hostUseInstalled', { object: 'Tailscale' }))).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: t.plgCancel }));
    expect(screen.queryByTestId('host-use-confirm')).toBeNull();
    expect(calls(f, '/api/v1/plugins/use')).toHaveLength(0);
  });

  it('shows the refusal in the core words with the name of the object', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    stub(foreign, () => fail('host_changed', 409));
    await loadPlugins();
    render(PluginParts, { point: 'section', page: 'network' });
    await fireEvent.click(await screen.findByTestId('host-use'));
    await fireEvent.click(screen.getByTestId('host-use-confirm'));
    expect(await screen.findByText(fmt('hostErr.host_changed', { object: 'Tailscale' }))).toBeTruthy();
  });

  it('offers nothing for any other object, and nothing on the dashboard card', async () => {
    for (const object of [
      { ...foreign, state: 'in_use', confirmable: false },
      { ...foreign, state: 'absent', confirmable: false },
      { ...foreign, confirmable: false },
    ]) {
      const f = stub(object);
      await loadPlugins();
      const section = render(PluginParts, { point: 'section', page: 'network' });
      await waitFor(() => expect(calls(f, '/api/v1/plugins/object')).toHaveLength(1));
      expect(screen.queryByTestId('host-use')).toBeNull();
      section.unmount();
      forgetPlugins();
    }
    const f = stub(foreign);
    await loadPlugins();
    render(PluginParts, { point: 'dashboard.card' });
    await waitFor(() => expect(calls(f, '/api/v1/plugins/view')).toHaveLength(1));
    expect(calls(f, '/api/v1/plugins/object')).toHaveLength(0);
  });
});

describe('takeover of an existing object (D-C130)', () => {
  it('asks in its own dialog and sends adopt, also for one already in use', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    const f = stub({ ...foreign, state: 'in_use', confirmable: false }, undefined, entry(), ['adopt']);
    await loadPlugins();
    render(PluginParts, { point: 'section', page: 'network' });
    await fireEvent.click(await screen.findByTestId('host-adopt'));
    expect(screen.queryByTestId('host-use')).toBeNull();
    expect(screen.getByText(fmt('hostAdoptText', { object: 'Tailscale' }))).toBeTruthy();
    await fireEvent.click(screen.getByTestId('host-use-confirm'));
    await waitFor(() => expect(calls(f, '/api/v1/plugins/use')).toHaveLength(1));
    const sent = f.mock.calls.find((c) => c[0] === '/api/v1/plugins/use')?.[1]?.body;
    expect(JSON.parse(String(sent))).toEqual({ id: 'tailscale', preflight, adopt: true });
  });
});

describe('a plugin that is not offered (ADR 0016 T6)', () => {
  it('is listed with the reason and without a button', async () => {
    stub(foreign, undefined, entry({ state: 'unavailable', reason: 'platform', reason_detail: 'tun_absent', contributions: [], host_software: undefined }));
    render(PluginsPage);
    const line = await screen.findByTestId('plg-reason-tailscale');
    expect(line.textContent).toBe(fmt('plgNotOffered', { reason: t['plgReasonDetail.tun_absent'] }));
    const card = screen.getByTestId('plg-entry-tailscale');
    expect(card.querySelectorAll('button')).toHaveLength(0);
  });
});
