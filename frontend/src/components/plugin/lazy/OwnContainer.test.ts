import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { adoptAdmin } from '../../../lib/adminState.svelte';
import { foldersValid, insideValid, portsValid, suggestName } from '../../../lib/ownContainer';
import { forgetPlugins, type PluginEntry } from '../../../lib/plugins.svelte';
import PluginContainers from './PluginContainers.svelte';

vi.mock('../../../lib/admin.svelte', () => ({ withAdmin: (run: () => Promise<unknown>) => run() }));

// The mode is open: the password field has its own tests.
beforeEach(() => adoptAdmin({ open: true, remaining_seconds: 900 }));

afterEach(() => {
  cleanup();
  forgetPlugins();
  vi.unstubAllGlobals();
});

const id = 'a'.repeat(64);
const planID = 'b'.repeat(64);
const plugin = { id: 'containers' } as PluginEntry;

function server(rows: unknown[], answers: Record<string, unknown>, result = 'success'): { url: string; body: Record<string, unknown> }[] {
  const sent: { url: string; body: Record<string, unknown> }[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const path = String(url).split('?')[0]!;
      if (init?.method === 'POST') {
        const body = JSON.parse(String(init.body)) as Record<string, unknown>;
        sent.push({ url: path, body });
        const a = path.endsWith('/own/folders') ? { names: body.drive === '' ? ['daten'] : body.path === '' ? ['musik'] : [] } : answers[path];
        const refused = typeof a === 'string';
        return new Response(JSON.stringify(refused ? { error: { code: a, message: 'x', recovery: 'x', correlation_id: 'c' } } : (a ?? {})), { status: refused ? 409 : 200 });
      }
      if (path.endsWith('/operation')) return new Response(JSON.stringify({ operation: { name: 'x', done: true, step: 4, steps: 4, result } }));
      if (path.endsWith('/registries')) return new Response(JSON.stringify({ registries: [{ id: 'c'.repeat(32), registry: 'ghcr.io', user: 'jemand' }] }));
      return new Response(JSON.stringify({ schema_version: 1, control: true, deploy: true, create: true, registries: true, place: 'daten', limits: { log_mb: 5, min_free_gb: 2 }, engines: [{ engine: 'podman', usable: true, rows, more: false }] }));
    }),
  );
  return sent;
}

const plan = { plan: { id: planID, registry: 'docker.io', image: 'docker.io/library/nginx:latest', arch: 'arm64', digest: 'sha256:' + 'd'.repeat(64) } };
const op = { code: 'accepted', operation: '0123456789abcdef' };

async function toSetup(): Promise<void> {
  await fireEvent.click(await screen.findByTestId('apps-add'));
  await fireEvent.click(screen.getByTestId('apps-pick-own'));
  await fireEvent.input(screen.getByTestId('own-image'), { target: { value: 'nginx' } });
  expect((screen.getByTestId('own-name') as HTMLInputElement).value).toBe('nginx');
  await fireEvent.click(screen.getByTestId('own-next'));
}

test('an own container: chosen, set up, checked and only then created', async () => {
  const sent = server([], { '/api/v1/apps/own/plan': plan, '/api/v1/apps/own/create': op });
  render(PluginContainers, { plugin, pollMs: 1 });
  await toSetup();
  await fireEvent.click(screen.getByTestId('own-var-add'));
  await fireEvent.input(screen.getByTestId('own-var-name'), { target: { value: 'TOKEN' } });
  await fireEvent.input(screen.getByTestId('own-var-value'), { target: { value: 'geheim' } });
  await fireEvent.click(screen.getByTestId('own-next'));
  await fireEvent.click(screen.getByTestId('own-folder-existing'));
  await fireEvent.input(screen.getByTestId('own-folder-inside'), { target: { value: '/musik' } });
  // The drive itself cannot be given.
  await fireEvent.click(await screen.findByText('daten'));
  expect((screen.getByTestId('own-next') as HTMLButtonElement).disabled).toBe(true);
  await fireEvent.click(await screen.findByText('musik'));
  await vi.waitFor(() => expect(screen.getByTestId('own-pick-path').textContent?.trim()).toBe('musik'));
  expect(sent.every((s) => s.url.endsWith('/own/folders'))).toBe(true);
  await fireEvent.click(screen.getByTestId('own-next'));

  const review = (await screen.findByTestId('own-review')).textContent;
  for (const part of ['daten/musik', 'nur lesen', 'TOKEN', 'library/nginx:latest', 'arm64']) expect(review).toContain(part);
  expect(review).not.toContain('geheim');
  const planned = sent.find((s) => s.url.endsWith('/own/plan'))!.body;
  expect(planned).toEqual({
    image: 'nginx', name: 'nginx', place: 'daten', ports: [{ host: 8080, inside: 80, proto: 'tcp' }],
    folders: [{ inside: '/musik', drive: 'daten', path: 'musik', write: false }],
    env: [{ name: 'TOKEN', value: 'geheim' }], args: [], memory_mb: 256, boot: true, log_mb: 0, min_free_gb: 0,
  });
  expect(sent.some((s) => s.url.endsWith('/own/create'))).toBe(false);
  await fireEvent.click(screen.getByTestId('own-create'));
  await vi.waitFor(() => expect(sent.at(-1)).toEqual({ url: '/api/v1/apps/own/create', body: { plan: planID } }));
});

test('a container that ends at once says what is often missing', async () => {
  server([], { '/api/v1/apps/own/plan': plan, '/api/v1/apps/own/create': op }, 'app_setup_failed');
  render(PluginContainers, { plugin, pollMs: 1 });
  await toSetup();
  await fireEvent.click(screen.getByTestId('own-next'));
  await fireEvent.click(screen.getByTestId('own-next'));
  await fireEvent.click(await screen.findByTestId('own-create'));
  expect((await screen.findByRole('alert')).textContent).toContain('gleich wieder beendet');
});

test('a refusal of the registry stays in the wizard', async () => {
  server([], { '/api/v1/apps/own/plan': 'image_not_found' });
  render(PluginContainers, { plugin, pollMs: 1 });
  await toSetup();
  await fireEvent.click(screen.getByTestId('own-next'));
  await fireEvent.click(screen.getByTestId('own-next'));
  expect((await screen.findByRole('alert')).textContent).toContain('oder es ist privat');
  expect(screen.queryByTestId('own-review')).toBeNull();
});

test('an own container is marked, and a search without a newer version is no error', async () => {
  const sent = server([{ id, name: 'oarfish-own-web', own: 'web', image: 'docker.io/library/nginx:latest', state: 'running', port: 8090 }], { '/api/v1/plugins/containers': op }, 'already_in_state');
  render(PluginContainers, { plugin, pollMs: 1 });
  expect(await screen.findByText('Nicht geprüft')).toBeTruthy();
  expect(screen.getByText('web')).toBeTruthy();
  await fireEvent.click(screen.getByTestId('apps-update'));
  await fireEvent.click(screen.getByTestId('apps-update-confirm'));
  expect(await screen.findByText('web: Es gibt keine neuere Version.')).toBeTruthy();
  expect(sent[0]!.body).toEqual({ id: 'containers', engine: 'podman', step: 'update', container: id });
  expect(screen.queryByRole('alert')).toBeNull();
});

test('signs in at a registry and forgets the token of a refused sign-in on closing', async () => {
  const sent = server([], { '/api/v1/apps/registries': 'image_login_failed' });
  render(PluginContainers, { plugin });
  await fireEvent.click(await screen.findByTestId('apps-settings'));
  expect(await screen.findByText('ghcr.io')).toBeTruthy();
  await fireEvent.click(screen.getByTestId('reg-add'));
  await fireEvent.input(screen.getByLabelText('Benutzer'), { target: { value: 'jemand' } });
  await fireEvent.input(screen.getByLabelText('Zugangstoken'), { target: { value: 'geheim' } });
  await fireEvent.click(screen.getByTestId('reg-save'));
  expect((await screen.findByRole('alert')).textContent).toContain('nicht angenommen');
  expect(sent[0]!.body).toEqual({ registry: 'docker.io', user: 'jemand', token: 'geheim' });
  await fireEvent.click(screen.getByText('Abbrechen'));
  await fireEvent.click(screen.getByTestId('reg-add'));
  expect((screen.getByLabelText('Zugangstoken') as HTMLInputElement).value).toBe('');
});

test('the rules of the fields', () => {
  expect(suggestName('ghcr.io/someone/My_App:2')).toBe('my-app');
  for (const bad of ['data', '/', '/proc/x', '/a/../b', '/var/run']) expect(insideValid(bad), bad).toBe(false);
  expect(insideValid('/var/lib/app')).toBe(true);
  expect(portsValid([{ host: 8484, inside: 80, proto: 'tcp' }])).toBe(false);
  expect(portsValid([{ host: 5353, inside: 53, proto: 'tcp' }, { host: 5353, inside: 53, proto: 'udp' }])).toBe(true);
  expect(foldersValid([{ inside: '/a', existing: true, drive: 'daten', path: '', write: false }])).toBe(false);
});
