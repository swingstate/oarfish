// The phone navigation (D-C174): what stands in the tab bar, that nothing of the
// flat navigation gets lost, and the page "Mehr".
import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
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
