import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { t } from '../lib/i18n';
import SshAccessCard from './SshAccessCard.svelte';

const base = { installed: true, running: false, boot: false, password: 'off', key: false, installing: false };

function server(state: object, reason = '') {
  const sent: Record<string, unknown>[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const body = init?.method === 'POST' ? (JSON.parse(String(init.body)) as Record<string, unknown>) : null;
      if (url !== '/api/v1/network/ssh') return new Response('{}', { status: 404 });
      if (body) sent.push(body);
      return new Response(JSON.stringify({ schema_version: 1, reason, ssh: body ? state : null }), { status: 200, headers: { 'Content-Type': 'application/json' } });
    }),
  );
  return sent;
}

beforeEach(() => adoptAdmin({ open: true, remaining_seconds: 600 }));
afterEach(() => {
  cleanup();
  clearAdmin();
  vi.unstubAllGlobals();
});

describe('SshAccessCard', () => {
  it('says why nothing is offered', async () => {
    server(base, 'needs_component_set');
    render(SshAccessCard);
    await waitFor(() => expect(screen.getByTestId('ssh-unavailable').textContent).toContain(t.sshNeedsUpdate));
  });

  it('asks for the password to switch on, and sends it once', async () => {
    const sent = server(base);
    render(SshAccessCard);
    await fireEvent.click(await screen.findByRole('button', { name: t.sshSwitchOn }));
    const submit = screen.getAllByRole('button', { name: t.sshSwitchOn }).at(-1)!;
    expect((submit as HTMLButtonElement).disabled).toBe(true);
    await fireEvent.input(screen.getByLabelText(t.adminPasswordLabel), { target: { value: 'fake-password' } });
    await fireEvent.click(submit);
    await waitFor(() => expect(sent.at(-1)).toEqual({ action: 'enable', password: 'fake-password' }));
  });

  it('does not offer to forbid passwords without a key', async () => {
    server({ ...base, running: true, boot: true, password: 'on' });
    render(SshAccessCard);
    const forbid = await screen.findByRole('button', { name: t.sshForbid });
    expect((forbid as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId('ssh-needs-key')).toBeTruthy();
  });

  it('installs with passwords off unless chosen', async () => {
    const sent = server({ ...base, installed: false, password: 'unknown' });
    render(SshAccessCard);
    await fireEvent.click(await screen.findByRole('button', { name: t.sshSwitchOn }));
    expect((screen.getByRole('checkbox', { name: t.sshAllowPassword }) as HTMLInputElement).checked).toBe(false);
    await fireEvent.input(screen.getByLabelText(t.adminPasswordLabel), { target: { value: 'fake-password' } });
    await fireEvent.click(screen.getAllByRole('button', { name: t.sshSwitchOn }).at(-1)!);
    await waitFor(() => expect(sent.at(-1)).toEqual({ action: 'install', password_login: 'off', password: 'fake-password' }));
  });
});
