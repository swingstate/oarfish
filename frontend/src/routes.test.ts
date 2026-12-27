import { describe, expect, it } from 'vitest';
import { de, en } from './lib/i18n';
import { icons } from './lib/icons.fake';
import { routeFromHash, routes, type Route } from './routes';

describe('navigation list', () => {
  it('is one flat list (specification 7.2, D-C135): Dashboard, Hardware, Speicher, Dateien, Netzwerk, Aktivität, Erweiterungen, Einstellungen, and the account page outside it', () => {
    const nav = routes.filter((r) => r.nav !== false);
    expect(nav.map((r) => r.id)).toEqual(['dashboard', 'hardware', 'storage', 'files', 'network', 'activity', 'plugins', 'settings']);
    expect(nav.map((r) => de[r.labelKey])).toEqual(['Dashboard', 'Hardware', 'Speicher', 'Dateien', 'Netzwerk', 'Aktivität', 'Erweiterungen', 'Einstellungen']);
    expect(nav.map((r) => en[r.labelKey])).toEqual(['Dashboard', 'Hardware', 'Storage', 'Files', 'Network', 'Activity', 'Extensions', 'Settings']);
    expect(routes.every((r) => !('group' in r))).toBe(true);
    expect(routes.some((r) => r.id === 'update')).toBe(false);
    expect(nav.find((r) => r.id === 'storage')?.icon).toBe('drive');
    expect(nav.find((r) => r.id === 'plugins')?.icon).toBe('puzzle');
    expect(routeFromHash('#/storage').id).toBe('storage');
    expect(nav.find((r) => r.id === 'activity')?.icon).toBe('activity');
    expect(nav.find((r) => r.id === 'network')?.icon).toBe('network');
    expect(routeFromHash('#/network').id).toBe('network');
    expect(routeFromHash('#/activity').id).toBe('activity');
    // The update is an area of Einstellungen; the old address of the page is gone (no bookmarks to keep).
    expect(routeFromHash('#/settings/update').id).toBe('settings');
    expect(routeFromHash('#/update').id).toBe('dashboard');
    expect(routeFromHash('#/device').id).toBe('dashboard');
    expect(routes.filter((r) => r.nav === false).map((r) => r.id)).toEqual(['about', 'more', 'account']);
    expect(routeFromHash('#/about').id).toBe('about');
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
    expect(routeFromHash('#/hardware').id).toBe('hardware');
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
