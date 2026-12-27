// The phone navigation (D-C174): what stands in the tab bar, that nothing of the
// flat navigation gets lost, and the page "Mehr".
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import InstallHint from './components/InstallHint.svelte';
import { t } from './lib/i18n';
import { INSTALL_KEY, proposeInstall } from './lib/install.svelte';
import { moreItems, phoneTabs } from './lib/phoneNav';
import type { NavItem } from './lib/ui';
import More from './pages/More.svelte';

const item = (id: string): NavItem => ({ id, href: `#/${id}`, label: id, icon: 'home' });
const all = ['dashboard', 'hardware', 'apps', 'storage', 'backup', 'files', 'network', 'activity', 'plugins', 'settings'].map(item);
const ids = (items: NavItem[]) => items.map((i) => i.id);

afterEach(cleanup);

describe('the tab bar of a phone', () => {
  it('has Dashboard, Apps, the files and Activity', () => {
    expect(ids(phoneTabs(all))).toEqual(['dashboard', 'apps', 'files', 'activity']);
  });

  it('gives the place of Apps to the storage and that of the files to the network', () => {
    expect(ids(phoneTabs(all.filter((i) => i.id !== 'apps' && i.id !== 'files')))).toEqual(['dashboard', 'storage', 'network', 'activity']);
  });

  it('loses no page: what is not a tab is listed under "Mehr"', () => {
    expect([...ids(phoneTabs(all)), ...ids(moreItems(all))].sort()).toEqual(ids(all).sort());
  });

  it('lists the rest, the account and About on the page "Mehr"', () => {
    render(More, { items: all, username: 'anna', accountHref: '#/account' });
    const links = [...screen.getByTestId('more-page').querySelectorAll('a')].map((a) => a.getAttribute('href'));
    expect(links).toEqual(['#/account', ...moreItems(all).map((i) => i.href), '#/about']);
  });
});

describe('the proposal to install the app', () => {
  afterEach(() => {
    proposeInstall();
    vi.unstubAllGlobals();
  });

  it('names the steps on an iPhone and stays away after "Nicht jetzt"', async () => {
    vi.stubGlobal('navigator', { userAgent: 'Mozilla/5.0 (iPhone)' });
    render(InstallHint);
    expect(screen.getByTestId('install-hint').textContent).toContain(t.installIos);
    await fireEvent.click(screen.getByRole('button', { name: t.installLater }));
    expect(screen.queryByTestId('install-hint')).toBeNull();
    expect(localStorage.getItem(INSTALL_KEY)).toBe('no');
  });

  it('offers the button of the browser where there is one', async () => {
    const prompt = vi.fn(async () => undefined);
    window.dispatchEvent(Object.assign(new Event('beforeinstallprompt', { cancelable: true }), { prompt }));
    render(InstallHint);
    await fireEvent.click(screen.getByRole('button', { name: t.installNow }));
    expect(prompt).toHaveBeenCalledOnce();
  });

  it('does not show in the installed app', () => {
    vi.stubGlobal('navigator', { userAgent: 'iPhone', standalone: true });
    render(InstallHint);
    expect(screen.queryByTestId('install-hint')).toBeNull();
  });
});
