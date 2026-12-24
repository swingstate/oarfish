import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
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
  answer({ schema_version: 1, engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'web', image: 'nginx', state: 'running' }], more: false }], control: true });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  expect(await screen.findByText('web')).toBeTruthy();
  expect(screen.getByTestId('cnt-stop')).toBeTruthy();
  expect(screen.queryByTestId('cnt-start')).toBeNull();
});

test('shows nothing when there is no engine', async () => {
  answer({ schema_version: 1, engines: [], control: true });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await new Promise((r) => setTimeout(r, 20));
  expect(screen.queryByTestId('apps-settings')).toBeNull();
  expect(screen.queryByRole('alert')).toBeNull();
});

test('offers the use of a Docker that was there', async () => {
  answer({ schema_version: 1, engines: [{ engine: 'docker', usable: false, preflight: 'b'.repeat(64), rows: [], more: false }], control: true });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  expect(await screen.findByTestId('cnt-use')).toBeTruthy();
  expect(screen.queryByTestId('cnt-start')).toBeNull();
});

test('counts the apps of both engines and filters them', async () => {
  const row = (c: string, name: string, state: string) => ({ id: c.repeat(64), name, image: 'img', state });
  answer({
    schema_version: 1,
    control: true,
    engines: [
      { engine: 'podman', usable: true, rows: [row('a', 'web', 'running')], more: false },
      { engine: 'docker', usable: true, rows: [row('b', 'grafana', 'exited')], more: false },
    ],
  });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  expect(await screen.findByText('grafana')).toBeTruthy();
  expect(screen.getAllByTestId('cnt-row')).toHaveLength(2);
  await fireEvent.input(screen.getByRole('searchbox'), { target: { value: 'graf' } });
  expect(screen.getAllByTestId('cnt-row')).toHaveLength(1);
});
