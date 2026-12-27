// The user of the hardware on the page Konto (ACC1, ADR 0021).
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import Account from './Account.svelte';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { forgetFiles, loadFilesAvailable } from '../lib/files.svelte';
import { forgetUserLink } from '../lib/hardwareUser.svelte';
import { fmt, msg, t } from '../lib/i18n';
import { adoptProfile } from '../lib/profile.svelte';

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const fp = (c: string) => 'SHA256:' + c.repeat(43);

let state: { reason: string; name: string; made: boolean; folder: string; keys: { kind: string; fingerprint: string; comment: string }[]; passwordLogin: boolean };
let sent: { path: string; body: Record<string, string> }[];
let refuse: string | null;
let files: boolean;

beforeEach(() => {
  state = { reason: '', name: 'anna', made: false, folder: '', keys: [{ kind: 'ssh-ed25519', fingerprint: fp('A'), comment: '<b>tablet</b>' }], passwordLogin: false };
  sent = [];
  refuse = null;
  files = true;
  forgetFiles();
  forgetUserLink();
  adoptProfile('', '');
  adoptAdmin({ open: true, remaining_seconds: 600 });
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init: RequestInit = {}) => {
      const account = () => json(200, { schema_version: 1, username: 'admin-test', display_name: '', start_folder: state.folder, created_at: '2026-01-01T00:00:00Z', sessions: [], activity: [] });
      const body = typeof init.body === 'string' ? (JSON.parse(init.body) as Record<string, string>) : {};
      if ((init.method ?? 'GET') === 'POST') sent.push({ path, body });
      if (path === '/api/v1/files') return json(200, { schema_version: 1, available: files });
      if (path === '/api/v1/account') return account();
      if (path === '/api/v1/account/profile') {
        state.folder = body.start_folder ?? '';
        return account();
      }
      if (path === '/api/v1/account/user') {
        if (init.method !== 'POST') return json(200, { schema_version: 1, reason: state.reason, name: state.name, made: state.made });
        if (body.action === 'users') return json(200, { schema_version: 1, users: ['anna'] });
        state.name = body.action === 'unlink' ? '' : body.name!;
        state.made = body.action === 'create';
        return json(200, { schema_version: 1, name: state.name, made: state.made });
      }
      if (path === '/api/v1/account/keys') {
        if (refuse && body.action !== 'list') return json(409, { error: { code: refuse } });
        if (body.action === 'add') state.keys.push({ kind: 'ssh-ed25519', fingerprint: fp('B'), comment: 'laptop' });
        if (body.action === 'remove') state.keys = state.keys.filter((k) => k.fingerprint !== body.fingerprint);
        return json(200, { schema_version: 1, name: state.name, password: !state.made, keys: state.keys, revision: '0'.repeat(32), ssh: { standard: true, password: state.passwordLogin, limited: false, running: true } });
      }
      return json(404, {});
    }),
  );
});
afterEach(() => {
  cleanup();
  clearAdmin();
  forgetUserLink();
  adoptProfile('', '');
  vi.unstubAllGlobals();
});

const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }));

describe('the user of the hardware', () => {
  it('is not offered while the root side lacks the operations', async () => {
    state.reason = 'needs_component_set';
    render(Account);
    await screen.findByText(t.accActivity!);
    await waitFor(() => expect(vi.mocked(fetch)).toHaveBeenCalledWith('/api/v1/account/user', expect.anything()));
    expect(screen.queryByText(t.huTitle!)).toBeNull();
    expect(screen.queryByText(t.skTitle!)).toBeNull();
  });

  it('is made with a checked name, and its folder becomes the start folder', async () => {
    state.name = '';
    await loadFilesAvailable();
    render(Account);
    await fireEvent.click(await screen.findByText(t.huCreateNew!));
    const field = await screen.findByLabelText(t.huNewName!);
    await fireEvent.input(field, { target: { value: 'Oarfish X' } });
    await click(t.huCreate!);
    expect(screen.getByText(msg('huErr.account_name_invalid'))).toBeTruthy();
    expect(sent.some((s) => s.body.action === 'create')).toBe(false);
    await fireEvent.input(field, { target: { value: 'ablage' } });
    await click(t.huCreate!);
    await screen.findByTestId('hardware-user');
    expect(sent).toContainEqual({ path: '/api/v1/account/user', body: { action: 'create', name: 'ablage' } });
    expect(sent).toContainEqual({ path: '/api/v1/account/profile', body: { start_folder: 'own' } });
    await waitFor(() => expect((screen.getByLabelText(t.accStartFolder!) as HTMLSelectElement).value).toBe('own'));
  });

  it('leads to its folder, and has a start folder, only while Files is on', async () => {
    files = false;
    await loadFilesAvailable();
    render(Account);
    await screen.findByTestId('hardware-user');
    expect(screen.queryByText(t.huOpenFolder!)).toBeNull();
    expect(screen.queryByLabelText(t.accStartFolder!)).toBeNull();
    files = true;
    await loadFilesAvailable();
    expect(await screen.findByText(t.huOpenFolder!)).toBeTruthy();
    expect(screen.getByLabelText(t.accStartFolder!)).toBeTruthy();
  });

  it('leads to the SSH keys on the page Netzwerk', async () => {
    render(Account);
    await screen.findByTestId('hardware-user');
    expect((screen.getByRole('link', { name: t.sshKeysOpen! }) as HTMLAnchorElement).getAttribute('href')).toBe('#/network/settings');
    expect(screen.queryByTestId('ssh-keys-list')).toBeNull();
  });

  it('is unlinked after a second question', async () => {
    render(Account);
    await screen.findByTestId('hardware-user');
    await click(t.huUnlink!);
    expect(sent.some((s) => s.body.action === 'unlink')).toBe(false);
    await click(t.huUnlinkYes!);
    await screen.findByText(t.huUseExisting!);
    expect(screen.queryByText(t.skTitle!)).toBeNull();
  });
});
