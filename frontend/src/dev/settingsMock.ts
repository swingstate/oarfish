// Development scenario mode for the settings page (SET1, docs/DEVELOPMENT.md).
//
// Only in the development server (import.meta.env.DEV) and only when the address
// has ?mock=settings-<name>: a fake fetch layer answers the session, settings,
// about, notice and healthz requests from the fixtures, and every change with
// the state it started with. No request leaves for a device. The production
// build does not contain this file (main.ts, vite.config.ts). Synthetic data only.
import { aboutBuild, lanOff, lanOn, lanOnFromLan, rolledBack, tailnetOff, tailnetOn, waiting, withName } from '../lib/settings.fixtures';
import type { SettingsView } from '../lib/settings';

/** A unique string: the production build is checked for it. */
export const devMockMarker = 'oarfish-dev-mock';

const scenarios: Record<string, SettingsView> = {
  'settings-off': { ...lanOff, update_notice: 'off' },
  'settings-on': lanOn,
  'settings-from-lan': lanOnFromLan,
  'settings-own-ca': withName({ ...lanOnFromLan, own_ca: 'on', ca_sha256: 'c4'.repeat(32), tailnet: tailnetOff }),
  'settings-pending': waiting('certificate', lanOn),
  'settings-rolled-back': rolledBack,
  'settings-tailnet-off': { ...lanOn, tailnet: tailnetOff },
  'settings-tailnet-on': { ...lanOn, tailnet: tailnetOn },
  'settings-tailnet-pending': waiting('tailnet_on', { ...lanOn, tailnet: tailnetOn }),
  'settings-tailnet-later': { ...lanOn, tailnet: { ...tailnetOff, reason: 'needs_component_set' } },
};

const json = (body: unknown) => new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } });

/** Replaces window.fetch. False: not a scenario of this file. */
export function installSettingsMock(name: string): boolean {
  const state = scenarios[name];
  if (!state) return false;
  let minutes = 15;
  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const href = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    const path = new URL(href, location.href).pathname;
    if (path === '/api/v1/session') {
      return json({ schema_version: 1, state: 'authenticated', username: 'admin', csrf_token: 'mock-csrf', admin: { open: true, remaining_seconds: 720 } });
    }
    if (path.startsWith('/api/v1/settings')) return json(state);
    if (path === '/api/v1/network/ssh') return json({ schema_version: 1, reason: '', ssh: { installed: true, running: true, boot: true, password: 'on', key: true, installing: false } });
    if (path === '/api/v1/network/config') {
      const links = [
        { name: 'if-a', wifi: false, own: false, dns: ['192.0.2.1'], address: '192.168.0.20/24', router: '192.168.0.1' },
        { name: 'if-b', wifi: true, own: true, dns: ['9.9.9.9', '1.1.1.1'], address: '192.168.0.21/24', router: '192.168.0.1' },
      ];
      return json({ schema_version: 1, reason: '', network: { backend: 'networkd', links, wifi: [{ id: '0a0b0c0d', name: 'Example' }], has_wifi: true, cable_ready: true, cable_only: false } });
    }
    if (path === '/api/v1/network/test') return json({ schema_version: 1, name: 'github.com', servers: [{ address: '192.0.2.1', ok: true, ms: 12 }], resolve: { ok: true, ms: 20 }, internet: { ok: true, ms: 35 } });
    if (path === '/api/v1/account/user') return json({ schema_version: 1, reason: '', name: 'anna', made: false });
    if (path === '/api/v1/account/keys') {
      const key = { kind: 'ssh-ed25519', fingerprint: 'SHA256:' + 'A'.repeat(43), comment: 'laptop', added: true };
      return json({ schema_version: 1, name: 'anna', password: true, keys: [key], revision: '0'.repeat(32), ssh: { standard: true, password: true, limited: false, running: true } });
    }
    if (path === '/api/v1/account' || path === '/api/v1/account/profile') {
      if (typeof init?.body === 'string') minutes = (JSON.parse(init.body) as { admin_minutes?: number }).admin_minutes ?? minutes;
      return json({ schema_version: 1, username: 'admin', display_name: '', start_folder: '', admin_minutes: minutes, admin_choice: true, created_at: '', sessions: [], activity: [] });
    }
    if (path === '/ca.crt') return new Response(new Uint8Array(420).map((_, i) => (i * 37) % 251));
    if (path === '/api/v1/about') return json(aboutBuild);
    if (path === '/api/v1/update/notice') return json({ schema_version: 1, installed_version: aboutBuild.version, available: { version: 'v0.0.1-example', channel: 'prerelease' } });
    if (path === '/healthz') return json({ status: 'ok', version: aboutBuild.version });
    return real(input, init);
  };
  console.info(`[${devMockMarker}] settings scenario "${name}"`);
  return true;
}
