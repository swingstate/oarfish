// The SSH keys of the linked user, on the page Netzwerk (ACC1, ADR 0021 and 0028).
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import SshKeysCard from './SshKeysCard.svelte';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { fingerprintOf, forgetUserLink, pastedKey } from '../lib/hardwareUser.svelte';
import { fmt, msg, t } from '../lib/i18n';

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const line = 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA laptop';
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
  forgetUserLink();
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
  vi.unstubAllGlobals();
});

const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }));
const submit = () => screen.getByRole('button', { name: t.skAddSubmit }) as HTMLButtonElement;
const paste = (value: string) => fireEvent.input(screen.getByLabelText(t.skKeyLabel!), { target: { value } });

describe('the SSH keys', () => {
  it('shows names as text and warns before the last key goes', async () => {
    render(SshKeysCard, { user: 'anna' });
    const list = await screen.findByTestId('ssh-keys-list');
    expect(list.textContent).toContain('<b>tablet</b>');
    await click(fmt('skRemoveName', { name: '<b>tablet</b>' }));
    expect(screen.getByTestId('ssh-last').textContent).toContain('anna');
    await click(t.skRemoveLast!);
    await screen.findByText(t.skNone!);
    expect(sent.at(-1)!.body).toEqual({ action: 'remove', fingerprint: fp('A'), revision: '0'.repeat(32) });
  });

  it('sends no private key', async () => {
    render(SshKeysCard, { user: 'anna' });
    await screen.findByTestId('ssh-keys-list');
    await click(t.skAdd!);
    await paste('-----BEGIN OPENSSH PRIVATE KEY-----\nsentinel');
    expect(screen.getByTestId('ssh-error').textContent).toContain(t.skPrivate);
    expect((screen.getByLabelText(t.skKeyLabel!) as HTMLTextAreaElement).value).toBe('');
    expect(submit().disabled).toBe(true);
    expect(sent.every((s) => s.body.action !== 'add')).toBe(true);
  });

  it('needs the password and shows the warning for a user that can become root', async () => {
    render(SshKeysCard, { user: 'anna' });
    await screen.findByTestId('ssh-keys-list');
    await click(t.skAdd!);
    await paste(line);
    expect(screen.getByTestId('ssh-warning').textContent).toContain(t.skWarning);
    expect(submit().disabled).toBe(true);
    const password = screen.getByLabelText(t.adminPasswordLabel!) as HTMLInputElement;
    refuse = 'wrong_password';
    await fireEvent.input(password, { target: { value: 'Sentinel-Pw-1' } });
    await fireEvent.click(submit());
    await waitFor(() => expect(screen.getByTestId('ssh-error').textContent).toContain(msg('huErr.wrong_password')));
    expect(password.value).toBe('');
    refuse = null;
    await fireEvent.input(password, { target: { value: 'Sentinel-Pw-2' } });
    await fireEvent.click(submit());
    await waitFor(() => expect(screen.getByTestId('ssh-keys-list').textContent).toContain('laptop'));
    expect(sent.at(-1)!.body).toEqual({ action: 'add', key: line, password: 'Sentinel-Pw-2' });
    expect(screen.queryByTestId('ssh-preview')).toBeNull();
  });

  it('asks for no password when Oarfish made the user', async () => {
    state.made = true;
    render(SshKeysCard, { user: 'anna' });
    await screen.findByTestId('ssh-keys-list');
    await click(t.skAdd!);
    await paste(line);
    expect(screen.queryByTestId('ssh-warning')).toBeNull();
    expect(submit().disabled).toBe(false);
  });

  it('knows what was pasted', async () => {
    expect(pastedKey('  ').state).toBe('empty');
    expect(pastedKey('PuTTY-User-Key-File-3: ssh-ed25519').state).toBe('private');
    for (const bad of ['hello', 'command="x" ' + line, line + '\n' + line, 'ssh-dss AAAA x']) expect(pastedKey(bad).state, bad).toBe('invalid');
    expect(pastedKey(line)).toMatchObject({ state: 'public', kind: 'ssh-ed25519', comment: 'laptop' });
    expect(await fingerprintOf(line)).toMatch(/^SHA256:[A-Za-z0-9+/]{43}$/);
  });
});
