// The journal view (POST /api/v1/journal, ADR 0027). The entries arrive masked;
// their texts are untrusted and are only ever shown as text. Never throws.
import { postJSON } from './session';

export const journalWindows = ['15m', '1h', 'boot'] as const;
export type JournalWindow = (typeof journalWindows)[number];
export const journalPriorities = ['all', 'notice', 'warning', 'error'] as const;
export type JournalPriority = (typeof journalPriorities)[number];

export interface JournalQuery {
  since: JournalWindow;
  priority: JournalPriority;
  /** Empty, "kernel" or a unit name. */
  unit: string;
  search: string;
  /** Where the page before ended; empty for the newest. */
  before: string;
}

export interface JournalEntry {
  /** Milliseconds. */
  time: number;
  /** 0 (emergency) to 7 (debug). */
  priority: number;
  unit: string;
  pid?: number;
  message: string;
  masked?: boolean;
}

export type JournalAnswer = { ok: true; entries: JournalEntry[]; next: string } | { ok: false; code: string };

function isEntry(v: unknown): v is JournalEntry {
  const e = v as Partial<JournalEntry> | null;
  return typeof e === 'object' && e !== null && typeof e.time === 'number' && typeof e.priority === 'number' && typeof e.unit === 'string' && typeof e.message === 'string';
}

export async function fetchJournal(query: JournalQuery, fetchFn: typeof fetch = fetch): Promise<JournalAnswer> {
  const r = await postJSON('/api/v1/journal', query, fetchFn, 30000);
  if (!r.ok) return { ok: false, code: r.code };
  const body = r.body as { entries?: unknown; next?: unknown } | null;
  if (!body || !Array.isArray(body.entries) || !body.entries.every(isEntry)) return { ok: false, code: 'unknown' };
  return { ok: true, entries: body.entries, next: typeof body.next === 'string' ? body.next : '' };
}
