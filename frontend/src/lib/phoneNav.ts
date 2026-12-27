// The navigation of a phone: four places in the tab bar and "Mehr" for the rest.
// Nothing of the flat navigation (D-C135) gets lost: what is not a tab is listed
// on the page "Mehr".
import type { NavItem } from './ui';

export const MORE_ID = 'more';
export const MORE_HREF = '#/more';

/** The four entries of the tab bar. Without Apps the storage takes its place, without Dateien the network. */
export function phoneTabs(items: NavItem[]): NavItem[] {
  const pick = (...ids: string[]) => ids.map((id) => items.find((i) => i.id === id)).find((i) => i !== undefined);
  return [pick('dashboard'), pick('apps', 'storage'), pick('files', 'network'), pick('activity')].filter((i) => i !== undefined);
}

export function moreItems(items: NavItem[]): NavItem[] {
  const tabs = new Set(phoneTabs(items).map((i) => i.id));
  return items.filter((i) => !tabs.has(i.id));
}
