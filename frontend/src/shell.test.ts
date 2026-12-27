// The shell of U1: the flat navigation (specification 7.2, D-C135), the language switch,
// the version line, and what the frontend must not call yet.
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import App from './App.svelte';
import AppShell from './components/AppShell.svelte';
import { FakeEventSource } from './lib/eventsource.fake';
import { t } from './lib/i18n';
import { initLang, LANG_KEY } from './lib/lang.svelte';
import { piMetrics } from './lib/metrics.fixtures';
import { signedIn } from './lib/session.fixtures';
import type { NavItem } from './lib/ui';
import { fetchVersion } from './lib/version';
import { routes } from './routes';

const page = createRawSnippet(() => ({ render: () => '<p>Seite</p>' }));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  Object.defineProperty(navigator, 'languages', { value: ['de-DE', 'de'], configurable: true });
  location.hash = '';
});

/** The link texts of the navigation, in order. */
function links(nav: HTMLElement) {
  return Array.from(nav.querySelectorAll('a')).map((a) => a.textContent?.trim());
}

describe('flat navigation (specification 7.2, D-C135)', () => {
  const items: NavItem[] = [
    { id: 'dashboard', href: '#/', label: 'Dashboard', icon: 'home' },
    { id: 'hardware', href: '#/hardware', label: 'Hardware', icon: 'device' },
    { id: 'settings', href: '#/settings', label: 'Einstellungen', icon: 'settings' },
  ];

  it('shows one list in the given order, without group headings', () => {
    render(AppShell, { items, current: 'dashboard', children: page });
    const nav = screen.getByRole('navigation', { name: t.navLabel });
    expect(nav.querySelectorAll('ul')).toHaveLength(1);
    expect(nav.querySelector('p')).toBeNull();
    expect(nav.querySelector('[aria-labelledby]')).toBeNull();
    expect(links(nav)).toEqual(['Dashboard', 'Hardware', 'Einstellungen']);
  });

  it('marks exactly the current entry', () => {
    render(AppShell, { items, current: 'hardware', children: page });
    const marked = screen.getAllByRole('link', { current: 'page' });
    expect(marked.map((a) => a.textContent?.trim())).toEqual(['Hardware']);
  });

  it('has an entry only for a page that exists, in the order of the owner: Dashboard, Hardware, Speicher, Dateien, Netzwerk, Aktivität, Erweiterungen, Einstellungen', () => {
    const nav = routes.filter((r) => r.nav !== false);
    expect(nav.map((r) => [r.id, r.path])).toEqual([
      ['dashboard', '#/'],
      ['hardware', '#/hardware'],
      ['storage', '#/storage'],
      ['files', '#/files'],
      ['network', '#/network'],
      ['activity', '#/activity'],
      // only while a plugin fits this device: App.svelte leaves it out otherwise (G8.3)
      ['plugins', '#/plugins'],
      ['settings', '#/settings'],
    ]);
  });
});

function stubApi(healthz: () => Response | Promise<Response>) {
  return import('./lib/device.fixtures').then((device) => {
    vi.stubGlobal('EventSource', FakeEventSource);
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url === '/healthz') return healthz();
        return new Response(JSON.stringify(url === '/api/v1/session' ? signedIn : url === '/api/v1/metrics' ? piMetrics : device.piZero2W));
      }),
    );
  });
}

describe('the entry Dateien (ADR 0017 A4)', () => {
  beforeEach(() => FakeEventSource.reset());

  async function start(available: boolean): Promise<void> {
    const { overviewOf, probeEntry } = await import('./lib/plugins.fixtures');
    const { filesReply, filesResponse } = await import('./lib/files.fixtures');
    const device = await import('./lib/device.fixtures');
    const entry = { ...probeEntry('active'), id: 'files', contributions: [{ point: 'page', group: 'system', view: 'manager' }] };
    vi.stubGlobal('EventSource', FakeEventSource);
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url === '/api/v1/session') return new Response(JSON.stringify(signedIn));
        if (url === '/api/v1/files') return new Response(JSON.stringify({ schema_version: 1, available }));
        if (url === '/api/v1/plugins') return new Response(JSON.stringify(overviewOf(available ? [entry] : [])));
        const files = filesReply(url);
        if (files) return filesResponse(files);
        return new Response(JSON.stringify(url === '/api/v1/metrics' ? piMetrics : device.piZero2W));
      }),
    );
    render(App);
    await screen.findByRole('navigation', { name: t.navLabel });
  }

  it('is not there while the extension is off, and its address shows the first page', async () => {
    location.hash = '#/files';
    await start(false);
    await waitFor(() => expect(vi.mocked(fetch).mock.calls.some((c) => c[0] === '/api/v1/files')).toBe(true));
    expect(links(screen.getByRole('navigation', { name: t.navLabel }))).not.toContain(t.navFiles);
    expect(screen.queryByTestId('files-page')).toBeNull();
  });

  it('is there while it is on, also under the address every page of an extension has', async () => {
    location.hash = '#/x/files/manager';
    await start(true);
    expect(await screen.findByTestId('files-page')).toBeTruthy();
    expect(screen.getByRole('link', { current: 'page' }).textContent?.trim()).toBe(t.navFiles);
  });
});

describe('language switch in the shell', () => {
  beforeEach(() => FakeEventSource.reset());

  // Since SET1 the switch is on the settings page (D-C77 item 3).
  beforeEach(() => (location.hash = '#/settings'));

  it('switches the whole interface and html lang without a reload, and remembers only the code', async () => {
    await stubApi(() => new Response(JSON.stringify({ status: 'ok', version: 'v1.2.3', pid: 7 })));
    render(App);
    await screen.findByRole('navigation', { name: t.navLabel });
    expect(document.documentElement.lang).toBe('de');

    const group = screen.getByRole('group', { name: 'Sprache' });
    const german = screen.getByRole('button', { name: 'Deutsch' });
    const english = screen.getByRole('button', { name: 'English' });
    expect(group.contains(german) && group.contains(english)).toBe(true);
    expect(german.getAttribute('aria-pressed')).toBe('true');
    expect(english.getAttribute('aria-pressed')).toBe('false');

    await fireEvent.click(english);
    expect(document.documentElement.lang).toBe('en');
    expect(screen.getByRole('navigation', { name: 'Main navigation' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Hardware' })).toBeTruthy();
    expect(screen.getByRole('group', { name: 'Language' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'English' }).getAttribute('aria-pressed')).toBe('true');
    expect(document.title).toBe('Settings · Oarfish');
    expect((await screen.findByTestId('version')).textContent).toBe('Version v1.2.3');
    expect(localStorage.getItem(LANG_KEY)).toBe('en');
    expect(localStorage.length).toBe(1);

    await fireEvent.click(screen.getByRole('button', { name: 'Deutsch' }));
    expect(document.documentElement.lang).toBe('de');
    expect(screen.getByRole('link', { name: 'Hardware' })).toBeTruthy();
  });

  it('is not in the sidebar any more; on the settings page it is reachable with the keyboard, after the navigation', async () => {
    await stubApi(() => new Response('{}', { status: 500 }));
    render(App);
    await screen.findByRole('navigation', { name: t.navLabel });
    expect(screen.getByRole('button', { name: 'Deutsch' }).closest('header')).toBeNull();
    const focusable = Array.from(document.querySelectorAll<HTMLElement>('a[href], button:not(:disabled), summary'));
    const names = focusable.map((e) => e.textContent?.trim());
    expect(names.indexOf('Hardware')).toBeLessThan(names.indexOf('Deutsch'));
    expect(names.indexOf('Deutsch') + 1).toBe(names.indexOf('English'));
    for (const name of ['Deutsch', 'English']) {
      const button = screen.getByRole('button', { name });
      expect(button.tagName).toBe('BUTTON');
      expect(button.getAttribute('tabindex')).toBeNull();
    }
  });

  it('starts in English for an English browser and in German after the switch and a reload', async () => {
    Object.defineProperty(navigator, 'languages', { value: ['en-GB'], configurable: true });
    initLang();
    await stubApi(() => new Response('{}', { status: 500 }));
    render(App);
    expect(await screen.findByRole('navigation', { name: 'Main navigation' })).toBeTruthy();
    expect(document.documentElement.lang).toBe('en');

    await fireEvent.click(screen.getByRole('button', { name: 'Deutsch' }));
    cleanup();
    initLang(); // a reload: the stored choice wins over the browser
    render(App);
    expect(await screen.findByRole('navigation', { name: 'Hauptnavigation' })).toBeTruthy();
    expect(document.documentElement.lang).toBe('de');
  });
});

describe('version line', () => {
  beforeEach(() => FakeEventSource.reset());

  it('shows the version from /healthz in the sidebar footer', async () => {
    await stubApi(() => new Response(JSON.stringify({ status: 'ok', version: 'v0.1.0-alpha.7', pid: 1 })));
    render(App);
    const line = await screen.findByTestId('version');
    expect(line.textContent).toBe('Version v0.1.0-alpha.7');
    expect(line.closest('header')).toBeTruthy();
  });

  it('shows nothing, and no error, when the request fails or the answer is not a version', async () => {
    for (const answer of [
      () => new Response('{}', { status: 503 }),
      () => Promise.reject(new TypeError('offline')) as unknown as Response,
      () => new Response('<html>', { status: 200 }),
      () => new Response(JSON.stringify({ version: '<img src=x onerror=1>' })),
      () => new Response(JSON.stringify({ version: 12 })),
    ]) {
      cleanup();
      FakeEventSource.reset();
      await stubApi(answer);
      render(App);
      await screen.findByRole('navigation', { name: t.navLabel });
      await waitFor(() => expect((fetch as ReturnType<typeof vi.fn>).mock.calls.some((c) => c[0] === '/healthz')).toBe(true));
      await new Promise((r) => setTimeout(r, 0));
      expect(screen.queryByTestId('version')).toBeNull();
      expect(screen.queryByRole('alert')).toBeNull();
    }
  });

  it('fetchVersion accepts a plausible version only', async () => {
    const ok = (version: unknown) => (async () => new Response(JSON.stringify({ version }))) as unknown as typeof fetch;
    expect(await fetchVersion(ok('v1.2.3-rc.1+build'))).toBe('v1.2.3-rc.1+build');
    expect(await fetchVersion(ok('a b'))).toBeNull();
    expect(await fetchVersion(ok(''))).toBeNull();
    expect(await fetchVersion(ok('x'.repeat(65)))).toBeNull();
  });
});

describe('the update notice route (ADR 0010, A11.1, D-C68, D-C119)', () => {
  function sources(dir: string, out: string[] = []): string[] {
    for (const name of readdirSync(dir)) {
      const path = join(dir, name);
      if (statSync(path).isDirectory()) sources(path, out);
      else if (!/\.test\.ts$/.test(name)) out.push(path);
    }
    return out;
  }

  // One module calls it, and only while the switch is on (UpdateNotice.test.ts).
  it('is named by one module only (and by the development scenario mode)', () => {
    const named = sources(import.meta.dirname)
      .filter((file) => !file.includes('/dev/'))
      .filter((file) => readFileSync(file, 'utf8').includes('/api/v1/update/notice'));
    expect(named.map((f) => f.slice(import.meta.dirname.length + 1))).toEqual(['lib/updateNotice.svelte.ts']);
  });
});
