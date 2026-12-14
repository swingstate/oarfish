// The pages of the app. This list is the only place that knows them: the
// navigation, the router and the page title are all built from it. A new page
// adds one entry here (docs/UI.md, "Add a page").
import type { Component } from 'svelte';
import type { IconName } from './lib/icons';
import type { NavGroup } from './lib/ui';
import type { deUi } from './lib/locales/de';
import Account from './pages/Account.svelte';
import Activity from './pages/Activity.svelte';
import Device from './pages/Device.svelte';
import Dashboard from './pages/Dashboard.svelte';
import Network from './pages/Network.svelte';
import Plugins from './pages/Plugins.svelte';
import Settings from './pages/Settings.svelte';
import Storage from './pages/Storage.svelte';
import Update from './pages/Update.svelte';

export interface Route {
  /** Stable id, used for the current entry. */
  id: string;
  /** The address fragment, for example `#/device`. The first route is also the fallback. */
  path: string;
  /** Key of the label in the UI texts; it is the navigation text and the page title. */
  labelKey: keyof typeof deUi;
  icon: IconName;
  /** The navigation group of specification 7.2; none for the entries at the top. */
  group?: NavGroup;
  component: Component;
  /** False for a page reached from somewhere else than the navigation (the account page, from the user menu). */
  nav?: boolean;
}

export const routes: readonly Route[] = [
  { id: 'dashboard', path: '#/', labelKey: 'navDashboard', icon: 'home', component: Dashboard },
  { id: 'device', path: '#/device', labelKey: 'navDevice', icon: 'device', component: Device },
  { id: 'storage', path: '#/storage', labelKey: 'navStorage', icon: 'drive', group: 'workload', component: Storage },
  { id: 'network', path: '#/network', labelKey: 'navNetwork', icon: 'network', group: 'system', component: Network },
  { id: 'activity', path: '#/activity', labelKey: 'navActivity', icon: 'activity', group: 'system', component: Activity },
  { id: 'update', path: '#/update', labelKey: 'navUpdate', icon: 'update', group: 'system', component: Update },
  // Only while a plugin fits this device (specification 7.2): App.svelte leaves it out of the navigation otherwise.
  { id: 'plugins', path: '#/plugins', labelKey: 'navPlugins', icon: 'puzzle', group: 'system', component: Plugins },
  { id: 'settings', path: '#/settings', labelKey: 'navSettings', icon: 'settings', group: 'system', component: Settings },
  { id: 'account', path: '#/account', labelKey: 'navAccount', icon: 'user', component: Account, nav: false },
];

/** The route for an address fragment. An empty or unknown fragment shows the first route. */
export function routeFromHash(hash: string, list: readonly Route[] = routes): Route {
  return list.find((r) => r.path === hash) ?? list[0]!;
}
