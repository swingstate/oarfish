// The page Einstellungen (SET1; docs/UI.md, "Settings page"): every state and
// refusal of the settings API, the countdown, the notice of a change that was
// taken back, language, the switch of the update notice, About.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import Settings from './Settings.svelte';
import { adminAnswered, adminAsked } from '../lib/admin.svelte';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { textOf } from '../lib/harness.fake';
import { de, en, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';
import { colonHex, lanUrl, type SettingsView } from '../lib/settings';
import { aboutBuild, certHex, keyHex, lanOff, lanOn, lanOnFromLan, rolledBack, tailnetOff, tailnetOn, waiting, withName } from '../lib/settings.fixtures';
import { clearUpdateNotice, noticeVersion } from '../lib/updateNotice.svelte';

type Reply = SettingsView | { status: number; code: string } | 'network';

let current: SettingsView;
let sent: { method: string; url: string; body: unknown }[];
let replies: Reply[];
let reads: number;

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

function serve(state: SettingsView, ...next: Reply[]): void {
  current = state;
  replies = next;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET';
      if (url === '/api/v1/about') return json(aboutBuild);
      if (url === '/api/v1/update/notice') return json({ schema_version: 1, installed_version: 'v0.0.0', available: { version: 'v9.9.9', channel: 'stable' } });
      // The cards Dateien and Admin-Modus have their own tests.
      if (url.endsWith('/api/v1/files/settings') || url === '/api/v1/account') return json({}, 503);
      if (method === 'GET') {
        reads++;
        return json(current);
      }
      sent.push({ method, url, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      const r = replies.shift() ?? current;
      if (r === 'network') throw new TypeError('offline');
      if ('status' in r) return json({ error: { code: r.code } }, r.status);
      current = r;
      return json(r);
    }),
  );
}

async function open(state: SettingsView, ...next: Reply[]): Promise<void> {
  serve(state, ...next);
  render(Settings);
  if (location.hash === '#/settings/update') await screen.findByRole('switch', { name: t.setNoticeSwitch });
  else await screen.findByTestId('settings-page');
  await waitFor(() => expect(screen.queryByText(t.setLoading)).toBeNull());
}

const button = (name: string) => screen.getByRole('button', { name });
const press = (name: string) => fireEvent.click(button(name));
const message = async () => (await screen.findByTestId('lan-message')).textContent?.trim();

beforeEach(() => {
  sent = [];
  reads = 0;
  adoptAdmin({ open: true, remaining_seconds: 900 });
});

afterEach(() => {
  cleanup();
  clearAdmin();
  clearUpdateNotice();
  setLang('de');
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('settings page: language, update notice, About', () => {
  afterEach(() => {
    location.hash = '';
  });

  const box = () => screen.getByRole('switch', { name: t.setNoticeSwitch }) as HTMLInputElement;

  it('has the language switch, and the page follows it', async () => {
    await open(lanOn);
    await fireEvent.click(button('English'));
    expect(screen.getByRole('heading', { level: 1, name: en.settingsTitle })).toBeTruthy();
    expect(screen.getByRole('region', { name: en.themeHeading })).toBeTruthy();
  });

  it('switches the update notice off and on without the administration mode', async () => {
    location.hash = '#/settings/update';
    clearAdmin();
    await open(lanOff, { ...lanOff, update_notice: 'off' }, lanOff);
    expect(box().checked).toBe(true);
    await fireEvent.click(box());
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]?.body).toEqual({ op: 'set_update_notice', update_notice: 'off' });
    expect(adminAsked()).toBe(false);
    await waitFor(() => expect(box().checked).toBe(false));
    await fireEvent.click(box());
    await waitFor(() => expect(noticeVersion()).toBe('v9.9.9'));
    expect(sent[1]?.body).toEqual({ op: 'set_update_notice', update_notice: 'on' });
  });

  it('a refused switch goes back and says why', async () => {
    location.hash = '#/settings/update';
    await open(lanOff, { status: 500, code: 'io_error' });
    await fireEvent.click(box());
    await screen.findByText(de.setErrStorage);
    expect(box().checked).toBe(true);
  });

  it('About shows version, commit and the release key id', async () => {
    await open(lanOff);
    await waitFor(() => expect(textOf('about-keys')).toBe('0123456789ABCDEF'));
    expect(screen.getByText(aboutBuild.version)).toBeTruthy();
    expect(screen.getByText(aboutBuild.commit)).toBeTruthy();
  });

  it('has one h1, a named region per card and native, named controls', async () => {
    await open(lanOn);
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    for (const name of [de.themeHeading, de.setAboutHeading]) {
      expect(screen.getByRole('region', { name })).toBeTruthy();
    }
    for (const control of document.querySelectorAll('button, input')) {
      expect(control.getAttribute('tabindex')).toBeNull();
    }
  });
});

describe('areas of the page (D-C135)', () => {
  afterEach(() => {
    location.hash = '';
  });

  it('has the general area at #/settings and no update area content', async () => {
    location.hash = '#/settings';
    await open(lanOff);
    const nav = screen.getByRole('list', { name: t.setAreasLabel });
    expect(within(nav).getByRole('link', { name: t.setAreaGeneral }).getAttribute('aria-current')).toBe('page');
    expect(within(nav).getByRole('link', { name: t.setAreaUpdate }).getAttribute('href')).toBe('#/settings/update');
    expect(within(nav).getByRole('link', { name: t.setAreaUpdate }).getAttribute('aria-current')).toBeNull();
    expect(screen.getByTestId('settings-page')).toBeTruthy();
    expect(screen.queryByTestId('update')).toBeNull();
  });

  it('shows the update controls, under the one heading of the page, at #/settings/update, and follows the address', async () => {
    location.hash = '#/settings/update';
    await open(lanOff);
    expect(screen.getByTestId('update')).toBeTruthy();
    expect(screen.queryByTestId('settings-page')).toBeNull();
    expect(screen.getAllByRole('heading', { level: 1 }).map((h) => h.textContent)).toEqual([t.settingsTitle]);
    expect(screen.getByRole('link', { name: t.setAreaUpdate }).getAttribute('aria-current')).toBe('page');

    location.hash = '#/settings';
    window.dispatchEvent(new HashChangeEvent('hashchange'));
    expect(await screen.findByTestId('settings-page')).toBeTruthy();
    expect(screen.queryByTestId('update')).toBeNull();
    expect(screen.getByRole('link', { name: t.setAreaGeneral }).getAttribute('aria-current')).toBe('page');
  });
});

