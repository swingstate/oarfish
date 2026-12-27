import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { splitServers } from '../lib/dns';
import { t } from '../lib/i18n';
import DnsCard from './DnsCard.svelte';

const links = [{ name: 'eth0', wifi: false, own: false, dns: ['192.0.2.1'] }];

function server(network: object, reason = '') {
  const sent: Record<string, unknown>[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const body = init?.method === 'POST' ? (JSON.parse(String(init.body)) as Record<string, unknown>) : null;
      if (url !== '/api/v1/network/config') return new Response('{}', { status: 404 });
      if (body) sent.push(body);
      return new Response(JSON.stringify({ schema_version: 1, reason, network: body ? null : network }), { status: 200, headers: { 'Content-Type': 'application/json' } });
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

describe('DnsCard', () => {
  it('says why nothing is offered', async () => {
    server({}, 'needs_component_set');
    render(DnsCard);
    await waitFor(() => expect(screen.getByTestId('dns-unavailable').textContent).toContain(t.dnsNeedsUpdate));
  });

  it('sends the servers that were typed', async () => {
    const sent = server({ backend: 'networkd', links });
    render(DnsCard);
    await fireEvent.click(await screen.findByRole('button', { name: /eth0/ }));
    await fireEvent.click(screen.getByRole('radio', { name: t.dnsUseOwn }));
    await fireEvent.input(screen.getByLabelText(t.dnsServers), { target: { value: '9.9.9.9, 1.1.1.1' } });
    await fireEvent.click(screen.getByRole('button', { name: t.dnsApply }));
    await waitFor(() => expect(sent.at(-1)).toEqual({ action: 'dns', interface: 'eth0', servers: ['9.9.9.9', '1.1.1.1'] }));
  });

  it('offers to keep or take back a change that waits', async () => {
    const sent = server({ backend: 'networkd', links, pending: { interface: 'eth0', servers: ['9.9.9.9'], remaining_seconds: 150 } });
    render(DnsCard);
    await waitFor(() => expect(screen.getByTestId('dns-pending').textContent).toContain('2:30'));
    expect((screen.getByRole('button', { name: /eth0/ }) as HTMLButtonElement).disabled).toBe(true);
    await fireEvent.click(screen.getByRole('button', { name: t.dnsKeep }));
    await waitFor(() => expect(sent.at(-1)).toEqual({ action: 'confirm' }));
  });

  it('says that an unconfirmed change was taken back', async () => {
    server({ backend: 'networkd', links, expired: true });
    render(DnsCard);
    await waitFor(() => expect(screen.getByTestId('dns-expired')).toBeTruthy());
  });

  it('splits what was typed', () => {
    expect(splitServers(' 9.9.9.9,1.1.1.1; 2001:db8::1 ')).toEqual(['9.9.9.9', '1.1.1.1', '2001:db8::1']);
  });
});
