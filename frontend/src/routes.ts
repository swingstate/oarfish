// The pages of the app. This list is the only place that knows them: the
// navigation, the router and the page title are all built from it. A new page
// adds one entry here (docs/UI.md, "Add a page").
import type { Component } from 'svelte';
import type { IconName } from './lib/icons';
import type { deUi } from './lib/locales/de';
import { activityHash, activityTabs } from './lib/activityTab';
import { NETWORK_SETTINGS_HASH } from './lib/networkArea';
import { SETTINGS_UPDATE_HASH } from './lib/settingsArea';
import Account from './pages/Account.svelte';
import About from './pages/About.svelte';
import Activity from './pages/Activity.svelte';
import Device from './pages/Device.svelte';
import Dashboard from './pages/Dashboard.svelte';
import Files from './pages/Files.svelte';
import More from './pages/More.svelte';
import Network from './pages/Network.svelte';
import Plugins from './pages/Plugins.svelte';
import Settings from './pages/Settings.svelte';
import Storage from './pages/Storage.svelte';

export interface Route {
  /** Stable id, used for the current entry. */
  id: string;
  /** The address fragment, for example `#/hardware`. The first route is also the fallback. */
  path: string;
  /** Key of the label in the UI texts; it is the navigation text and the page title. */
  labelKey: keyof typeof deUi;
  icon: IconName;
  component: Component<any>;
  /** False for a page reached from somewhere else than the navigation (the account page from the user menu, the about page from the version line). */
  nav?: boolean;
}

export const routes: readonly Route[] = [
  { id: 'dashboard', path: '#/', labelKey: 'navDashboard', icon: 'home', component: Dashboard },
  { id: 'hardware', path: '#/hardware', labelKey: 'navHardware', icon: 'device', component: Device },
  { id: 'storage', path: '#/storage', labelKey: 'navStorage', icon: 'drive', component: Storage },
  // Only while the hardware can read files (ADR 0017 F-10): App.svelte leaves it out otherwise.
  { id: 'files', path: '#/files', labelKey: 'navFiles', icon: 'folder', component: Files },
  { id: 'network', path: '#/network', labelKey: 'navNetwork', icon: 'network', component: Network },
  { id: 'activity', path: '#/activity', labelKey: 'navActivity', icon: 'activity', component: Activity },
  // Only while a plugin fits this device (specification 7.2): App.svelte leaves it out of the navigation otherwise.
  { id: 'plugins', path: '#/plugins', labelKey: 'navPlugins', icon: 'puzzle', component: Plugins },
  { id: 'settings', path: '#/settings', labelKey: 'navSettings', icon: 'settings', component: Settings },
  { id: 'about', path: '#/about', labelKey: 'navAbout', icon: 'settings', component: About, nav: false },
  // The rest of the navigation on a phone (D-C174); the tab bar leads here.
  { id: 'more', path: '#/more', labelKey: 'navMore', icon: 'more', component: More, nav: false },
  { id: 'account', path: '#/account', labelKey: 'navAccount', icon: 'user', component: Account, nav: false },
];

/** The route for an address fragment. The update area belongs to Einstellungen; an empty or unknown fragment shows the first route. */
export function routeFromHash(hash: string, list: readonly Route[] = routes): Route {
  return list.find((r) => r.path === hash) ?? (hash === NETWORK_SETTINGS_HASH ? list.find((r) => r.id === 'network') : undefined) ?? (hash === SETTINGS_UPDATE_HASH ? list.find((r) => r.id === 'settings') : undefined) ?? (activityTabs.some((id) => activityHash[id] === hash) ? list.find((r) => r.id === 'activity') : undefined) ?? list[0]!;
}
