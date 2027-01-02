// The window of an app (docs/UI.md, "Page Apps"): one for every container.
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { adoptAdmin } from '../../../lib/adminState.svelte';
import { forgetPlugins, type PluginEntry } from '../../../lib/plugins.svelte';
import PluginContainers from './PluginContainers.svelte';

let allowed = true;
vi.mock('../../../lib/admin.svelte', () => ({ withAdmin: (run: () => Promise<unknown>) => (allowed ? run() : Promise.resolve(null)) }));

beforeEach(() => {
  allowed = true;
  adoptAdmin({ open: true, remaining_seconds: 900 });
});
afterEach(() => {
  cleanup();
  forgetPlugins();
  vi.unstubAllGlobals();
});

const id = 'a'.repeat(64);
const planID = 'b'.repeat(64);
const settings = { port: 8081, memory: 1, memory_mb: 256, hardware_mb: 4096, log_mb: 5, env: [{ name: 'API_KEY', secret: true }], locked: ['DATABASE_URL'] };
const spec = { image: 'docker.io/library/nginx:latest', name: 'web', place: 'daten', memory_mb: 256, log_mb: 5, boot: true, ports: [{ host: 8090, inside: 80, proto: 'tcp' }], env: [{ name: 'TOKEN' }], folders: [{ inside: '/html', drive: 'daten', path: 'web', write: false }] };

interface Sent { url: string; body: Record<string, unknown> }
function server(row: Record<string, unknown>, answers: Record<string, unknown> = {}, engine = 'podman'): Sent[] {
  const sent: Sent[] = [];
  let open = 0;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (u: string, init?: RequestInit) => {
      const url = String(u);
      // The system answers one question about containers at a time.
      if (url.includes('/containers')) {
        expect(open, url).toBe(0);
        open++;
        await new Promise((r) => setTimeout(r, 2));
        open--;
      }
      if (init?.method !== 'POST') {
        if (url.includes('view=sizes')) return new Response(JSON.stringify({ schema_version: 1, sizes: [] }));
        if (url.includes('/operation')) return new Response(JSON.stringify({ operation: { name: 'x', done: false, step: 1, steps: 4 } }));
        return new Response(JSON.stringify({ schema_version: 1, control: true, deploy: true, create: true, place: 'daten', engines: [{ engine, usable: true, rows: [{ id, state: 'running', image: 'x', ...row }], more: false }] }));
      }
      const body = JSON.parse(String(init.body)) as Record<string, unknown>;
      sent.push({ url, body });
      const a = answers[String(body.step ?? url.split('/').pop())] ?? { code: 'accepted', operation: '0123456789abcdef' };
      return typeof a === 'string' ? new Response(JSON.stringify({ error: { code: a } }), { status: 409 }) : new Response(JSON.stringify(a));
    }),
  );
  return sent;
}
const plugin = { id: 'containers' } as PluginEntry;
const click = async (testid: string): Promise<void> => void (await fireEvent.click(await screen.findByTestId(testid)));
const type = async (testid: string, value: string): Promise<void> => void (await fireEvent.input(await screen.findByTestId(testid), { target: { value } }));

test('changes port and variables of an app of the list in one save', async () => {
  const sent = server({ name: 'oarfish-uptime-kuma', template: 'uptime-kuma', port: 8081, settable: true }, { settings: { settings } });
  render(PluginContainers, { plugin, pollMs: 100000 });
  await click('apps-row-settings');
  await type('apps-set-port', '9000');
  expect((screen.getByTestId('apps-set-save') as HTMLButtonElement).disabled).toBe(true);
  await type('apps-set-port', '8085');
  await click('apps-tab-variables');
  // The hidden value is not shown, and stays as it is.
  expect((screen.getByTestId('apps-var-value') as HTMLInputElement).value).toBe('');
  await click('apps-var-add');
  await fireEvent.input(screen.getAllByTestId('apps-var-name')[1]!, { target: { value: 'DATABASE_URL' } });
  expect((await screen.findByRole('alert')).textContent).toContain('setzt Oarfish selbst');
  await fireEvent.input(screen.getAllByTestId('apps-var-name')[1]!, { target: { value: 'TZ' } });
  await fireEvent.input(screen.getAllByTestId('apps-var-value')[1]!, { target: { value: 'UTC' } });
  await click('apps-set-save');
  await vi.waitFor(() => expect(sent.at(-1)!.body).toEqual({ id: 'containers', engine: 'podman', step: 'settings_set', container: id, port: 8085, memory: 1, log_mb: 5, env: [{ name: 'API_KEY', keep: true }, { name: 'TZ', value: 'UTC' }] }));
  await vi.waitFor(() => expect(screen.queryByTestId('apps-details-containers-dialog')).toBeNull());
  expect(sent.filter((s) => s.body.step === 'settings')).toHaveLength(1);
});

test('a refused change keeps the window and what was typed', async () => {
  server({ name: 'oarfish-uptime-kuma', template: 'uptime-kuma', port: 8081, settable: true }, { settings: { settings }, settings_set: 'host_port_in_use' });
  render(PluginContainers, { plugin });
  await click('apps-row-settings');
  await type('apps-set-port', '8085');
  await click('apps-set-save');
  expect((await screen.findByTestId('apps-details-error')).textContent).toContain('belegt');
  expect((screen.getByTestId('apps-set-port') as HTMLInputElement).value).toBe('8085');
  await click('apps-set-discard');
  expect((screen.getByTestId('apps-set-port') as HTMLInputElement).value).toBe('8081');
});

test('changes folders and ports of an own container through a plan', async () => {
  const sent = server({ name: 'oarfish-own-web', own: 'web', port: 8090 }, { settings: { spec }, plan: { plan: { id: planID, registry: 'docker.io', image: spec.image, arch: 'arm64' } }, folders: { names: [] } });
  render(PluginContainers, { plugin, pollMs: 100000 });
  await click('apps-row-own-settings');
  await type('apps-port-host', '8091');
  await click('apps-tab-folders');
  await fireEvent.change(await screen.findByTestId('apps-folder-access'), { target: { value: 'write' } });
  expect(screen.getByText(/alle Dateien in diesem Ordner/)).toBeTruthy();
  await click('apps-folder-new');
  await fireEvent.input(screen.getAllByTestId('apps-folder-inside')[1]!, { target: { value: '/cache' } });
  await click('apps-set-save');
  await vi.waitFor(() => expect(sent.at(-1)!.url).toContain('/own/create'));
  expect(sent.at(-1)!.body).toEqual({ plan: planID });
  const planned = sent.find((s) => s.url.endsWith('/own/plan'))!.body;
  expect(planned).toMatchObject({
    change: true, name: 'web', place: 'daten', log_mb: 5,
    ports: [{ host: 8091, inside: 80, proto: 'tcp' }],
    folders: [{ inside: '/html', drive: 'daten', path: 'web', write: true }, { inside: '/cache' }],
    env: [{ name: 'TOKEN', value: '', keep: true }],
  });
});

const jellyfin = { name: 'oarfish-jellyfin', template: 'jellyfin', port: 8081, settable: true };
const mounts = [{ kind: 'bind', path: '/config', source: '/mnt/daten/oarfish-apps/jellyfin/config', write: true }, { kind: 'bind', path: '/films', source: '/mnt/daten/Filme', write: false }];

test('gives an app of the list an existing folder beside its own', async () => {
  const sent = server(jellyfin, { settings: { settings: { ...settings, folders: [{ inside: '/films', drive: 'daten', path: 'Filme' }] } }, details: { details: { mounts } }, folders: { names: ['Musik'] } });
  render(PluginContainers, { plugin, pollMs: 100000 });
  await click('apps-row-settings');
  await type('apps-set-port', '8085');
  await click('apps-tab-folders');
  // The folder of the app stays; the one of the person can change or go.
  const rows = await screen.findAllByTestId('apps-table-row');
  expect(rows).toHaveLength(2);
  expect(rows[0]!.textContent).toContain('von der App vorgegeben');
  expect(screen.getAllByTestId('apps-table-remove')).toHaveLength(1);
  expect(screen.queryByTestId('apps-folder-new')).toBeNull();
  const save = screen.getByTestId('apps-set-save') as HTMLButtonElement;
  await type('apps-folder-inside', '/config');
  expect(screen.getByRole('alert').textContent).toContain('Daten der App');
  expect(save.disabled).toBe(true);
  await type('apps-folder-inside', '/movies');
  await click('apps-set-save');
  // What was typed in the other tab is still there.
  await vi.waitFor(() => expect(sent.at(-1)!.body).toMatchObject({ step: 'settings_set', port: 8085, folders: [{ inside: '/movies', drive: 'daten', path: 'Filme', write: false }] }));
  expect(sent.filter((s) => s.body.step === 'settings')).toHaveLength(1);
});

test('an older system shows the folders of an app without changing them', async () => {
  server(jellyfin, { settings: { settings }, details: { details: { mounts } } });
  render(PluginContainers, { plugin });
  await click('apps-row-settings');
  await click('apps-tab-folders');
  expect(await screen.findAllByTestId('apps-table-row')).toHaveLength(2);
  expect(screen.queryByTestId('apps-folder-existing')).toBeNull();
});

test('a container of Docker shows where its folders are and cannot be changed', async () => {
  const sent = server({ name: 'grafana' }, { details: { details: { restart: 'always', ports: [{ port: 3000, proto: 'tcp', host: 3000 }], mounts: [{ kind: 'bind', path: '/etc/grafana', source: '/srv/grafana', write: false }, { kind: 'volume', path: '/var/lib/grafana', write: true }] } } }, 'docker');
  render(PluginContainers, { plugin });
  await click('apps-details');
  expect(screen.queryByTestId('apps-tab-variables')).toBeNull();
  await click('apps-tab-folders');
  const rows = await screen.findAllByTestId('apps-table-row');
  for (const part of ['/srv/grafana', '/etc/grafana', 'Nur lesen']) expect(rows[0]!.textContent).toContain(part);
  expect(rows[1]!.textContent).toContain('Internes Volume');
  await click('apps-tab-settings');
  expect(screen.getByText(/Nicht über Oarfish eingerichtet/)).toBeTruthy();
  expect(sent).toHaveLength(1);
});

test('without the password a tab says so and asks again on a click', async () => {
  const sent = server({ name: 'grafana' }, { details: { details: {} }, logs: { log: { lines: ['started'] } } });
  allowed = false;
  render(PluginContainers, { plugin });
  await click('apps-details');
  await click('apps-tab-log');
  await screen.findByTestId('apps-tab-unlock');
  expect(sent).toEqual([]);
  allowed = true;
  await click('apps-tab-unlock');
  expect((await screen.findByTestId('apps-log')).textContent).toBe('started');
});
