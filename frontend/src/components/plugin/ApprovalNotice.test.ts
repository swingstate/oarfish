import { afterEach, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import Framed from './lazy/Framed.svelte';
import PluginPage from './lazy/PluginPage.svelte';
import { adoptAdmin, clearAdmin } from '../../lib/adminState.svelte';
import { msg } from '../../lib/i18n';
import { overviewOf, probeDetail, probeEntry, viewOf } from '../../lib/plugins.fixtures';
import { contributions, forgetPlugins, loadPlugins } from '../../lib/plugins.svelte';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

function stub(state: string, manage: () => Response = () => json({ schema_version: 1, code: 'success' })) {
  const posts: unknown[] = [];
  const fetchFn = vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/v1/plugins/manage') {
      posts.push(JSON.parse(String(init?.body)));
      return manage();
    }
    if (url.startsWith('/api/v1/plugins/detail')) return json(probeDetail(state));
    if (url.startsWith('/api/v1/plugins/view')) return json(viewOf([]));
    if (url.startsWith('/api/v1/plugins')) return json(overviewOf([probeEntry(state)]));
    return Promise.reject(new TypeError('offline'));
  });
  vi.stubGlobal('fetch', fetchFn);
  return { fetchFn, posts };
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  forgetPlugins();
  clearAdmin();
});

it('says on the page of an extension that a confirmation is needed, and confirms it there', async () => {
  adoptAdmin({ open: true, remaining_seconds: 600 });
  const { fetchFn, posts } = stub('needs_approval');
  render(PluginPage, { plugin: probeEntry('needs_approval'), view: 'start' });
  const notice = await screen.findByTestId('plg-approval-probe');
  expect(notice.textContent).toContain(msg('plgState.needs_approval'));
  expect(notice.textContent).toContain(msg('plgReason.new_capabilities'));
  await fireEvent.click(within(notice).getByTestId('plg-approve'));
  const dialog = await screen.findByTestId('plg-approve-dialog');
  expect(within(dialog).getByTestId('plg-dialog-caps').textContent).toContain(msg('plgCap.system.read'));
  expect(posts).toEqual([]);
  await fireEvent.click(within(dialog).getByTestId('plg-dialog-confirm'));
  await waitFor(() => expect(posts).toEqual([{ id: 'probe', op: 'approve' }]));
  // The list is read again, and the view with the new permissions.
  await waitFor(() => expect(fetchFn.mock.calls.some((c) => c[0] === '/api/v1/plugins?fresh=1')).toBe(true));
  await waitFor(() => expect(fetchFn.mock.calls.filter((c) => c[0].startsWith('/api/v1/plugins/view')).length).toBe(2));
});

it('shows after an update only the new permissions, and the rest behind Details', async () => {
  const detail = probeDetail('needs_approval');
  detail.capabilities = [
    { id: 'system.read', reason_key: 'plg.probe.why.system_read', granted: true },
    { id: 'container.deploy', reason_key: 'plg.probe.text', granted: false },
  ];
  vi.stubGlobal('fetch', vi.fn(async (url: string) => json(url.startsWith('/api/v1/plugins/detail') ? detail : viewOf([]))));
  render(PluginPage, { plugin: probeEntry('needs_approval'), view: 'start' });
  await fireEvent.click(await screen.findByTestId('plg-approve'));
  const caps = await screen.findByTestId('plg-dialog-caps');
  expect(caps.textContent?.trim()).toBe(msg('plgCap.container.deploy'));
  const more = screen.getByTestId<HTMLDetailsElement>('plg-dialog-details');
  expect(more.open).toBe(false);
  expect(more.textContent).toContain('system.read');
  expect(more.textContent).toContain('Zeigt den Arbeitsspeicher.');
});

it('shows a refusal of the confirmation', async () => {
  adoptAdmin({ open: true, remaining_seconds: 600 });
  stub('needs_approval', () => json({ error: { code: 'state_unexpected' } }, 409));
  render(PluginPage, { plugin: probeEntry('needs_approval'), view: 'start' });
  await fireEvent.click(await screen.findByTestId('plg-approve'));
  await fireEvent.click(await screen.findByTestId('plg-dialog-confirm'));
  expect(await screen.findByRole('alert')).toBeTruthy();
});

it('shows no notice while the extension is active', async () => {
  stub('active');
  render(PluginPage, { plugin: probeEntry('active'), view: 'start' });
  expect(screen.queryByTestId('plg-approval-probe')).toBeNull();
});

it.each([true, false])('shows the notice at a section, not at a dashboard card (bare: %s)', async (bare) => {
  stub('needs_approval');
  const plugin = probeEntry('needs_approval');
  render(Framed, { plugin, c: plugin.contributions[1], page: 'device', bare });
  expect(screen.getByTestId('plg-approval-probe')).toBeTruthy();
  cleanup();
  render(Framed, { plugin, c: plugin.contributions[2], card: true });
  expect(screen.queryByTestId('plg-approval-probe')).toBeNull();
});

it('keeps the parts of an extension that waits for a confirmation in their places', async () => {
  stub('needs_approval');
  await loadPlugins();
  expect(contributions('section').map(({ plugin }) => plugin.id)).toEqual(['probe']);
});
