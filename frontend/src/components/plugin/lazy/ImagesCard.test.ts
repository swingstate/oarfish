import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { adoptAdmin } from '../../../lib/adminState.svelte';
import type { PluginEntry } from '../../../lib/plugins.svelte';
import ImagesCard from './ImagesCard.svelte';

vi.mock('../../../lib/admin.svelte', () => ({ withAdmin: (run: () => Promise<unknown>) => run() }));

// The mode is open: the password field has its own tests.
beforeEach(() => adoptAdmin({ open: true, remaining_seconds: 900 }));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

test('deletes only an image nothing uses, after a yes', async () => {
  const sent: unknown[] = [];
  const used = 'a'.repeat(64);
  const images = [
    { id: '1'.repeat(64), name: 'docker.io/library/web:latest', size_kib: 2048, used: [used] },
    { id: '2'.repeat(64), name: 'docker.io/library/old', size_kib: 1024 },
    { id: '3'.repeat(64), name: 'docker.io/library/before', size_kib: 1024, kept: true },
  ];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') sent.push(JSON.parse(String(init.body)));
      return new Response(JSON.stringify({ schema_version: 1, images }));
    }),
  );
  render(ImagesCard, { plugin: { id: 'containers' } as PluginEntry, rows: [{ id: used, name: 'web', image: 'web', state: 'running' }], errorText: (c: string) => c });
  expect(await screen.findByText('library/old')).toBeTruthy();
  expect(screen.getAllByTestId('image-row')).toHaveLength(2);
  expect(screen.getAllByTestId('image-row-unused')).toHaveLength(1);
  expect(screen.getAllByTestId('image-remove')).toHaveLength(1);
  await fireEvent.click(screen.getByTestId('image-remove'));
  expect(sent).toEqual([]);
  await fireEvent.click(screen.getByTestId('image-remove-confirm'));
  expect(sent).toEqual([{ id: 'containers', engine: 'podman', step: 'image_remove', image: '2'.repeat(64) }]);
});

test('says which image is being deleted while all unused ones go', async () => {
  const images = [
    { id: '1'.repeat(64), name: 'docker.io/library/first', size_kib: 1024 },
    { id: '2'.repeat(64), name: 'docker.io/library/second', size_kib: 1024 },
  ];
  const answer = () => new Response(JSON.stringify({ schema_version: 1, images }));
  const open: (() => void)[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) =>
      init?.method === 'POST' ? new Promise<Response>((done) => open.push(() => done(answer()))) : Promise.resolve(answer()),
    ),
  );
  render(ImagesCard, { plugin: { id: 'containers' } as PluginEntry, rows: [], errorText: (c: string) => c });
  await fireEvent.click(await screen.findByTestId('images-delete-all'));
  await fireEvent.click(screen.getByTestId('images-delete-all-confirm'));
  await vi.waitFor(() => expect(screen.getByTestId('images-progress').textContent).toContain('Image 1 von 2: library/first'));
  open[0]!();
  await vi.waitFor(() => expect(screen.getByTestId('images-progress').textContent).toContain('Image 2 von 2: library/second'));
  open[1]!();
  await vi.waitFor(() => expect(screen.queryByTestId('images-progress')).toBeNull());
});
