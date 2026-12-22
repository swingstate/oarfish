import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import App from './App.svelte';
import { FakeEventSource } from './lib/eventsource.fake';
import { t } from './lib/i18n';
import { piMetrics } from './lib/metrics.fixtures';
import { signedIn } from './lib/session.fixtures';

beforeEach(() => {
  FakeEventSource.reset();
  vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  location.hash = '';
});

async function stubApi() {
  const device = await import('./lib/device.fixtures');
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) =>
      new Response(JSON.stringify(url === '/api/v1/session' ? signedIn : url === '/api/v1/metrics' ? piMetrics : device.piZero2W)),
    ),
  );
}

describe('App', () => {
  it('opens on Dashboard and replaces the old status view', async () => {
    await stubApi();
    render(App);
    expect(await screen.findByRole('heading', { level: 1, name: t.dashboardTitle })).toBeTruthy();
    expect(await screen.findByTestId('hostname')).toBeTruthy();
    expect(screen.queryByText('Oarfish-Dienst')).toBeNull();
  });

  it('has a navigation with Dashboard and the device page', async () => {
    await stubApi();
    render(App);

    const nav = await screen.findByRole('navigation', { name: t.navLabel });
    expect(nav).toBeTruthy();
    expect(screen.getByRole('link', { name: t.navDashboard }).getAttribute('aria-current')).toBe('page');
    expect(screen.getByRole('link', { name: t.navHardware }).getAttribute('aria-current')).toBeNull();
    expect(FakeEventSource.instances.length).toBeLessThanOrEqual(1);

    await fireEvent.click(screen.getByRole('link', { name: t.navHardware }));
    // jsdom fires hashchange asynchronously
    expect(await screen.findByRole('heading', { level: 1, name: t.deviceTitle })).toBeTruthy();
    expect(await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0')).toBeTruthy();
    expect(screen.getByRole('link', { name: t.navHardware }).getAttribute('aria-current')).toBe('page');
    // Leaving Dashboard closes its stream; the page Hardware has its own for the load of the moment.
    expect(FakeEventSource.instances.filter((es) => !es.closed)).toEqual([FakeEventSource.last]);

    await fireEvent.click(screen.getByRole('link', { name: t.navDashboard }));
    expect(await screen.findByRole('heading', { level: 1, name: t.dashboardTitle })).toBeTruthy();
    expect(FakeEventSource.last.closed).toBe(false);
  });

  it('opens the device page directly from the address', async () => {
    location.hash = '#/hardware';
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => (url === '/api/v1/session' ? new Response(JSON.stringify(signedIn)) : Promise.reject(new TypeError('offline')))),
    );
    render(App);
    expect(await screen.findByRole('heading', { level: 1, name: t.deviceTitle })).toBeTruthy();
    expect(FakeEventSource.instances.length).toBeLessThanOrEqual(1); // one stream for the load of the moment, never two
  });
});

describe('the sub-page of a section on the page Netzwerk (D-C132)', () => {
  it('opens #/network/<id> as part of Netzwerk, with the plugin name as h1 and in the tab title', async () => {
    location.hash = '#/network/tailscale';
    const plugins = {
      schema_version: 1,
      system: 'ok',
      any_available: true,
      plugins: [
        {
          id: 'tailscale',
          name_key: 'plg.tailscale.name',
          state: 'active',
          failures: 0,
          contributions: [{ point: 'section', page: 'network', view: 'network' }],
          texts: { de: { 'plg.tailscale.name': 'Tailscale' }, en: { 'plg.tailscale.name': 'Tailscale' } },
        },
      ],
    };
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) =>
        url === '/api/v1/session'
          ? new Response(JSON.stringify(signedIn))
          : url === '/api/v1/plugins'
            ? new Response(JSON.stringify(plugins))
            : new Response(JSON.stringify({ schema_version: 1, read_at: '2026-12-20T10:00:00Z', stale: false, elements: [] })),
      ),
    );
    render(App);
    expect(await screen.findByRole('heading', { level: 1, name: 'Tailscale' })).toBeTruthy();
    expect(screen.getByRole('link', { name: t.navNetwork }).getAttribute('aria-current')).toBe('page');
    await waitFor(() => expect(document.title).toBe('Tailscale · Oarfish'));
  });
});

describe('App shell', () => {
  it('has the landmarks banner, navigation and main, one level-1 heading, and the page title in the tab', async () => {
    await stubApi();
    render(App);
    await screen.findByTestId('hostname');
    expect(screen.getAllByRole('banner')).toHaveLength(1);
    expect(screen.getAllByRole('navigation')).toHaveLength(1);
    expect(screen.getAllByRole('main')).toHaveLength(1);
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    expect(document.title).toBe(`${t.navDashboard} · ${t.brandName}`);
    // Headings never skip a level: every h3 sits under an h2, every h4 under an h3.
    const levels = Array.from(document.querySelectorAll('h1, h2, h3, h4')).map((h) => Number(h.tagName[1]));
    levels.reduce((previous, level) => {
      expect(level - previous).toBeLessThanOrEqual(1);
      return level;
    }, 0);
  });

  it('keeps exactly one live region in the whole app, the alert list, on Dashboard', async () => {
    await stubApi();
    render(App);
    await screen.findByTestId('hostname');
    expect(document.querySelectorAll('[aria-live], [role="status"], [role="alert"], [role="log"]')).toHaveLength(1);
    expect(document.querySelector('[aria-live]')!.classList.contains('alert-list')).toBe(true);
  });

  it('is operated with native elements only, on both pages', async () => {
    await stubApi();
    render(App);
    await screen.findByTestId('hostname');
    const interactive = (root: ParentNode) => Array.from(root.querySelectorAll('a, button, summary, input, select, textarea, [tabindex], [role="button"], [role="link"]'));
    for (const el of interactive(document)) {
      expect(['A', 'BUTTON', 'SUMMARY', 'MAIN']).toContain(el.tagName);
      if (el.hasAttribute('tabindex')) expect(Number(el.getAttribute('tabindex'))).toBeLessThanOrEqual(0);
    }
    await fireEvent.click(screen.getByRole('link', { name: t.navHardware }));
    await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0');
    for (const el of interactive(document)) expect(['A', 'BUTTON', 'SUMMARY', 'MAIN']).toContain(el.tagName);
    await waitFor(() => expect(document.title).toBe(`${t.navHardware} · ${t.brandName}`));
    expect(document.querySelectorAll('[aria-live]')).toHaveLength(0);
  });

  it('keeps the page when the skip link is used', async () => {
    location.hash = '#/hardware';
    await stubApi();
    render(App);
    await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0');
    await fireEvent.click(screen.getByText(t.skipLink));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('main')));
    expect(screen.getByRole('heading', { level: 1, name: t.deviceTitle })).toBeTruthy();
  });
});

describe('header strip (VR1a)', () => {
  it('holds one user menu in main, outside the sidebar, and one heading', async () => {
    await stubApi();
    render(App);
    await screen.findByTestId('hostname');
    const menus = document.querySelectorAll('details.user-menu');
    expect(menus).toHaveLength(1);
    expect(screen.getByRole('main').contains(menus[0]!)).toBe(true);
    expect(screen.getByRole('banner').contains(menus[0]!)).toBe(false);
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
  });

  it('moves the focus to the page heading after a route change, not on the first page', async () => {
    await stubApi();
    render(App);
    await screen.findByTestId('hostname');
    expect(document.activeElement).toBe(document.body);

    await fireEvent.click(screen.getByRole('link', { name: t.navHardware }));
    const heading = await screen.findByRole('heading', { level: 1, name: t.deviceTitle });
    await waitFor(() => expect(document.activeElement).toBe(heading));
    expect(document.querySelectorAll('details.user-menu')).toHaveLength(1);
  });
});
