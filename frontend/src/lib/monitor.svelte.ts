// Client and shared state of the page Überwachung (ADR 0031 M5, ORB-MON-008).
// The page is a compiled core page under Erweiterungen; its data comes from
// the routes of the core, not from a plugin process. Nothing here throws; a
// failed request is an answer to show.
import { handleUnauthorized, postJSON, type SendResult } from './session';
import { fmt, msg } from './i18n';

export interface MonitorCheck {
  id: string;
  state: string;
  at?: string;
  params?: Record<string, string | number | Record<string, number>>;
}

export interface MonitorJob {
  id: string;
  on: boolean;
  every_min: number;
  choices_min: number[];
  last_run?: string;
  next_run?: string;
  checks: MonitorCheck[];
}

export interface MonitorPageData {
  schema_version: number;
  on: boolean;
  jobs: MonitorJob[];
  /** The recording of the history is switched on. */
  history?: boolean;
  /** The warning limits in force. */
  limits?: MonitorLimits;
  /** Where the history is kept; drive "" is the system drive. */
  place?: MonitorPlace;
}

export interface MonitorPlace {
  drive: string;
  folder: string;
}

export interface MonitorLimits {
  temp_relevant: number;
  temp_critical: number;
  storage_relevant: number;
  storage_critical: number;
}

export interface HistoryPoint {
  at: string;
  value: number;
}

export interface MonitorHistory {
  on: boolean;
  day: Record<string, HistoryPoint[]>;
  month: Record<string, HistoryPoint[]>;
  full_in_days: Record<string, number>;
  limits: MonitorLimits;
}

export type MonitorAnswer<T> = { ok: true; value: T } | { ok: false; code: string; retryAfter: number | null };

let page = $state<MonitorPageData | null>(null);

/** The last loaded page data; null before the first load. */
export function monitorPage(): MonitorPageData | null {
  return page;
}

/** Forgets the page data, when the session ends or the plugin is switched off. */
export function forgetMonitor(): void {
  page = null;
}

/** Loads the page data. A 401 ends the session like every other route. */
export async function loadMonitor(fetchFn: typeof fetch = fetch): Promise<MonitorAnswer<MonitorPageData>> {
  let res: Response;
  try {
    res = await fetchFn('/api/v1/monitor', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
  } catch {
    return { ok: false, code: 'network', retryAfter: null };
  }
  if (res.status === 401) {
    handleUnauthorized(res);
    return { ok: false, code: 'unauthenticated', retryAfter: null };
  }
  if (!res.ok) {
    return { ok: false, code: `http_${res.status}`, retryAfter: null };
  }
  try {
    const data = (await res.json()) as MonitorPageData;
    if (data?.schema_version !== 1 || !Array.isArray(data.jobs)) return { ok: false, code: 'invalid', retryAfter: null };
    page = data;
    return { ok: true, value: data };
  } catch {
    return { ok: false, code: 'invalid', retryAfter: null };
  }
}

/** The data of the charts; null when it cannot be had (the page works without). */
export async function loadHistory(fetchFn: typeof fetch = fetch): Promise<MonitorHistory | null> {
  try {
    const res = await fetchFn('/api/v1/monitor/history', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(20000) });
    if (!res.ok) return null;
    const data = (await res.json()) as MonitorHistory;
    return data && typeof data.on === 'boolean' && data.day && data.month && data.limits ? data : null;
  } catch {
    return null;
  }
}

/** "Jetzt prüfen": runs exactly this job now. */
export function runMonitorCheck(job: string, fetchFn: typeof fetch = fetch): Promise<SendResult> {
  return postJSON('/api/v1/monitor/check', { job }, fetchFn, 30000);
}

/** Saves the settings of the dialog; the administration mode is asked by the caller. */
export function saveMonitorSettings(jobs: { id: string; on: boolean; every_min: number }[], history?: boolean, limits?: MonitorLimits, place?: MonitorPlace, fetchFn: typeof fetch = fetch): Promise<SendResult> {
  return postJSON('/api/v1/monitor/settings', { jobs, ...(history === undefined ? {} : { history }), ...(limits === undefined ? {} : { limits }), ...(place === undefined ? {} : { place }) }, fetchFn);
}

/** The interval of a job in words, from the closed list of the job. */
export function everyText(minutes: number): string {
  if (minutes < 60) return fmt('monEveryMinutes', { n: minutes });
  if (minutes === 60) return msg('monEveryHour');
  if (minutes < 1440 && minutes % 60 === 0) return fmt('monEveryHours', { n: minutes / 60 });
  if (minutes === 1440) return msg('monEveryDay');
  if (minutes % 1440 === 0) return fmt('monEveryDays', { n: minutes / 1440 });
  return fmt('monEveryMinutes', { n: minutes });
}

/** The name of a check, from its id (a closed set of the job table). */
export function checkName(id: string): string {
  return msg(`monCheck.${id}`);
}

/** The state of a check in words; the column header anchors it to the last run. */
export function stateText(state: string): string {
  return msg(`monState.${state}`);
}
