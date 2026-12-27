import { postJSON } from './session';

// "Nach App-Updates suchen" (ADR 0023 A3): the service downloads the signed app
// list and the root side verifies it. 'current' also covers a download that is
// older than the list in use: there is nothing newer.
export type AppListResult = 'current' | 'missing' | 'refused' | 'later' | 'unavailable';

const results: Record<string, AppListResult> = {
  app_list_old: 'current',
  app_list_missing: 'missing',
  app_list_invalid: 'refused',
  app_list_signature: 'refused',
  app_list_conflict: 'refused',
  busy: 'later',
  rate_limited: 'later',
};

export async function checkAppList(fetchFn: typeof fetch = fetch): Promise<AppListResult> {
  const r = await postJSON('/api/v1/apps/check', {}, fetchFn);
  return r.ok ? 'current' : (results[r.code] ?? 'unavailable');
}
