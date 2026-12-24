// The groups of the service list, by the service's name and kind. A view only:
// what may be done with a service is decided by the core and the broker.
import type { ServiceRow } from './services';

export const serviceGroups = ['oarfish', 'network', 'apps', 'system'] as const;
export type ServiceGroup = (typeof serviceGroups)[number];

const apps = /^(podman|docker|containerd|caddy|smbd|nmbd|samba|nfs|rpc)/;
const network = /^(NetworkManager|systemd-networkd|systemd-resolved|wpa_supplicant|netplan-|ssh|sshd|tailscaled|avahi|ModemManager|dhcpcd|bluetooth|wg-quick)/;

export function groupOf(r: ServiceRow): ServiceGroup {
  if (r.name.startsWith('oarfish')) return 'oarfish';
  if (r.critical === 'container' || apps.test(r.name)) return 'apps';
  if (['network', 'ssh', 'remote_access'].includes(r.critical) || network.test(r.name)) return 'network';
  return 'system';
}
