import { describe, expect, it } from 'vitest';
import { de, en } from './lib/i18n';
import { icons } from './lib/icons.fake';
import { routeFromHash, routes, type Route } from './routes';

describe('navigation list', () => {
  it('lists Dashboard first, then Gerät, then Speicher in Workload, then Netzwerk, Aktivität, Update and Einstellungen in System (Erweiterungen before Einstellungen, specification 7.2), and the account page outside it', () => {
    const nav = routes.filter((r) => r.nav !== false);
    expect(nav.map((r) => r.id)).toEqual(['dashboard', 'device', 'storage', 'network', 'activity', 'update', 'plugins', 'settings']);
    expect(nav.map((r) => de[r.labelKey])).toEqual(['Dashboard', 'Gerät', 'Speicher', 'Netzwerk', 'Aktivität', 'Update', 'Erweiterungen', 'Einstellungen']);
    expect(nav.map((r) => en[r.labelKey])).toEqual(['Dashboard', 'Device', 'Storage', 'Network', 'Activity', 'Update', 'Extensions', 'Settings']);
    expect(nav.map((r) => r.group)).toEqual([undefined, undefined, 'workload', 'system', 'system', 'system', 'system', 'system']);
    expect(nav.find((r) => r.id === 'storage')?.icon).toBe('drive');
    expect(nav.find((r) => r.id === 'plugins')?.icon).toBe('puzzle');
    expect(routeFromHash('#/storage').id).toBe('storage');
    expect(nav.find((r) => r.id === 'activity')?.icon).toBe('activity');
    expect(nav.find((r) => r.id === 'network')?.icon).toBe('network');
    expect(routeFromHash('#/network').id).toBe('network');
    expect(routeFromHash('#/activity').id).toBe('activity');
    expect(routeFromHash('#/update').id).toBe('update');
    expect(routes.filter((r) => r.nav === false).map((r) => r.id)).toEqual(['account']);
    expect(routeFromHash('#/account').id).toBe('account');
  });

  it('has unique ids and paths, a text in both languages, and a known icon for every entry', () => {
    expect(new Set(routes.map((r) => r.id)).size).toBe(routes.length);
    expect(new Set(routes.map((r) => r.path)).size).toBe(routes.length);
    for (const r of routes) {
      expect(de[r.labelKey], r.id).toBeTruthy();
      expect(en[r.labelKey], r.id).toBeTruthy();
      expect(icons, r.id).toContain(r.icon);
      expect(r.path.startsWith('#/'), r.id).toBe(true);
    }
  });

  it('resolves an address to its page, and anything else to the first page', () => {
    expect(routeFromHash('#/device').id).toBe('device');
    expect(routeFromHash('#/').id).toBe('dashboard');
    expect(routeFromHash('').id).toBe('dashboard');
    expect(routeFromHash('#main').id).toBe('dashboard');
    expect(routeFromHash('#/nowhere').id).toBe('dashboard');
  });

  it('finds a page added to the list without any other change', () => {
    const extra: Route = { ...routes[1]!, id: 'system', path: '#/system' };
    expect(routeFromHash('#/system', [...routes, extra]).id).toBe('system');
  });
});
