import type { HostInventory } from './host';

/**
 * A host inventory as a Raspberry Pi OS card answers it, with fake names only:
 * NetworkManager, a stub resolver, a WireGuard interface, three listeners.
 */
export const hostFixture: HostInventory = {
  schema_version: 1,
  kinds: [
    { kind: 'unit', status: 'ok', facts: [], truncated: false },
    { kind: 'package', status: 'ok', facts: [], truncated: false },
    { kind: 'interface', status: 'ok', facts: [{ ref: 'wg0', state: 'wireguard' }], truncated: false },
    {
      kind: 'kernel_feature',
      status: 'ok',
      facts: [
        { ref: 'tun', state: 'present' },
        { ref: 'wireguard', state: 'not_loaded' },
        { ref: 'nf_tables', state: 'present' },
      ],
      truncated: false,
    },
    {
      kind: 'network_backend',
      status: 'ok',
      facts: [
        { ref: 'network_manager', state: 'active', active: 'active', start_mode: 'enabled', config: 'present' },
        { ref: 'dhcpcd', state: 'absent', config: 'absent' },
        { ref: 'netplan', state: 'absent', config: 'absent' },
      ],
      truncated: false,
    },
    { kind: 'resolver', status: 'ok', facts: [{ ref: 'resolv_conf', state: 'systemd_resolved' }], truncated: false },
    {
      kind: 'listener',
      status: 'ok',
      facts: [
        { ref: 'tcp4:22', state: 'listening', family: 'tcp4', port: 22, scope: 'all', owner: 'root' },
        { ref: 'tcp4:8484', state: 'listening', family: 'tcp4', port: 8484, scope: 'loopback', owner: 'oarfish' },
        { ref: 'udp4:5353', state: 'listening', family: 'udp4', port: 5353, scope: 'all', owner: 'other' },
      ],
      truncated: false,
    },
    {
      kind: 'route',
      status: 'ok',
      facts: [
        { ref: 'default_ipv4', state: 'present', interface: 'wlan0' },
        { ref: 'default_ipv6', state: 'absent' },
      ],
      truncated: false,
    },
    {
      kind: 'firewall_backend',
      status: 'ok',
      facts: [
        { ref: 'nftables', state: 'inactive', active: 'inactive', start_mode: 'disabled' },
        { ref: 'ufw', state: 'absent' },
      ],
      truncated: false,
    },
    { kind: 'container_engine', status: 'ok', facts: [], truncated: false },
    { kind: 'manager', status: 'unknown', facts: [], truncated: false },
  ],
};
