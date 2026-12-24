import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/svelte';
import DiagnosisCard from './DiagnosisCard.svelte';
import { hostFixture } from '../lib/host.fixtures';
import { fetchHost, hostRows } from '../lib/host';
import { de, en, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';

afterEach(() => vi.unstubAllGlobals());

function stubHost(...answers: (unknown | Error)[]) {
  const fetchFn = vi.fn();
  for (const a of answers) {
    if (a instanceof Error) fetchFn.mockRejectedValueOnce(a);
    else fetchFn.mockResolvedValueOnce(new Response(JSON.stringify(a)));
  }
  vi.stubGlobal('fetch', fetchFn);
  return fetchFn;
}

const show = () => render(DiagnosisCard, { capabilities: [], matchedBy: 'device_tree' });

const value = (kind: string) => screen.getByTestId('host-' + kind).textContent?.replace(/\s+/g, ' ').trim();

describe('Diagnosis card', () => {
  it('shows a loading state, then the facts in plain words', async () => {
    stubHost(hostFixture);
    show();
    expect(screen.getByRole('status').textContent).toBe(t.hostLoading);
    expect(await screen.findByText('Netzwerkverwaltung')).toBeTruthy();
    expect(screen.getByRole('region', { name: t.diagHeading })).toBeTruthy();
    expect(value('network_backend')).toBe('NetworkManager (aktiv)');
    expect(value('resolver')).toBe('systemd-resolved (lokaler Zwischenspeicher)');
    expect(value('firewall_backend')).toBe('nftables (nicht aktiv)');
    expect(value('route')).toBe('IPv4 über wlan0, IPv6: keine');
    expect(value('interface')).toBe('wg0 (WireGuard)');
    expect(value('kernel_feature')).toBe('Tunnel (TUN), nftables');
    expect(value('container_engine')).toBe(t.hostNone);
    // A kind that could not be read says so; it is never "none".
    expect(value('manager')).toBe(t.hostUnknown);
    // With an empty software table, services and packages are not rows.
    expect(screen.queryByTestId('host-unit')).toBeNull();
    expect(screen.queryByTestId('host-package')).toBeNull();
    // The ports are a table, one row each.
    const rows = within(screen.getByRole('table')).getAllByRole('row').slice(1);
    expect(rows.map((r) => [...r.querySelectorAll('td')].map((c) => c.textContent).join(' | '))).toEqual([
      '22/TCP | alle Adressen | System',
      '8484/TCP | nur diese Hardware | Oarfish',
      '5353/UDP | alle Adressen | anderes Programm',
    ]);
    // Read only: no button, no form, no input.
    expect(screen.queryAllByRole('button')).toHaveLength(0);
    expect(document.querySelector('form, input, select, textarea')).toBeNull();
  });

  it('shows an error with a way to load again', async () => {
    const fetchFn = stubHost(new TypeError('offline'), hostFixture);
    show();
    expect((await screen.findByRole('alert')).textContent).toContain(t.hostError);
    await fireEvent.click(screen.getByRole('button', { name: t.hostReload }));
    expect(await screen.findByText('Netzwerkverwaltung')).toBeTruthy();
    expect(fetchFn).toHaveBeenCalledTimes(2);
  });

  it('says when a kind has more entries than shown', async () => {
    const inv = structuredClone(hostFixture);
    inv.kinds.find((k) => k.kind === 'listener')!.truncated = true;
    stubHost(inv);
    show();
    expect(await screen.findByText(t.hostTruncated)).toBeTruthy();
  });

  it('speaks English with the same rows', async () => {
    setLang('en');
    try {
      stubHost(hostFixture);
      show();
      expect(await screen.findByText('Network management')).toBeTruthy();
      expect(value('route')).toBe('IPv4 through wlan0, IPv6: none');
      expect(screen.getByTestId('diag-summary').textContent).toContain('Open ports: 3');
    } finally {
      setLang('de');
    }
  });
});

describe('host library', () => {
  it('lists a port once when IPv4 and IPv6 both have it', () => {
    const f = { ref: 'x', state: 'listening', port: 22, scope: 'all', owner: 'root' };
    const rows = hostRows({ schema_version: 1, kinds: [{ kind: 'listener', status: 'ok', truncated: false, facts: [{ ...f, family: 'tcp4' }, { ...f, family: 'tcp6' }] }] });
    expect(rows[0].ports).toHaveLength(1);
  });

  it('refuses an answer of another shape', async () => {
    for (const body of [{}, { schema_version: 2, kinds: [] }, { schema_version: 1, kinds: [{ kind: 1 }] }, []]) {
      const r = await fetchHost(vi.fn().mockResolvedValue(new Response(JSON.stringify(body))));
      expect(r.ok, JSON.stringify(body)).toBe(false);
    }
    const r = await fetchHost(vi.fn().mockResolvedValue(new Response('{}', { status: 503 })));
    expect(r.ok).toBe(false);
  });

  it('has a label for every kind and a word for every value the core sends, in both languages', () => {
    const kinds = ['unit', 'package', 'interface', 'kernel_feature', 'network_backend', 'resolver', 'listener', 'route', 'firewall_backend', 'container_engine', 'manager'];
    const words = [
      ...kinds.map((k) => 'hostField.' + k),
      ...['network_manager', 'systemd_networkd', 'dhcpcd', 'ifupdown', 'netplan'].map((r) => 'hostBackend.' + r),
      ...['nftables', 'ufw', 'firewalld', 'iptables_persistent'].map((r) => 'hostFirewall.' + r),
      ...['cockpit', 'webmin', 'packagekit', 'unattended_upgrades', 'snapd'].map((r) => 'hostManager.' + r),
      ...['systemd_resolved', 'network_manager', 'resolvconf', 'plain_file', 'other', 'missing'].map((r) => 'hostResolver.' + r),
      ...['wireguard', 'tun', 'bridge', 'veth', 'vlan'].map((r) => 'hostIf.' + r),
      ...['tun', 'wireguard', 'bridge', 'nf_tables', 'overlay'].map((r) => 'hostFeature.' + r),
      ...['loopback', 'all', 'specific'].map((r) => 'hostScope.' + r),
      ...['root', 'oarfish', 'other'].map((r) => 'hostOwner.' + r),
    ];
    for (const key of words) {
      expect(Object.hasOwn(de, key), key).toBe(true);
      expect(Object.hasOwn(en, key), key).toBe(true);
    }
    expect(hostRows({ schema_version: 1, kinds: [] })).toEqual([]);
  });
});
