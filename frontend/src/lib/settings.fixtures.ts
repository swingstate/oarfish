// Synthetic answers of the settings routes and GET /api/v1/about: documentation
// addresses and made-up fingerprints only.
import type { About, ChangeKind, HostnameView, SettingsView, TailnetView } from './settings';

export const certHex = 'a1b2c3d4'.repeat(8);
export const keyHex = '0f1e2d3c'.repeat(8);

export const lanOff: SettingsView = {
  schema_version: 1,
  lan: 'off',
  from_lan: false,
  lan_off_available: true,
  pending: null,
  notice: null,
  addresses: [],
  cert_sha256: '',
  key_sha256: '',
  update_notice: 'on',
};

export const lanOn: SettingsView = { ...lanOff, lan: 'on', addresses: ['192.0.2.7', 'fd00::7'], cert_sha256: certHex, key_sha256: keyHex };

export const lanOnFromLan: SettingsView = { ...lanOn, from_lan: true, lan_off_available: false };

export const waiting = (kind: ChangeKind, base: SettingsView, seconds = 175): SettingsView => ({
  ...base,
  pending: { kind, remaining_seconds: seconds, window_seconds: 180 },
});

// Access through the tailnet (ADR 0012 A6): addresses of the shared range only.
export const tailnetOff: TailnetView = { state: 'off', reason: '', addresses: [], from_tailnet: false, off_available: true };
export const tailnetOn: TailnetView = { ...tailnetOff, state: 'on', addresses: ['100.64.0.7'] };

// The device name (ADR 0012 A7): made-up names only.
export const nameCanChange: HostnameView = { name: 'oarfish-test', reason: '', local: false, tailscale: false };
export const withName = (base: SettingsView, hostname: Partial<HostnameView> = {}): SettingsView => ({ ...base, hostname: { ...nameCanChange, ...hostname } });

export const rolledBack: SettingsView = { ...lanOff, notice: { kind: 'lan_on', at: '2027-01-02T03:04:05Z' } };

export const aboutBuild: About = {
  schema_version: 1,
  version: 'v0.0.0-example',
  commit: '0123456789abcdef0123456789abcdef01234567',
  build_date: '2027-01-02T03:04:05Z',
  architecture: 'arm64',
  board_profile: 'generic',
  release_keys: ['0123456789ABCDEF'],
};
