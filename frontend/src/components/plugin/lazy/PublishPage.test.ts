import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { adoptAdmin } from '../../../lib/adminState.svelte';
import { publishContainers, publishEntry, publishScenarios, setupAnswer, notSetupAnswer } from '../../../lib/publish.fixtures';
import type { PublishAnswer } from '../../../lib/publish';
import PublishPage from './PublishPage.svelte';

// The page "Veröffentlichen" (PUB2): every scenario of the scenario mode renders
// once, and the flows send what the service expects. The administration mode is
// open: its own dialog has its own tests.
vi.mock('../../../lib/admin.svelte', () => ({ withAdmin: (run: () => Promise<unknown>) => run() }));

beforeEach(() => adoptAdmin({ open: true, remaining_seconds: 900 }));

afterEach(() => {
  cleanup();
  adoptAdmin(null);
  vi.unstubAllGlobals();
});

/** Stubs fetch: the publish route answers `pub`, the containers route the fixture. */
function answer(pub: unknown, containers: unknown = publishContainers(), status = 200): void {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') return new Response(JSON.stringify({ schema_version: 1 }), { status: 200 });
        return new Response(JSON.stringify(pub), { status });
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(containers));
      return new Response('{}', { status: 404 });
    }),
  );
}

const plugin = publishEntry();

test('every scenario of the scenario mode renders its state', async () => {
  const scenarios = publishScenarios();
  const markers: Record<string, { testid: string; text?: string }> = {
    'publish-not-setup': { testid: 'pub-setup-submit' },
    'publish-setup': { testid: 'pub-row' },
    'publish-off': { testid: 'pub-off-note', text: 'abgeschaltet' },
    'publish-pending': { testid: 'pub-second-state', text: 'Noch nicht bestätigt' },
    'publish-provisioning': { testid: 'pub-provisioning', text: 'otpauth://' },
    'publish-update': { testid: 'pub-update-note' },
    'publish-lock': { testid: 'pub-error', text: 'fehlgeschlagen' },
    'publish-error': { testid: 'pub-load-error' },
    'publish-refusal': { testid: 'pub-row' },
    'publish-working': { testid: 'pub-progress' },
  };
  for (const [name, answer_] of Object.entries(scenarios)) {
    answer(answer_);
    const { unmount } = render(PublishPage, { plugin, pollMs: 100000 });
    const marker = markers[name]!;
    const el = await screen.findByTestId(marker.testid);
    if (marker.text) expect(el.textContent).toContain(marker.text);
    unmount();
    cleanup();
  }
});

test('the setup form sends base, user, password and the second factor', async () => {
  const sent: unknown[] = [];
  let phase: PublishAnswer = notSetupAnswer();
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') {
          sent.push(JSON.parse(String(init.body)));
          phase = { ...setupAnswer({ second: true }), work: { operation: '0123456789abcdef', action: 'setup', done: true, result: 'success' } };
          return new Response(JSON.stringify({ schema_version: 1, code: 'accepted', operation: '0123456789abcdef' }));
        }
        return new Response(JSON.stringify(phase));
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(publishContainers()));
      return new Response('{}', { status: 404 });
    }),
  );
  render(PublishPage, { plugin, pollMs: 1 });
  const submit = await screen.findByTestId('pub-setup-submit');
  expect((submit as HTMLButtonElement).disabled).toBe(true);
  await fireEvent.input(screen.getByTestId('pub-base'), { target: { value: 'home.example.org' } });
  await fireEvent.input(screen.getByTestId('pub-user'), { target: { value: 'lesia' } });
  await fireEvent.input(screen.getByTestId('pub-password'), { target: { value: 'a-long-password' } });
  await fireEvent.click(screen.getByTestId('pub-second'));
  expect((submit as HTMLButtonElement).disabled).toBe(false);
  await fireEvent.submit(screen.getByTestId('pub-setup-form'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'publish', action: 'setup', base: 'home.example.org', user: 'lesia', password: 'a-long-password', second: true }]));
  // The followed operation ends: the page shows the set-up state.
  expect(await screen.findByTestId('pub-add')).toBeTruthy();
});

test('the add dialog offers only running, unpublished apps not of class never', async () => {
  answer(setupAnswer());
  render(PublishPage, { plugin, pollMs: 100000 });
  // The button is enabled once the containers list has arrived.
  await vi.waitFor(() => expect((screen.getByTestId('pub-add') as HTMLButtonElement).disabled).toBe(false));
  await fireEvent.click(screen.getByTestId('pub-add'));
  const select = (await screen.findByTestId('pub-add-app')) as HTMLSelectElement;
  const values = Array.from(select.options).map((o) => o.value);
  // jellyfin is published, adguard is never, photoprism is stopped: none is offered.
  expect(values.sort()).toEqual(['excalidraw', 'navidrome', 'oarfish-own-web', 'vaultwarden']);
});

test('the class of the chosen app rules the dialog: own asks for the account, forced has no choice', async () => {
  const sent: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') {
          sent.push(JSON.parse(String(init.body)));
          return new Response(JSON.stringify({ schema_version: 1 }));
        }
        return new Response(JSON.stringify(setupAnswer()));
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(publishContainers()));
      return new Response('{}', { status: 404 });
    }),
  );
  render(PublishPage, { plugin, pollMs: 100000 });
  await vi.waitFor(() => expect((screen.getByTestId('pub-add') as HTMLButtonElement).disabled).toBe(false));
  await fireEvent.click(screen.getByTestId('pub-add'));
  // own: the extra login is preselected, the account is confirmed first.
  await fireEvent.change(screen.getByTestId('pub-add-app'), { target: { value: 'navidrome' } });
  expect(screen.getByTestId('pub-add-confirmed')).toBeTruthy();
  expect((screen.getByTestId('pub-add-login') as HTMLSelectElement).value).toBe('extra');
  await fireEvent.input(screen.getByTestId('pub-add-sub'), { target: { value: 'musik' } });
  expect((screen.getByTestId('pub-add-confirm') as HTMLButtonElement).disabled).toBe(true);
  await fireEvent.click(screen.getByTestId('pub-add-confirmed'));
  expect((screen.getByTestId('pub-add-confirm') as HTMLButtonElement).disabled).toBe(false);
  // The phone hint appears when the app login is chosen for class own.
  await fireEvent.change(screen.getByTestId('pub-add-login'), { target: { value: 'app' } });
  expect(screen.getByTestId('pub-phone-hint')).toBeTruthy();
  await fireEvent.change(screen.getByTestId('pub-add-login'), { target: { value: 'extra' } });
  await fireEvent.click(screen.getByTestId('pub-add-confirm'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'publish', action: 'add', app: 'navidrome', sub: 'musik', login: 'extra' }]));
  // forced: no login choice, the extra login is fixed.
  await vi.waitFor(() => expect((screen.getByTestId('pub-add') as HTMLButtonElement).disabled).toBe(false));
  await fireEvent.click(screen.getByTestId('pub-add'));
  await fireEvent.change(screen.getByTestId('pub-add-app'), { target: { value: 'excalidraw' } });
  expect(screen.queryByTestId('pub-add-login')).toBeNull();
  expect(screen.queryByTestId('pub-add-confirmed')).toBeNull();
});

test('a refused action shows the plain text and changes nothing', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') return new Response(JSON.stringify({ error: { code: 'publish_app_not_up', message: 'x', recovery: 'y' } }), { status: 409 });
        return new Response(JSON.stringify(setupAnswer()));
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(publishContainers()));
      return new Response('{}', { status: 404 });
    }),
  );
  render(PublishPage, { plugin, pollMs: 100000 });
  await vi.waitFor(() => expect((screen.getByTestId('pub-add') as HTMLButtonElement).disabled).toBe(false));
  await fireEvent.click(screen.getByTestId('pub-add'));
  await fireEvent.change(screen.getByTestId('pub-add-app'), { target: { value: 'excalidraw' } });
  await fireEvent.input(screen.getByTestId('pub-add-sub'), { target: { value: 'zeichen' } });
  await fireEvent.click(screen.getByTestId('pub-add-confirm'));
  const notice = await screen.findByTestId('pub-error');
  expect(notice.textContent).toContain('läuft gerade nicht');
  // The old state stays: the row is still there.
  expect(screen.getByTestId('pub-row')).toBeTruthy();
});

test('remove and off send only the members their action takes', async () => {
  const sent: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') {
          sent.push(JSON.parse(String(init.body)));
          return new Response(JSON.stringify({ schema_version: 1 }));
        }
        return new Response(JSON.stringify(setupAnswer()));
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(publishContainers()));
      return new Response('{}', { status: 404 });
    }),
  );
  render(PublishPage, { plugin, pollMs: 100000 });
  await fireEvent.click(await screen.findByTestId('pub-remove-fotos'));
  await fireEvent.click(await screen.findByTestId('pub-remove-confirm'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'publish', action: 'remove', app: 'jellyfin' }]));
  await fireEvent.click(await screen.findByTestId('pub-off'));
  await fireEvent.click(await screen.findByTestId('pub-off-confirm'));
  await vi.waitFor(() => expect(sent).toEqual([
    { id: 'publish', action: 'remove', app: 'jellyfin' },
    { id: 'publish', action: 'off' },
  ]));
});

test('the one-time URI opens the confirmation, and a wrong code keeps the form', async () => {
  const sent: unknown[] = [];
  let phase: PublishAnswer = setupAnswer({ second: true, pending: true });
  // The one-time URI is served with the first GET only, as the service does.
  let once: string | null = 'otpauth://totp/Publish:lesia@home.example.org?secret=JBSWY3DPEHPK3PXP&issuer=Example';
  let confirmResult = 'publish_code_invalid';
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') {
          sent.push(JSON.parse(String(init.body)));
          phase = { ...setupAnswer({ second: true, pending: true }), work: { operation: 'fedcba9876543210', action: 'secondconfirm', done: true, result: confirmResult } };
          return new Response(JSON.stringify({ schema_version: 1, code: 'accepted', operation: 'fedcba9876543210' }));
        }
        const out: PublishAnswer = { ...phase };
        if (once) {
          out.provisioning = once;
          once = null;
        }
        return new Response(JSON.stringify(out));
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(publishContainers()));
      return new Response('{}', { status: 404 });
    }),
  );
  render(PublishPage, { plugin, pollMs: 1 });
  // The URI is shown once, with the form beside it.
  expect((await screen.findByTestId('pub-provisioning')).textContent).toContain('otpauth://');
  await fireEvent.input(screen.getByTestId('pub-confirm-password'), { target: { value: 'a-long-password' } });
  await fireEvent.input(screen.getByTestId('pub-confirm-code'), { target: { value: '000000' } });
  await fireEvent.submit(screen.getByTestId('pub-confirm-form'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'publish', action: 'secondconfirm', password: 'a-long-password', code: '000000' }]));
  // The wrong code: the text shows in the dialog, the form stays.
  expect((await screen.findByTestId('pub-confirm-error')).textContent).toContain('Code stimmt nicht');
  expect(screen.getByTestId('pub-confirm-submit')).toBeTruthy();
  // A right code ends the confirmation and closes the dialog.
  confirmResult = 'success';
  await fireEvent.input(screen.getByTestId('pub-confirm-password'), { target: { value: 'a-long-password' } });
  await fireEvent.input(screen.getByTestId('pub-confirm-code'), { target: { value: '123456' } });
  await fireEvent.submit(screen.getByTestId('pub-confirm-form'));
  await vi.waitFor(() => expect(screen.queryByTestId('pub-provisioning')).toBeNull());
});

test('the update button shows while a component runs unpinned', async () => {
  const sent: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') {
          sent.push(JSON.parse(String(init.body)));
          return new Response(JSON.stringify({ schema_version: 1, code: 'accepted', operation: '0123456789abcdef' }));
        }
        return new Response(JSON.stringify(setupAnswer({ proxy: { running: true, pinned: false } })));
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(publishContainers()));
      return new Response('{}', { status: 404 });
    }),
  );
  render(PublishPage, { plugin, pollMs: 100000 });
  await fireEvent.click(await screen.findByTestId('pub-update'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'publish', action: 'update' }]));
});

test('when publishing is off, only the switch-on is offered', async () => {
  answer(publishScenarios()['publish-off']!);
  render(PublishPage, { plugin, pollMs: 100000 });
  expect(await screen.findByTestId('pub-on')).toBeTruthy();
  expect(screen.queryByTestId('pub-off')).toBeNull();
  expect(screen.queryByTestId('pub-add')).toBeNull();
  expect(screen.queryByTestId('pub-unlock')).toBeNull();
  // The record stays visible, without actions.
  expect(screen.getByTestId('pub-row')).toBeTruthy();
  expect(screen.queryByTestId('pub-remove-fotos')).toBeNull();
});
