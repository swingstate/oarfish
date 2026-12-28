import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { fmt, t } from '../lib/i18n';
import { isPrivateIPv4, splitServers } from '../lib/netconfig';
import NetworkConfig from './NetworkConfig.svelte';

const link = { name: 'if-a', wifi: false, own: false, dns: ['192.0.2.1'], address: '192.168.0.20/24', router: '192.168.0.1' };
const base = { backend: 'networkd', links: [link], wifi: [], has_wifi: true, cable_ready: true, cable_only: false };

const result = { name: 'github.com', servers: [{ address: '9.9.9.9', ok: false, ms: 4000 }], resolve: { ok: true }, internet: { ok: true } };

function server(network: object, reason = '') {
  const sent: Record<string, unknown>[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const body = init?.method === 'POST' ? (JSON.parse(String(init.body)) as Record<string, unknown>) : null;
      if (url === '/api/v1/network/test') return new Response(JSON.stringify(result), { status: 200, headers: { 'Content-Type': 'application/json' } });
      if (url !== '/api/v1/network/config') return new Response('{}', { status: 404 });
      if (body) sent.push(body);
      return new Response(JSON.stringify({ schema_version: 1, reason, network: body ? null : network }), { status: 200, headers: { 'Content-Type': 'application/json' } });
    }),
  );
  return sent;
}

const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }));
const type = (label: string, value: string) => fireEvent.input(screen.getByLabelText(label), { target: { value } });

beforeEach(() => adoptAdmin({ open: true, remaining_seconds: 600 }));
afterEach(() => {
  cleanup();
  clearAdmin();
  vi.unstubAllGlobals();
});

describe('NetworkConfig', () => {
  it('says why nothing is offered', async () => {
    server({}, 'needs_component_set');
    render(NetworkConfig);
    await waitFor(() => expect(screen.getByTestId('net-unavailable').textContent).toContain(t.dnsNeedsUpdate));
  });

  it('sends the DNS servers that were typed', async () => {
    const sent = server(base);
    render(NetworkConfig);
    await fireEvent.click(await screen.findByRole('button', { name: fmt('dnsChangeFor', { name: 'if-a' }) }));
    await fireEvent.click(screen.getByRole('radio', { name: t.dnsUseOwn }));
    await type(t.dnsServers, '9.9.9.9, 1.1.1.1');
    await click(t.dnsApply);
    await waitFor(() => expect(sent.at(-1)).toEqual({ action: 'dns', interface: 'if-a', servers: ['9.9.9.9', '1.1.1.1'] }));
  });

  it('sends a fixed address, prefilled from the current one', async () => {
    const sent = server(base);
    render(NetworkConfig);
    await fireEvent.click(await screen.findByRole('button', { name: fmt('ipChangeFor', { name: 'if-a' }) }));
    await fireEvent.click(screen.getByRole('radio', { name: t.ipUseFixed }));
    await type(t.ipAddress, '192.168.0.50');
    await click(t.dnsApply);
    await waitFor(() => expect(sent.at(-1)).toEqual({ action: 'ipv4', interface: 'if-a', address: '192.168.0.50/24', router: '192.168.0.1', servers: ['192.0.2.1'] }));
  });

  it('offers no change of an address fixed by something else', async () => {
    server({ ...base, links: [{ ...link, locked: true }] });
    render(NetworkConfig);
    await screen.findByTestId('address-if-a');
    expect(screen.queryByRole('button', { name: fmt('ipChangeFor', { name: 'if-a' }) })).toBeNull();
  });

  it('adds a Wi-Fi network and sends the password once', async () => {
    const sent = server(base);
    render(NetworkConfig);
    await fireEvent.click(await screen.findByRole('button', { name: t.wfAddTitle }));
    await type(t.wfName, 'Test');
    await type(t.wfPassword, 'fake-password');
    await click(t.wfAdd);
    await waitFor(() => expect(sent.at(-1)).toEqual({ action: 'wifi_add', name: 'Test', password: 'fake-password' }));
  });

  it('switches Wi-Fi off with cable only with a cable', async () => {
    server({ ...base, cable_ready: false });
    render(NetworkConfig);
    await screen.findByTestId('wifi-no-cable');
    expect((screen.getByRole('button', { name: t.sshSwitchOn }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('offers to keep or take back a change that waits', async () => {
    const sent = server({ ...base, pending: { kind: 'ipv4', interface: 'if-a', address: '192.168.0.50/24', remaining_seconds: 150 } });
    render(NetworkConfig);
    await waitFor(() => expect(screen.getByTestId('net-pending').textContent).toContain('2:30'));
    expect(screen.getByTestId('net-pending').textContent).toContain('192.168.0.50');
    // The test window is in front.
    await fireEvent.click(within(await screen.findByTestId('net-test-dialog')).getByRole('button', { name: t.dnsKeep }));
    await waitFor(() => expect(sent.at(-1)).toEqual({ action: 'confirm' }));
  });

  it('tests a change on trial and advises against keeping a failed one', async () => {
    server({ ...base, pending: { kind: 'dns', interface: 'if-a', remaining_seconds: 150 } });
    render(NetworkConfig);
    await waitFor(() => expect(screen.getByTestId('net-verdict').textContent).toBe(t.ntBad));
    expect(screen.getByTestId('net-test').textContent).toContain(fmt('ntServer', { address: '9.9.9.9' }));
  });

  it('tests the connection on request', async () => {
    server(base);
    render(NetworkConfig);
    await fireEvent.click(await screen.findByRole('button', { name: t.ntRun }));
    await screen.findByTestId('net-test');
  });

  it('checks what was typed', () => {
    expect(splitServers(' 9.9.9.9,1.1.1.1; 2001:db8::1 ')).toEqual(['9.9.9.9', '1.1.1.1', '2001:db8::1']);
    expect(isPrivateIPv4('10.0.0.5')).toBe(true);
    expect(isPrivateIPv4('8.8.8.8')).toBe(false);
  });
});
