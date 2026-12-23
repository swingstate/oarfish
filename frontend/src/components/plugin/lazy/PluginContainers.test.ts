import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import PluginContainers from './PluginContainers.svelte';
import type { PluginEntry } from '../../../lib/plugins.svelte';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const id = 'a'.repeat(64);

function answer(body: unknown, status = 200): void {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status })));
}

test('lists the containers with the steps that fit their state', async () => {
  answer({ schema_version: 1, rows: [{ id, name: 'web', image: 'nginx', state: 'running' }], more: false, control: true });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  expect(await screen.findByText('web')).toBeTruthy();
  expect(screen.getByTestId('cnt-stop')).toBeTruthy();
  expect(screen.queryByTestId('cnt-start')).toBeNull();
});

test('shows nothing when Oarfish set up no engine', async () => {
  answer({ error: { code: 'host_not_managed' } }, 409);
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await new Promise((r) => setTimeout(r, 20));
  expect(screen.queryByRole('heading')).toBeNull();
  expect(screen.queryByRole('alert')).toBeNull();
});
