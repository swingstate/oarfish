import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { adoptAdmin } from '../../../lib/adminState.svelte';
import { publishContainers, publishEntry, publishProvisioning, publishScenarios, setupAnswer, notSetupAnswer } from '../../../lib/publish.fixtures';
import type { PublishAnswer } from '../../../lib/publish';
import PublishPage from './PublishPage.svelte';

// The page "Veröffentlichen" (PUB2): every scenario of the scenario mode renders
// once, and the flows send what the service expects. The administration mode is
// open: its own dialog has its own tests. The one-time URI travels only on the
// explicit ask (provisioning=1), never with a plain read (Blocker 3).
vi.mock('../../../lib/admin.svelte', () => ({ withAdmin: (run: () => Promise<unknown>) => run() }));

beforeEach(() => adoptAdmin({ open: true, remaining_seconds: 900 }));

afterEach(() => {
  cleanup();
  adoptAdmin(null);
  vi.unstubAllGlobals();
});

/** Stubs fetch: the publish route answers `pub`, the containers route the fixture.
 *  `kept` is the one-time URI the explicit ask (provisioning=1) answers. */
function answer(pub: unknown, containers: unknown = publishContainers(), status = 200, kept: string | null = null): void {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') return new Response(JSON.stringify({ schema_version: 1 }), { status: 200 });
        const out = { ...(pub as PublishAnswer) };
        if (kept && u.includes('provisioning=1')) out.provisioning = kept;
        return new Response(JSON.stringify(out), { status });
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(containers));
      return new Response('{}', { status: 404 });
    }),
  );
}

const plugin = publishEntry();

test('every scenario of the scenario mode renders its state', async () => {
  const scenarios = publishScenarios();
  const markers: Record<string, { testid: string; text?: string; href?: string }> = {
    'publish-not-setup': { testid: 'pub-setup-submit' },
    'publish-setup': { testid: 'pub-row' },
    'publish-off': { testid: 'pub-off-note', text: 'abgeschaltet' },
    'publish-pending': { testid: 'pub-second-state', text: 'Noch nicht bestätigt' },
    'publish-provisioning': { testid: 'pub-provisioning', href: 'otpauth://' },
    'publish-update': { testid: 'pub-update-note' },
    'publish-lock': { testid: 'pub-error', text: 'fehlgeschlagen' },
    'publish-error': { testid: 'pub-load-error' },
    'publish-refusal': { testid: 'pub-row' },
    'publish-working': { testid: 'pub-progress' },
    'publish-halted': { testid: 'pub-halted', text: 'angehalten' },
  };
  for (const [name, answer_] of Object.entries(scenarios)) {
    // The provisioning scenario keeps its one-time URI for the explicit ask.
    answer(answer_, publishContainers(), 200, name === 'publish-provisioning' ? publishProvisioning : null);
    const { unmount } = render(PublishPage, { plugin, pollMs: 100000 });
    const marker = markers[name]!;
    const el = await screen.findByTestId(marker.testid);
    if (marker.text) expect(el.textContent).toContain(marker.text);
    if (marker.href) expect(el.getAttribute('href')).toContain(marker.href);
    unmount();
    cleanup();
  }
});

test('the setup form sends base, user, password and the second factor, and the URI follows on the explicit ask', async () => {
  const sent: unknown[] = [];
  const asked: string[] = [];
  let phase: PublishAnswer = notSetupAnswer();
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') {
          sent.push(JSON.parse(String(init.body)));
          phase = { ...setupAnswer({ second: true, pending: true }), work: { operation: '0123456789abcdef', action: 'setup', done: true, result: 'success' } };
          return new Response(JSON.stringify({ schema_version: 1, code: 'accepted', operation: '0123456789abcdef' }));
        }
        if (u.includes('provisioning=1')) {
          asked.push(u);
          return new Response(JSON.stringify({ ...phase, provisioning: publishProvisioning }));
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
  // The followed operation ends, the state waits for its code: the page asks
  // for the URI explicitly and opens the confirmation.
  expect(await screen.findByTestId('pub-add')).toBeTruthy();
  const link = await screen.findByTestId('pub-provisioning');
  expect(link.getAttribute('href')).toContain('otpauth://');
  expect(asked.length).toBeGreaterThan(0);
  expect(asked.every((u) => u.includes('provisioning=1'))).toBe(true);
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
  expect(values.sort()).toEqual(['excalidraw', 'librechat', 'navidrome', 'oarfish-own-web', 'vaultwarden']);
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
  // LibreChat is class own since main moved it: the own variant, no forced warning.
  await vi.waitFor(() => expect((screen.getByTestId('pub-add') as HTMLButtonElement).disabled).toBe(false));
  await fireEvent.click(screen.getByTestId('pub-add'));
  await fireEvent.change(screen.getByTestId('pub-add-app'), { target: { value: 'librechat' } });
  expect(screen.getByTestId('pub-add-confirmed')).toBeTruthy();
  expect(screen.getByTestId('pub-add-login')).toBeTruthy();
  expect(screen.queryByText('Diese App bekommt die Anmeldung davor fest dazu.')).toBeNull();
  // forced: no login choice, the extra login is fixed.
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

test('the kept URI opens the confirmation as QR, app link and key, and a wrong code keeps the form', async () => {
  const sent: unknown[] = [];
  let phase: PublishAnswer = setupAnswer({ second: true, pending: true });
  // The URI is kept until it is confirmed, discarded or replaced; only the
  // explicit ask (provisioning=1) answers it.
  let kept: string | null = publishProvisioning;
  let confirmResult = 'publish_code_invalid';
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') {
          sent.push(JSON.parse(String(init.body)));
          phase = { ...setupAnswer({ second: true, pending: true }), work: { operation: 'fedcba9876543210', action: 'secondconfirm', done: true, result: confirmResult } };
          if (confirmResult === 'success') kept = null;
          return new Response(JSON.stringify({ schema_version: 1, code: 'accepted', operation: 'fedcba9876543210' }));
        }
        const out: PublishAnswer = { ...phase };
        if (kept && u.includes('provisioning=1')) out.provisioning = kept;
        return new Response(JSON.stringify(out));
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(publishContainers()));
      return new Response('{}', { status: 404 });
    }),
  );
  render(PublishPage, { plugin, pollMs: 1 });
  // The explicit ask on the pending state opens the dialog: QR code, a link
  // that opens the app, and the key alone as text.
  const link = await screen.findByTestId('pub-provisioning');
  expect(link.getAttribute('href')).toBe(publishProvisioning);
  expect(screen.getByTestId('pub-qr').getAttribute('aria-label')).toBe('QR-Code für die Authenticator-App');
  expect((screen.getByTestId('pub-secret') as HTMLElement).textContent).toBe('JBSWY3DPEHPK3PXP');
  await fireEvent.input(screen.getByTestId('pub-confirm-password'), { target: { value: 'a-long-password' } });
  await fireEvent.input(screen.getByTestId('pub-confirm-code'), { target: { value: '000000' } });
  await fireEvent.submit(screen.getByTestId('pub-confirm-form'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'publish', action: 'secondconfirm', password: 'a-long-password', code: '000000' }]));
  // The wrong code: the text shows in the dialog, the form and the URI stay.
  expect((await screen.findByTestId('pub-confirm-error')).textContent).toContain('Code stimmt nicht');
  expect(screen.getByTestId('pub-confirm-submit')).toBeTruthy();
  expect(screen.getByTestId('pub-provisioning')).toBeTruthy();
  // A right code ends the confirmation and closes the dialog.
  confirmResult = 'success';
  await fireEvent.input(screen.getByTestId('pub-confirm-password'), { target: { value: 'a-long-password' } });
  await fireEvent.input(screen.getByTestId('pub-confirm-code'), { target: { value: '123456' } });
  await fireEvent.submit(screen.getByTestId('pub-confirm-form'));
  await vi.waitFor(() => expect(screen.queryByTestId('pub-provisioning')).toBeNull());
});

test('dialog closed, then recover: set up again and discard both work while pending', async () => {
  const sent: unknown[] = [];
  let phase: PublishAnswer = setupAnswer({ second: true, pending: true });
  let kept: string | null = publishProvisioning;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = String(url);
      if (u.includes('/api/v1/plugins/publish')) {
        if (init?.method === 'POST') {
          const body = JSON.parse(String(init.body)) as { action: string; second?: boolean };
          sent.push(body);
          kept = null; // a new operation replaces the kept URI
          if (body.action === 'second' && body.second === true) {
            phase = { ...setupAnswer({ second: true, pending: true }), work: { operation: '0123456789abcdef', action: 'second', done: true, result: 'success' } };
            kept = publishProvisioning; // the new operation answers a new URI
          } else if (body.action === 'second') {
            phase = { ...setupAnswer({ second: false }), work: { operation: '0123456789abcdef', action: 'second', done: true, result: 'success' } };
          }
          return new Response(JSON.stringify({ schema_version: 1, code: 'accepted', operation: '0123456789abcdef' }));
        }
        const out: PublishAnswer = { ...phase };
        if (kept && u.includes('provisioning=1')) out.provisioning = kept;
        return new Response(JSON.stringify(out));
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(publishContainers()));
      return new Response('{}', { status: 404 });
    }),
  );
  render(PublishPage, { plugin, pollMs: 1 });
  // The pending state asks for the kept URI and opens the dialog.
  expect(await screen.findByTestId('pub-provisioning')).toBeTruthy();
  // Close it without confirming: the pending section still offers both ways.
  await fireEvent.click(screen.getByTestId('pub-confirm-cancel'));
  expect(screen.queryByTestId('pub-provisioning')).toBeNull();
  expect(screen.getByTestId('pub-second-again')).toBeTruthy();
  expect(screen.getByTestId('pub-second-discard')).toBeTruthy();
  // Set up again: a new URI and the dialog opens.
  await fireEvent.click(screen.getByTestId('pub-second-again'));
  await fireEvent.input(screen.getByTestId('pub-second-password'), { target: { value: 'a-long-password' } });
  await fireEvent.click(screen.getByTestId('pub-second-confirm'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'publish', action: 'second', password: 'a-long-password', second: true }]));
  expect((await screen.findByTestId('pub-provisioning')).getAttribute('href')).toBe(publishProvisioning);
  // Close again, then discard: the pending secret is removed.
  await fireEvent.click(screen.getByTestId('pub-confirm-cancel'));
  await fireEvent.click(screen.getByTestId('pub-second-discard'));
  await fireEvent.input(screen.getByTestId('pub-second-password'), { target: { value: 'a-long-password' } });
  await fireEvent.click(screen.getByTestId('pub-second-confirm'));
  await vi.waitFor(() =>
    expect(sent).toEqual([
      { id: 'publish', action: 'second', password: 'a-long-password', second: true },
      { id: 'publish', action: 'second', password: 'a-long-password', second: false },
    ]),
  );
  await vi.waitFor(() => expect(screen.queryByTestId('pub-provisioning')).toBeNull());
  // The factor is off now: the way back is "Einschalten".
  expect(await screen.findByTestId('pub-second-on')).toBeTruthy();
  expect(screen.queryByTestId('pub-second-again')).toBeNull();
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

test('fail-closed: a stopped proxy shows the halted notice and the way back', async () => {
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
        return new Response(JSON.stringify(publishScenarios()['publish-halted']!));
      }
      if (u.includes('/api/v1/plugins/containers')) return new Response(JSON.stringify(publishContainers()));
      return new Response('{}', { status: 404 });
    }),
  );
  render(PublishPage, { plugin, pollMs: 100000 });
  const notice = await screen.findByTestId('pub-halted');
  expect(notice.textContent).toContain('angehalten');
  await fireEvent.click(screen.getByTestId('pub-on'));
  await vi.waitFor(() => expect(sent).toEqual([{ id: 'publish', action: 'on' }]));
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
