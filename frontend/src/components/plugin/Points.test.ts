import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import App from '../../App.svelte';
import Device from '../../pages/Device.svelte';
import PluginObjectActions from './PluginObjectActions.svelte';
import PluginParts from './PluginParts.svelte';
import Part from './lazy/Part.svelte';
import { piZero2W } from '../../lib/device.fixtures';
import { FakeEventSource } from '../../lib/eventsource.fake';
import { hostFixture } from '../../lib/host.fixtures';
import { fmt, t } from '../../lib/i18n';
import { overviewOf, probeEntry, viewOf } from '../../lib/plugins.fixtures';
import { forgetPlugins, loadPlugins, type PluginEntry } from '../../lib/plugins.svelte';
import { signedIn } from '../../lib/session.fixtures';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const fail = (code: string, status: number) => json({ error: { code, message: 'x', recovery: 'y', correlation_id: 'c' } }, status);

// The service side: the list, and the views by their query.
function stub(entries: PluginEntry[], view: (q: URLSearchParams) => Response | Promise<Response>, system = 'ok') {
  const fetchFn = vi.fn(async (url: string) => {
    if (url.startsWith('/api/v1/plugins/view?')) return view(new URLSearchParams(url.split('?')[1]));
    if (url.startsWith('/api/v1/plugins')) return json(overviewOf(entries, system));
    if (url === '/api/v1/session') return json(signedIn);
    if (url === '/api/v1/host') return json(hostFixture);
    if (url === '/api/v1/device') return json(piZero2W);
    return Promise.reject(new TypeError('offline'));
  });
  vi.stubGlobal('fetch', fetchFn);
  return fetchFn;
}

const viewCalls = (f: ReturnType<typeof vi.fn>) => f.mock.calls.map((c) => String(c[0])).filter((u) => u.startsWith('/api/v1/plugins/view'));
const ready = viewOf([{ type: 'status', tone: 'information', label_key: 'plg.probe.status.ready' }]);

beforeEach(() => {
  FakeEventSource.reset();
  vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  forgetPlugins();
  location.hash = '';
});

describe('extension points (contract 2, table C-6)', () => {
  it('draws nothing and asks nothing without an active plugin', async () => {
    for (const state of ['available', 'installed']) {
      const f = stub([probeEntry(state)], () => json(ready));
      await loadPlugins();
      const { container, unmount } = render(PluginParts, { point: 'section', page: 'device' });
      const actions = render(PluginObjectActions, { object: 'service', objectRef: 'ssh.service' });
      expect(container.textContent?.trim()).toBe('');
      expect(actions.container.textContent?.trim()).toBe('');
      expect(viewCalls(f)).toHaveLength(0);
      unmount();
      actions.unmount();
    }
  });

  it('shows a section as a card of the core with the plugin name, after asking for its view', async () => {
    const f = stub([probeEntry()], () => json(ready));
    await loadPlugins();
    render(PluginParts, { point: 'section', page: 'device' });
    expect(await screen.findByText('Bereit')).toBeTruthy();
    expect(screen.getByRole('region', { name: 'Probe' })).toBeTruthy();
    expect(screen.getByText(fmt('plgFrameLine', { name: 'Probe' }))).toBeTruthy();
    expect(viewCalls(f)).toEqual(['/api/v1/plugins/view?id=probe&point=section&view=device&page=device']);
  });

  it('keeps a failing section inside its card, with the core words and a retry', async () => {
    let n = 0;
    stub([probeEntry()], () => (n++ === 0 ? fail('plugin_failed', 502) : json(ready)));
    await loadPlugins();
    render(PluginParts, { point: 'section', page: 'device' });
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain(t.plgPartError);
    expect(alert.textContent).not.toContain('x'.repeat(2));
    await fireEvent.click(within(alert.closest('[data-state]') as HTMLElement).getByRole('button', { name: t.plgRetry }));
    expect(await screen.findByText('Bereit')).toBeTruthy();
  });

  it('starts nothing for a failed plugin and links to the page Erweiterungen', async () => {
    const f = stub([{ ...probeEntry(), state: 'failed' }], () => json(ready));
    await loadPlugins();
    render(Part, { plugin: { ...probeEntry(), state: 'failed' }, query: { id: 'probe', point: 'section', view: 'device', page: 'device' }, level: 3 });
    expect(await screen.findByText(t.plgPartFailed)).toBeTruthy();
    expect(screen.getByRole('link', { name: t.plgToPluginsPage }).getAttribute('href')).toBe('#/plugins');
    expect(viewCalls(f)).toHaveLength(0);
  });

  it('keeps the parts of a failed plugin in place, each with the error state and the link (contract 6)', async () => {
    const failed = { ...probeEntry(), state: 'failed' };
    const f = stub([failed], () => json(ready));
    await loadPlugins();
    render(PluginParts, { point: 'section', page: 'device' });
    expect(await screen.findByText(t.plgPartFailed)).toBeTruthy();
    expect(screen.getByRole('link', { name: t.plgToPluginsPage }).getAttribute('href')).toBe('#/plugins');
    expect(viewCalls(f)).toHaveLength(0);
  });

  it('shows no part at all while the emergency switch is set', async () => {
    const f = stub([probeEntry()], () => json(ready), 'disabled');
    await loadPlugins();
    const { container } = render(PluginParts, { point: 'section', page: 'device' });
    const actions = render(PluginObjectActions, { object: 'service', objectRef: 'ssh.service' });
    await new Promise((r) => setTimeout(r, 100));
    expect(container.textContent?.trim()).toBe('');
    expect(actions.container.textContent?.trim()).toBe('');
    expect(viewCalls(f)).toHaveLength(0);
  });

  it('shows at most four plugin parts in one place, then "Weitere Erweiterungen"', async () => {
    const many = ['aaaa', 'bbbb', 'cccc', 'dddd', 'eeee'].map((id) => ({ ...probeEntry(), id }));
    stub(many, () => json(ready));
    await loadPlugins();
    render(PluginParts, { point: 'section', page: 'device' });
    await waitFor(() => expect(screen.getAllByText('Bereit')).toHaveLength(4));
    expect(screen.getByTestId('plg-more').textContent).toBe(t.plgMore);
    expect(screen.queryByTestId('plg-frame-eeee-section')).toBeNull();
  });

  it('keeps the last card answer with "Veraltet" when a refresh fails', async () => {
    let n = 0;
    stub([probeEntry()], () => (n++ === 0 ? json(ready) : fail('plugins_busy', 503)));
    await loadPlugins();
    render(Part, { plugin: probeEntry(), query: { id: 'probe', point: 'dashboard.card', view: 'card' }, level: 3, card: true, refreshMs: 30 });
    expect(await screen.findByText('Bereit')).toBeTruthy();
    expect(await screen.findByText(t.staleBadge)).toBeTruthy();
    expect(screen.getByText('Bereit')).toBeTruthy();
  });

  it('lists object actions after the core actions and opens their view with the object reference', async () => {
    const f = stub([probeEntry()], () => json(viewOf([{ type: 'text', data: 'ssh.service' }])));
    await loadPlugins();
    render(PluginObjectActions, { object: 'service', objectRef: 'ssh.service' });
    expect(screen.getByText(t.plgMoreActions)).toBeTruthy();
    const button = screen.getByRole('button', { name: fmt('plgActionOf', { label: 'Dienst prüfen', name: 'Probe' }) });
    await fireEvent.click(button);
    expect(await screen.findByTestId('plg-probe-object-dialog')).toBeTruthy();
    await waitFor(() => expect(viewCalls(f)).toEqual(['/api/v1/plugins/view?id=probe&point=object.action&view=service&object=service&ref=ssh.service']));
  });

  it('names the plugin once when the label of an object action already names it', async () => {
    const entry = probeEntry();
    entry.texts = { ...entry.texts, de: { ...entry.texts?.de, 'plg.probe.action.service': 'In Probe zeigen' } };
    stub([entry], () => json(ready));
    await loadPlugins();
    render(PluginObjectActions, { object: 'service', objectRef: 'ssh.service' });
    expect(screen.getByRole('button', { name: 'In Probe zeigen' })).toBeTruthy();
  });

  it('keeps the Gerät page complete when the section hangs or fails', async () => {
    stub([probeEntry()], () => fail('plugin_failed', 502));
    await loadPlugins();
    render(Device);
    expect(await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0')).toBeTruthy();
    expect(await screen.findByText(t.plgPartError)).toBeTruthy();
    expect(screen.getByRole('heading', { level: 1, name: t.deviceTitle })).toBeTruthy();
    expect(screen.getByRole('region', { name: t.hostHeading })).toBeTruthy();
  });
});

describe('navigation with plugins (specification 7.2, contract 2.1)', () => {
  it('has no entry "Erweiterungen" without an available plugin, and the address falls back', async () => {
    stub([], () => json(ready));
    location.hash = '#/plugins';
    render(App);
    const nav = await screen.findByRole('navigation', { name: t.navLabel });
    await waitFor(() => expect(screen.getByRole('heading', { level: 1, name: t.dashboardTitle })).toBeTruthy());
    expect(within(nav).queryByRole('link', { name: t.navPlugins })).toBeNull();
  });

  it('has the entry while a plugin fits; a plugin page has no entry of its own and Erweiterungen stays current (D-C135)', async () => {
    stub([probeEntry()], () => json(ready));
    location.hash = '#/x/probe/start';
    render(App);
    const nav = await screen.findByRole('navigation', { name: t.navLabel });
    const entry = await within(nav).findByRole('link', { name: t.navPlugins });
    expect(within(nav).queryByRole('link', { name: 'Probe' })).toBeNull();
    expect(within(nav).getAllByRole('link', { current: 'page' })).toEqual([entry]);
    expect(await screen.findByRole('heading', { level: 1, name: 'Probe' })).toBeTruthy();
    expect(await screen.findByText('Bereit')).toBeTruthy();
    // The page leads back to the page Erweiterungen.
    expect(screen.getByRole('link', { name: t.plgBackToList }).getAttribute('href')).toBe('#/plugins');
  });

  it('opens a plugin page from its row on Erweiterungen and goes back', async () => {
    stub([probeEntry()], () => json(ready));
    location.hash = '#/plugins';
    render(App);
    const open = await screen.findByRole('link', { name: fmt('plgOpenPageOf', { name: 'Probe' }) });
    expect(open.textContent).toBe(t.plgOpenPage);
    await fireEvent.click(open);
    expect(await screen.findByRole('heading', { level: 1, name: 'Probe' })).toBeTruthy();
    await fireEvent.click(screen.getByRole('link', { name: t.plgBackToList }));
    expect(await screen.findByRole('heading', { level: 1, name: t.navPlugins })).toBeTruthy();
  });

  it('keeps the plugin page of a failed plugin, with the error state and no start', async () => {
    const f = stub([{ ...probeEntry(), state: 'failed' }], () => json(ready));
    location.hash = '#/x/probe/start';
    render(App);
    const nav = await screen.findByRole('navigation', { name: t.navLabel });
    expect(await within(nav).findByRole('link', { name: t.navPlugins, current: 'page' })).toBeTruthy();
    expect(within(nav).queryByRole('link', { name: 'Probe' })).toBeNull();
    expect(await screen.findByText(t.plgPartFailed)).toBeTruthy();
    expect(viewCalls(f)).toHaveLength(0);
  });

  it('shows the first page for the address of an inactive plugin', async () => {
    stub([probeEntry('installed')], () => json(ready));
    location.hash = '#/x/probe/start';
    render(App);
    const nav = await screen.findByRole('navigation', { name: t.navLabel });
    expect(await within(nav).findByRole('link', { name: t.navPlugins })).toBeTruthy();
    expect(within(nav).queryByRole('link', { name: 'Probe' })).toBeNull();
    expect(screen.getByRole('heading', { level: 1, name: t.dashboardTitle })).toBeTruthy();
  });
});
