import { createRawSnippet } from 'svelte';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { adoptAdmin } from '../../../lib/adminState.svelte';
import AppPlace from './AppPlace.svelte';
import { unreadableMounts } from '../../../lib/driveFaults';
import { fetchOverview } from '../../../lib/drives';
import AddApp from './AddApp.svelte';
import PluginContainers from './PluginContainers.svelte';
import { forgetPlugins, type PluginEntry } from '../../../lib/plugins.svelte';

// The administration mode is open: its own dialog has its own tests.
vi.mock('../../../lib/admin.svelte', () => ({ withAdmin: (run: () => Promise<unknown>) => run() }));

vi.mock('../../../lib/drives', { spy: true });
vi.mock('../../../lib/driveFaults', { spy: true });

// The mode is open: the password field has its own tests.
beforeEach(() => adoptAdmin({ open: true, remaining_seconds: 900 }));

afterEach(() => {
  cleanup();
  forgetPlugins();
  adoptAdmin(null);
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

test('adds an app and follows it to its end', async () => {
  adoptAdmin({ open: true, remaining_seconds: 900 });
  const sent: unknown[] = [];
  const engines = [{ engine: 'podman', usable: true, rows: [] as unknown[], more: false }];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        sent.push(JSON.parse(String(init.body)));
        return new Response(JSON.stringify({ schema_version: 1, code: 'accepted', operation: '0123456789abcdef' }));
      }
      if (String(url).includes('/operation?')) {
        engines[0].rows = [{ id, name: 'oarfish-excalidraw', image: 'img', state: 'running', template: 'excalidraw', port: 8080 }];
        return new Response(JSON.stringify({ operation: { name: 'containers.deploy', done: true, step: 3, steps: 3, result: 'success' } }));
      }
      return new Response(JSON.stringify({ schema_version: 1, engines, control: true, deploy: true, place: '' }));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry, pollMs: 1 });
  await fireEvent.click(await screen.findByTestId('apps-add'));
  // Choose, set up, review: nothing is sent before the last button.
  await fireEvent.input(screen.getByTestId('apps-search'), { target: { value: 'excali' } });
  expect(screen.queryByTestId('apps-pick-adguard')).toBeNull();
  await fireEvent.click(screen.getByTestId('apps-pick-excalidraw'));
  expect(screen.getByTestId('apps-about').textContent).toContain('Excalidraw');
  await fireEvent.input(screen.getByTestId('apps-port'), { target: { value: '9000' } });
  expect((screen.getByTestId('apps-next') as HTMLButtonElement).disabled).toBe(true);
  await fireEvent.input(screen.getByTestId('apps-port'), { target: { value: '8080' } });
  await fireEvent.click(screen.getByTestId('apps-next'));
  const review = screen.getByTestId('apps-review').textContent;
  expect(screen.getByTestId('apps-where').textContent).toContain('Speichert nichts');
  for (const part of [':8080/', 'excalidraw/excalidraw', 'Docker Hub (docker.io)', '128 MiB']) expect(review).toContain(part);
  // The mode is open: no hint that it is needed.
  expect(screen.queryByTestId('admin-field')).toBeNull();
  expect(sent).toEqual([]);
  await fireEvent.click(screen.getByTestId('apps-add-confirm'));
  expect((await screen.findByTestId('apps-open')).getAttribute('href')).toContain(':8080/');
  expect(sent).toEqual([{ id: 'containers', engine: 'podman', step: 'deploy', template: 'excalidraw', port: 8080 }]);
  expect(screen.getByTestId('apps-remove')).toBeTruthy();
  // Uptime Kuma is still to add.
  expect(screen.getByTestId('apps-add')).toBeTruthy();
});

test('asks for user name and password of the first account and says what is missing', async () => {
  answer({ schema_version: 1, engines: [{ engine: 'podman', usable: true, rows: [], more: false }], control: true, deploy: true, place: '' });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('apps-add'));
  await fireEvent.click(screen.getByTestId('apps-pick-paperless-ngx'));
  await fireEvent.click(screen.getByTestId('apps-next'));
  expect(screen.queryByTestId('apps-review')).toBeNull();
  expect(screen.getByText(/Geben Sie einen Benutzernamen/)).toBeTruthy();
  expect(screen.getByText(/Geben Sie ein Passwort/)).toBeTruthy();
  await fireEvent.input(screen.getByLabelText('Benutzername'), { target: { value: 'me' } });
  await fireEvent.input(screen.getByLabelText('Passwort'), { target: { value: 'a-long-password' } });
  await fireEvent.click(screen.getByTestId('apps-next'));
  expect(screen.getByTestId('apps-user').textContent).toContain('me');
});

test('asks for LibreChat user, email and password and sends them at the end', async () => {
  const onadd = vi.fn();
  render(AddApp, { id: 'librechat', choices: ['librechat'], port: 8080, place: '', busy: false, address: (p: number) => `http://x:${p}/`, onadd, onclose: () => {} });
  await fireEvent.click(screen.getByTestId('apps-pick-librechat'));
  await fireEvent.click(screen.getByTestId('apps-next'));
  expect(screen.queryByTestId('apps-review')).toBeNull();
  expect(screen.getByText(/Geben Sie einen Benutzernamen/)).toBeTruthy();
  expect(screen.getByText(/Geben Sie eine E-Mail-Adresse/)).toBeTruthy();
  expect(screen.getByText(/Geben Sie ein Passwort/)).toBeTruthy();
  expect(onadd).not.toHaveBeenCalled();
  await fireEvent.input(screen.getByLabelText('Benutzername'), { target: { value: 'me' } });
  await fireEvent.input(screen.getByLabelText('E-Mail'), { target: { value: 'me@example.org' } });
  await fireEvent.input(screen.getByLabelText('Passwort'), { target: { value: 'a-long-password' } });
  await fireEvent.click(screen.getByTestId('apps-next'));
  const review = screen.getByTestId('apps-review').textContent;
  expect(review).toContain('me');
  expect(review).toContain('me@example.org');
  expect(review).not.toContain('a-long-password');
  expect(onadd).not.toHaveBeenCalled();
  await fireEvent.click(screen.getByTestId('apps-add-confirm'));
  await vi.waitFor(() => expect(onadd).toHaveBeenCalledWith('librechat', 8080, { user: 'me', email: 'me@example.org', password: 'a-long-password' }));
});

test('offers no new app while the permission is missing', async () => {
  answer({ schema_version: 1, engines: [{ engine: 'podman', usable: true, rows: [], more: false }], control: true, deploy: false });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  expect(await screen.findByRole('link')).toBeTruthy();
  expect(screen.queryByTestId('apps-add')).toBeNull();
});

test('asks for the place of app data before the first app', async () => {
  const sent: unknown[] = [];
  let place: string | null = null;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        sent.push(JSON.parse(String(init.body)));
        place = '';
        return new Response(JSON.stringify({ schema_version: 1 }));
      }
      if (String(url).includes('/storage')) return new Response(JSON.stringify({ reason: 'broker_unavailable', storage: null, operation: '' }));
      return new Response(JSON.stringify({ schema_version: 1, engines: [{ engine: 'podman', usable: true, rows: [], more: false }], control: true, deploy: true, place }));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('apps-add'));
  expect(await screen.findByTestId('apps-place-none')).toBeTruthy();
  await fireEvent.click(screen.getByTestId('apps-place-save'));
  // The choice is kept, and the wizard for the app opens.
  expect(await screen.findByTestId('apps-pick-navidrome')).toBeTruthy();
  expect(sent).toEqual([{ id: 'containers', engine: 'podman', step: 'place', place: '' }]);
});

test('says why the list could not be loaded, and takes it away when it loads', async () => {
  answer({ error: { code: 'plugin_inactive' } }, 409);
  const { rerender } = render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry, generation: 0 });
  expect((await screen.findByRole('alert')).textContent).toContain('nicht aktiv');
  answer({ schema_version: 1, engines: [], control: true });
  await rerender({ plugin: { id: 'containers' } as PluginEntry, generation: 1 });
  await new Promise((r) => setTimeout(r, 20));
  expect(screen.queryByRole('alert')).toBeNull();
});

test('names the code of an error it has no sentence for', async () => {
  answer({ error: { code: 'contribution_unknown' } }, 404);
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  expect((await screen.findByRole('alert')).textContent).toContain('(contribution_unknown)');
});

test('the details of an app say where its data is and where it came from', async () => {
  const list = { schema_version: 1, control: true, deploy: true, place: '', engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'syncthing', image: 'docker.io/syncthing/syncthing@sha256:' + 'c'.repeat(64), state: 'running', template: 'syncthing', port: 8081 }], more: false }] };
  const sizes = { schema_version: 1, sizes: [{ id, app_kib: 2048, data_kib: 1024, folder: '/mnt/daten/oarfish-apps/syncthing', image_kib: 5120, version: '2.0.12' }] };
  vi.stubGlobal('fetch', vi.fn(async (u: string) => new Response(JSON.stringify(String(u).includes('view=sizes') ? sizes : list))));
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('apps-details'));
  await vi.waitFor(() => expect(screen.getByTestId('apps-folder').textContent).toContain('/mnt/daten/oarfish-apps/syncthing'));
  const text = screen.getByTestId('apps-details-containers-dialog').textContent ?? '';
  expect(text).toContain('syncthing/syncthing');
  expect(text).toContain('Docker Hub');
  expect(text).toContain('1,0 MiB');
  expect(text).toContain('5,0 MiB');
  expect(text).toContain('2.0.12');
});

test('the details of Safebucket name the limit of large uploads in Safari', async () => {
  const list = { schema_version: 1, control: true, deploy: true, place: '', engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'safebucket', image: 'ghcr.io/safebucket/safebucket@sha256:' + 'c'.repeat(64), state: 'running', template: 'safebucket', port: 8080 }], more: false }] };
  vi.stubGlobal('fetch', vi.fn(async (u: string) => new Response(JSON.stringify(String(u).includes('view=sizes') ? { schema_version: 1, sizes: [] } : list))));
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('apps-details'));
  expect(screen.getByTestId('apps-safebucket-large').textContent).toContain('64 MiB');
});

test('checks for a newer app list on the settings tab', async () => {
  const posts: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push(String(url));
        return new Response(JSON.stringify({ error: { code: 'app_list_missing' } }), { status: 502 });
      }
      return new Response(JSON.stringify({ schema_version: 1, engines: [{ engine: 'podman', usable: true, rows: [], more: false }], control: true, deploy: true, place: '' }));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('apps-settings'));
  await fireEvent.click(await screen.findByTestId('apps-check'));
  await vi.waitFor(() => expect(screen.getByText('Die App-Liste konnte nicht geladen werden.')).toBeTruthy());
  expect(posts).toEqual(['/api/v1/apps/check']);
});

test('says nothing when the daily check nobody asked for is refused', async () => {
  const posts: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push(String(url));
        return new Response(JSON.stringify({ error: { code: 'app_list_signature' } }), { status: 502 });
      }
      return new Response(JSON.stringify({ schema_version: 1, engines: [{ engine: 'podman', usable: true, rows: [], more: false }], control: true, deploy: true, place: '', list_check_due: true }));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('apps-settings'));
  await vi.waitFor(() => expect(posts).toEqual(['/api/v1/apps/check']));
  await vi.waitFor(() => expect((screen.getByTestId('apps-check') as HTMLButtonElement).disabled).toBe(false));
  expect(screen.queryByText(/App-Liste im Internet/)).toBeNull();
  // Asked for by a person, the reason is said.
  await fireEvent.click(screen.getByTestId('apps-check'));
  expect(await screen.findByText(/App-Liste im Internet/)).toBeTruthy();
});

test('updates an app after a confirmation', async () => {
  const sent: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        sent.push(JSON.parse(String(init.body)));
        return new Response(JSON.stringify({ schema_version: 1, code: 'accepted', operation: 'f'.repeat(16) }));
      }
      return new Response(JSON.stringify({ schema_version: 1, control: true, deploy: true, place: '', engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'oarfish-excalidraw', image: 'x', state: 'running', template: 'excalidraw', port: 8080, update: true }], more: false }] }));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry, pollMs: 100000 });
  await fireEvent.click(await screen.findByTestId('apps-update'));
  expect(sent).toEqual([]);
  await fireEvent.click(screen.getByTestId('apps-update-confirm'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'containers', engine: 'podman', step: 'update', container: id }]));
});

test('goes back to the previous version or deletes it after a confirmation', async () => {
  const sent: unknown[] = [];
  const list = { schema_version: 1, control: true, deploy: true, place: '', engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'oarfish-excalidraw', image: 'x', state: 'running', template: 'excalidraw', port: 8080, previous: true }], more: false }] };
  const sizes = { schema_version: 1, sizes: [{ id, app_kib: 2048, previous_kib: 3072 }] };
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        sent.push(JSON.parse(String(init.body)));
        return new Response(JSON.stringify({ error: { code: 'busy' } }), { status: 409 });
      }
      return new Response(JSON.stringify(String(url).includes('view=sizes') ? sizes : list));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  for (const [button, step, text] of [
    ['apps-forget', 'update_forget', '3,0 MiB'],
    ['apps-back', 'update_back', 'gehen verloren'],
  ] as const) {
    sent.length = 0;
    await fireEvent.click(await screen.findByTestId('apps-details'));
    await vi.waitFor(() => expect(screen.getByTestId('apps-details-containers-dialog').textContent).toContain('bis zu 3,0 MiB'));
    await fireEvent.click(screen.getByTestId(button));
    expect(screen.getByTestId('apps-previous-containers-dialog').textContent).toContain(text);
    expect(sent).toEqual([]);
    await fireEvent.click(screen.getByTestId('apps-previous-confirm'));
    await vi.waitFor(() => expect(sent).toEqual([{ id: 'containers', engine: 'podman', step, container: id }]));
    await vi.waitFor(() => expect(screen.queryByTestId('apps-previous-containers-dialog')).toBeNull());
  }
});

test('shows the cards at once, and the last list while it reads again', async () => {
  let deliver: (r: Response) => void = () => {};
  vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>((r) => (deliver = r))));
  const settings = createRawSnippet(() => ({ render: () => '<p>Podman ist installiert.</p>' }));
  const first = render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry, settings });
  expect(screen.getByText('Apps werden gelesen …')).toBeTruthy();
  expect(screen.getByText('Podman ist installiert.').closest('[hidden]')).not.toBeNull();
  const image = 'docker.io/excalidraw/excalidraw@sha256:' + 'c'.repeat(64);
  const body = JSON.stringify({ schema_version: 1, control: true, deploy: true, place: '', engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'oarfish-excalidraw', image, state: 'running', template: 'excalidraw', port: 8080 }], more: false }] });
  deliver(new Response(body));
  expect(await screen.findByText('Excalidraw')).toBeTruthy();
  expect(document.body.textContent).not.toContain('sha256');
  first.unmount();
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry, settings });
  expect(screen.getByText('Excalidraw')).toBeTruthy();
  expect(screen.queryByText('Apps werden gelesen …')).toBeNull();
});

test('shows a work that failed while the page was away, until it is closed', async () => {
  localStorage.clear();
  const work = { operation: '0123456789abcdef', step: 'deploy', app: 'safebucket', result: 'app_folder_unusable' };
  const body = { schema_version: 1, engines: [{ engine: 'podman', usable: true, rows: [], more: false }], control: true, deploy: true, place: 'daten', work };
  answer(body);
  const first = render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  const shown = await screen.findByTestId('apps-failure');
  expect(shown.textContent).toContain('Safebucket wurde nicht hinzugefügt.');
  expect(shown.textContent).toContain('Der Speicherort ist nicht nutzbar.');
  expect(shown.querySelector('a')!.getAttribute('href')).toBe('#/storage');
  first.unmount();
  answer(body);
  const second = render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('apps-failure-close'));
  expect(screen.queryByTestId('apps-failure')).toBeNull();
  second.unmount();
  answer(body);
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await screen.findByText('Noch keine Apps.');
  expect(screen.queryByTestId('apps-failure')).toBeNull();
});

test('an image that needs a sign-in leads to the sign-ins', async () => {
  localStorage.clear();
  const work = { operation: '1123456789abcdef', step: 'deploy', app: 'safebucket', result: 'image_rate_limited' };
  answer({ schema_version: 1, engines: [{ engine: 'podman', usable: true, rows: [], more: false }], control: true, deploy: true, place: '', work });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  const shown = await screen.findByTestId('apps-failure');
  expect(shown.textContent).toContain('keine weiteren Downloads');
  await fireEvent.click(screen.getByTestId('apps-failure-signin'));
  expect(screen.getByTestId('apps-settings').getAttribute('aria-pressed')).toBe('true');
});

test('follows a work that runs when the page is opened', async () => {
  let done = false;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      if (String(url).includes('/operation?')) return new Response(JSON.stringify({ operation: { name: 'containers.deploy', done, step: 2, steps: 3, phase: 'downloading', result: done ? 'success' : undefined } }));
      const rows = done ? [{ id, name: 'oarfish-excalidraw', image: 'img', state: 'running', template: 'excalidraw', port: 8080 }] : [];
      return new Response(JSON.stringify({ schema_version: 1, engines: [{ engine: 'podman', usable: true, rows, more: false }], control: true, deploy: true, place: '', ...(done ? {} : { work: { operation: 'fedcba9876543210', step: 'deploy', app: 'excalidraw' } }) }));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry, pollMs: 1 });
  expect((await screen.findByTestId('apps-progress')).textContent).toBeTruthy();
  expect(screen.queryByText('Noch keine Apps.')).toBeNull();
  done = true;
  expect(await screen.findByText('Excalidraw')).toBeTruthy();
});

test('marks an app that was tested on this hardware', async () => {
  const row = (c: string, template: string, current: boolean) => ({ id: c.repeat(64), name: 'oarfish-' + template, image: 'img', state: 'running', template, port: 8080, current });
  answer({
    schema_version: 1,
    engines: [{ engine: 'podman', usable: true, rows: [row('a', 'excalidraw', true), row('b', 'adguard', false), row('c', 'navidrome', true)], more: false }],
    control: true,
    deploy: true,
    place: '',
    verified: { hardware: 'Raspberry Pi Zero 2 W', system: 'Raspberry Pi OS 13', apps: { excalidraw: '2026-12-26', adguard: '2026-12-26' } },
  });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await screen.findByText('Navidrome');
  // The list stays free of the mark; the details of an app carry it.
  for (const r of screen.getAllByTestId('cnt-row')) expect(r.textContent).not.toContain('Verified');
  // Not for another version than the tested one, and not without a mark.
  for (const [i, marked] of [true, false, false].entries()) {
    await fireEvent.click(screen.getAllByTestId('apps-details')[i]!);
    const said = (await screen.findByTestId('apps-tested')).textContent;
    expect(said?.includes('Verified')).toBe(marked);
    expect(said?.includes('Raspberry Pi Zero 2 W')).toBe(marked);
    await fireEvent.click(screen.getByTestId('apps-details-close'));
  }
});

test('a step waits for the list that is being read', async () => {
  adoptAdmin({ open: true, remaining_seconds: 900 });
  const list = { schema_version: 1, engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'web', image: 'nginx', state: 'running' }], more: false }], control: true };
  answer(list);
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry }).unmount();
  await new Promise((r) => setTimeout(r, 20));
  const order: string[] = [];
  let release = (): void => {};
  const gate = new Promise<void>((r) => (release = r));
  vi.stubGlobal(
    'fetch',
    vi.fn(async (_: string, init?: RequestInit) => {
      if (init?.method !== 'POST') await gate;
      order.push(init?.method ?? 'GET');
      return new Response(JSON.stringify(init?.method === 'POST' ? { schema_version: 1 } : list));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('cnt-stop'));
  await fireEvent.click(screen.getByTestId('cnt-confirm'));
  await new Promise((r) => setTimeout(r, 20));
  expect(order).toEqual([]);
  release();
  await vi.waitFor(() => expect(order.slice(0, 2)).toEqual(['GET', 'POST']));
});

test('names a drive that cannot be read and does not offer it', async () => {
  const volume = { id: 'v', mount: '/mnt/daten', fs: 'ext4', size: 1e11, read_only: false };
  vi.mocked(fetchOverview).mockResolvedValueOnce({ ok: true, value: { reason: '', operation: '', list: { drives: [], arrays: [{ name: 'md127', active: false, members: ['nvme0n1'], volume }] } } } as never);
  vi.mocked(unreadableMounts).mockReturnValueOnce(new Set(['/mnt/daten']));
  answer({});
  const chosen = vi.fn();
  render(AppPlace, { id: 'place', place: 'daten', onchoose: chosen, onclose: () => {} });
  const drive = (await screen.findByTestId('apps-place-daten')) as HTMLInputElement;
  expect(drive.disabled).toBe(true);
  expect(drive.closest('label')!.textContent).toContain('nicht lesbar');
  await fireEvent.click(screen.getByTestId('apps-place-save'));
  expect(chosen).toHaveBeenCalledWith('');
});

test('the wizard says where the data of an app goes', async () => {
  for (const [place, name, folder] of [['', 'Systemlaufwerk', '/srv/oarfish-apps/navidrome'], ['daten', 'Laufwerk daten', '/mnt/daten/oarfish-apps/navidrome']]) {
    const { unmount } = render(AddApp, { id: 'a', choices: ['navidrome'], port: 8080, place, busy: false, address: (p: number) => `http://x:${p}/`, onadd: () => {}, onclose: () => {} });
    await fireEvent.click(screen.getByTestId('apps-pick-navidrome'));
    expect(screen.getByTestId('apps-where').textContent).toContain(name);
    expect(screen.getByText(folder!)).toBeTruthy();
    await fireEvent.click(screen.getByTestId('apps-next'));
    expect(screen.getByTestId('apps-review').textContent).toContain(name);
    unmount();
  }
});

test('removes an app and keeps its data unless the box is ticked', async () => {
  const sent: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        sent.push(JSON.parse(String(init.body)));
        return new Response(JSON.stringify({ schema_version: 1, code: 'accepted', operation: 'f'.repeat(16) }));
      }
      return new Response(JSON.stringify({ schema_version: 1, control: true, deploy: true, place: '', engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'oarfish-jellyfin', image: 'x', state: 'running', template: 'jellyfin', port: 8080 }], more: false }] }));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry, pollMs: 100000 });
  await fireEvent.click(await screen.findByTestId('apps-remove'));
  expect((screen.getByTestId('apps-remove-data') as HTMLInputElement).checked).toBe(false);
  await fireEvent.click(screen.getByTestId('apps-remove-confirm'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'containers', engine: 'podman', step: 'remove', container: id }]));
  sent.length = 0;
  await vi.waitFor(() => expect((screen.getByTestId('apps-remove') as HTMLButtonElement).disabled).toBe(false));
  await fireEvent.click(screen.getByTestId('apps-remove'));
  await fireEvent.click(screen.getByTestId('apps-remove-data'));
  await fireEvent.click(screen.getByTestId('apps-remove-confirm'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'containers', engine: 'podman', step: 'remove_data', container: id }]));
});

test('Home Assistant takes a radio stick only when one is picked', async () => {
  const onadd = vi.fn();
  const findSticks = vi.fn(async () => ({ ok: true as const, value: [{ id: '10c4:ea60:ab12:00', name: 'Zigbee Stick' }] }));
  render(AddApp, { id: 'add', choices: ['home-assistant'], port: 8090, place: '', busy: false, address: () => 'http://example:8090', findSticks, onadd, onclose: () => {} });
  await fireEvent.click(screen.getByTestId('apps-pick-home-assistant'));
  const select = (await screen.findByTestId('apps-stick')) as HTMLSelectElement;
  await vi.waitFor(() => expect(select.options.length).toBe(2));
  expect(select.value).toBe('');
  await fireEvent.change(select, { target: { value: '10c4:ea60:ab12:00' } });
  await fireEvent.click(screen.getByTestId('apps-next'));
  expect((await screen.findByTestId('apps-stick-chosen')).textContent).toContain('Zigbee Stick');
  await fireEvent.click(screen.getByTestId('apps-add-confirm'));
  await vi.waitFor(() => expect(onadd).toHaveBeenCalledWith('home-assistant', 8090, { stick: '10c4:ea60:ab12:00' }));
});

test('the details allow automatic updates after a confirmation that says what the way back covers', async () => {
  const row = { id, name: 'oarfish-uptime-kuma', image: 'img', state: 'running', template: 'uptime-kuma', port: 8081, update: true };
  const sent: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        sent.push(JSON.parse(String(init.body)));
        return new Response(JSON.stringify({ schema_version: 1 }));
      }
      return new Response(JSON.stringify({ schema_version: 1, control: true, deploy: true, auto: true, place: '', engines: [{ engine: 'podman', usable: true, rows: [row], more: false }] }));
    }),
  );
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('apps-details'));
  expect(screen.getByTestId('apps-update-state').textContent).toContain('Eine neue Version');
  expect(screen.getByTestId('apps-details-update')).toBeTruthy();
  await fireEvent.click(screen.getByTestId('apps-auto'));
  expect(sent).toEqual([]);
  expect(screen.getByTestId('apps-auto-containers-dialog').textContent).toContain('nicht Fotos, Musik');
  await fireEvent.click(screen.getByTestId('apps-auto-confirm'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'containers', engine: 'podman', step: 'auto_on', container: id }]));
});

test('the details never say current without a check of the list', async () => {
  answer({ schema_version: 1, control: true, deploy: true, place: '', engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'oarfish-uptime-kuma', image: 'img', state: 'running', template: 'uptime-kuma', current: true }], more: false }] });
  render(PluginContainers, { plugin: { id: 'containers' } as PluginEntry });
  await fireEvent.click(await screen.findByTestId('apps-details'));
  expect(screen.getByTestId('apps-update-state').textContent).toBe('Noch nicht geprüft.');
  // Without the plugin Überwachung there is no switch.
  expect(screen.queryByTestId('apps-auto')).toBeNull();
});
