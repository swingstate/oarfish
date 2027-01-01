// The tabs of the page Aktivität: all are the one route "activity", each with
// its own address.

export const activityTabs = ['journal', 'services', 'processes', 'changes', 'monitoring'] as const;
export type ActivityTab = (typeof activityTabs)[number];

export const activityHash: Record<ActivityTab, string> = {
  services: '#/activity',
  journal: '#/activity/journal',
  processes: '#/activity/processes',
  changes: '#/activity/changes',
  monitoring: '#/activity/monitoring',
};

/** The tab an address fragment asks for; anything else is the services. */
export function activityTab(hash: string): ActivityTab {
  return activityTabs.find((id) => activityHash[id] === hash) ?? 'services';
}
