import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import AppsUsage from './AppsUsage.svelte';
import type { Container, PluginEntry } from '../../../lib/plugins.svelte';

const id = (c: string) => c.repeat(64);
const MiB = 1024 * 1024;
const plugin = { id: 'containers' } as PluginEntry;
const usage = (containers: unknown[]) => ({
  schema_version: 1, cpu_percent: 5, memory_used_bytes: 1, memory_total_bytes: 1024 * MiB, memory_estimated: false, units: [], containers,
});

function serve(usageBody: unknown, sizes: unknown, sizesStatus = 200): void {
  vi.stubGlobal('fetch', vi.fn(async (u: string) =>
    String(u).includes('view=sizes') ? new Response(JSON.stringify(sizes), { status: sizesStatus }) : new Response(JSON.stringify(usageBody))));
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

test('an app with a second container counts both', async () => {
  serve(
    usage([
      { id: id('a'), cpu_percent: 2, memory_bytes: 100 * MiB, memory_limit_bytes: 384 * MiB },
      { id: id('b'), cpu_percent: 3, memory_bytes: 50 * MiB, memory_limit_bytes: 384 * MiB },
    ]),
    { schema_version: 1, sizes: [{ id: id('a'), app_kib: 2048, data_kib: 1024 }] },
  );
  render(AppsUsage, { onopen: () => undefined, plugin, rows: [{ id: id('a'), part_id: id('b'), name: 'safebucket', image: 'x', state: 'running' }] as Container[] });
  await vi.waitFor(() => expect(screen.getByTestId('apps-use-row').textContent).toContain('3,0 MiB'));
  const text = screen.getByTestId('apps-use-row').textContent ?? '';
  expect(text).toContain('5 %');
  expect(text).toContain('150,0 MiB');
  expect(text).toContain('768,0 MiB');
  expect(text).toContain('davon Daten 1,0 MiB');
});

test('what cannot be measured is a dash, and a stopped app says so', async () => {
  serve(usage([]), { error: { code: 'bad_request' } }, 409);
  render(AppsUsage, { onopen: () => undefined, plugin, rows: [{ id: id('a'), name: 'web', image: 'x', state: 'exited' }] as Container[] });
  await vi.waitFor(() => expect(screen.getByTestId('apps-disk-total').textContent).toBe('–'));
  expect(screen.getByTestId('apps-use-row').textContent).toContain('gestoppt');
});

test('without an app nothing is added up', async () => {
  serve(usage([]), {});
  render(AppsUsage, { onopen: () => undefined, plugin, rows: [] });
  expect(await screen.findByText(/Noch keine App/)).toBeTruthy();
  expect(vi.mocked(fetch).mock.calls.some(([u]) => String(u).includes('sizes'))).toBe(false);
});
