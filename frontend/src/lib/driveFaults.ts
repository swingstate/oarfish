// What is wrong with the drives, in words and with what to do (ADR 0018 A4).
// The state comes from the last look and the live data; the kernel's lines say
// since when, and stand in the log below. A line alone raises nothing for a
// drive that is gone: a stick that was pulled out is not a fault.
import { arrayName, type Drive, type DriveArray, type DriveFault, type DriveList } from './drives';
import { formatClock, formatDateTime } from './format';
import { fmt, t } from './i18n';
import type { Snapshot } from './metrics';

export interface Problem {
  id: string;
  tone: 'critical' | 'warning';
  title: string;
  text: string;
  steps: string[];
  log: DriveFault[];
  /** The array whose drive can be replaced now. */
  replace?: DriveArray;
}

const isDown = (f: DriveFault) => f.kind === 'down' || f.kind === 'lost';

/** The time alone when it was today, else with the date. */
export function faultTime(at: number, now = new Date()): string {
  const d = new Date(at * 1000);
  const text = d.toDateString() === now.toDateString() ? formatClock(d.toISOString()) : formatDateTime(d.toISOString());
  return text ?? t.unavailableValue;
}

const memberFailed = (list: DriveList, name: string) => list.drives.find((d) => d.name === name)?.state === 'failed';

/** An array none of whose copies can be read. */
function isBroken(a: DriveArray, list: DriveList, snapshot: Snapshot | null): boolean {
  return snapshot?.arrays?.find((x) => x.name === a.name)?.state === 'broken' || (!a.active && a.members.length > 0 && a.members.every((m) => memberFailed(list, m)));
}

/** The places of volumes that are mounted and cannot be read: their drive or array failed. */
export function unreadableMounts(list: DriveList, snapshot: Snapshot | null): Set<string> {
  const volumes = [...list.drives.filter((d) => d.state === 'failed').flatMap((d) => d.volumes), ...list.arrays.flatMap((a) => (a.volume && isBroken(a, list, snapshot) ? [a.volume] : []))];
  return new Set(volumes.map((v) => v.mount));
}

export function driveProblems(list: DriveList, snapshot: Snapshot): Problem[] {
  const faults = list.faults ?? [];
  const out: Problem[] = [];
  const told = new Set<string>();
  const about = (names: string[]) => faults.filter((f) => names.includes(f.device));

  for (const a of list.arrays) {
    const live = snapshot.arrays?.find((x) => x.name === a.name);
    const broken = isBroken(a, list, snapshot);
    const missing = (live?.degraded ?? a.degraded) > 0;
    const rebuilding = live?.sync === 'recover' || live?.sync === 'resync' || live?.sync === 'reshape';
    if (!broken && (!missing || rebuilding)) continue;
    const name = arrayName(a);
    // A member that left the array is named by the list only; one that is still in it by both.
    const drives = [...new Set([...a.members, ...list.drives.filter((d) => d.array === a.name).map((d) => d.name)])];
    const log = about([a.name, ...drives]);
    drives.forEach((d) => told.add(d));
    const silent = drives.filter((d) => faults.some((f) => f.device === d && isDown(f)));
    const first = log.find((f) => isDown(f) && silent.includes(f.device));
    const since = first ? faultTime(first.at) : '';
    if (broken) {
      out.push({
        id: a.name,
        tone: 'critical',
        title: fmt('drvBrokenTitle', { name }),
        text: silent.length > 1 ? fmt('drvBrokenSilent', { drives: silent.join(', '), time: since }) : t.drvBrokenText,
        steps: [t.drvStepKeep, t.drvStepPower, t.drvStepPlug, t.drvStepStart],
        log,
      });
    } else {
      out.push({
        id: a.name,
        tone: 'critical',
        title: fmt('drvMissingTitle', { name }),
        text: [silent.length > 0 ? fmt('drvSilent', { drive: silent.join(', '), time: since }) : '', t.drvMissingText].filter(Boolean).join(' '),
        steps: [t.drvStepBackup, t.drvStepPower, t.drvStepPlug, t.drvStepReplace],
        log,
        ...(a.managed && a.active ? { replace: a } : {}),
      });
    }
  }

  for (const d of list.drives) {
    if (told.has(d.name)) continue;
    const log = about([d.name]);
    const p = driveProblem(d, log);
    if (p) out.push(p);
  }
  return out;
}

function driveProblem(d: Drive, log: DriveFault[]): Problem | null {
  const down = log.find(isDown);
  const base = { id: d.name, log };
  if (down && d.state === 'failed')
    return { ...base, tone: 'critical', title: fmt('drvSilentTitle', { drive: d.name }), text: fmt('drvSilent', { drive: d.name, time: faultTime(down.at) }), steps: [t.drvStepPower, t.drvStepPlug, t.drvStepStart] };
  if (down) return { ...base, tone: 'warning', title: fmt('drvAwayTitle', { drive: d.name }), text: fmt('drvAwayText', { time: faultTime(down.at) }), steps: [t.drvStepBackup, t.drvStepCheckPlug] };
  // An empty card reader refuses every access; it has no medium that could fail.
  const io = log.find((f) => f.kind === 'io');
  if (io && d.state !== 'failed') return { ...base, tone: 'warning', title: fmt('drvIoTitle', { drive: d.name }), text: fmt('drvIoText', { time: faultTime(io.at) }), steps: [t.drvStepBackup, t.drvStepCheckPlug, t.drvStepReplaceIfAgain] };
  return null;
}

// ---- folded and closed alerts ----------------------------------------------
// How a person left an alert, kept in this browser. It belongs to this very
// failure: a later one of the same drive is shown in full again.

export type View = 'open' | 'folded' | 'closed';
const viewsKey = 'oarfish.driveAlerts';

const failureOf = (p: Problem): string => [p.id, p.title, p.log[0]?.at ?? ''].join('|');

export function readViews(): Record<string, View> {
  try {
    const v = JSON.parse(localStorage.getItem(viewsKey) ?? '{}') as unknown;
    if (typeof v !== 'object' || v === null) return {};
    return Object.fromEntries(Object.entries(v).filter((e): e is [string, View] => e[1] === 'folded' || e[1] === 'closed'));
  } catch {
    return {};
  }
}

export const viewOf = (views: Record<string, View>, p: Problem): View => views[failureOf(p)] ?? 'open';

/** The views after one change; those of failures that are over are dropped. */
export function withView(views: Record<string, View>, problems: Problem[], p: Problem, view: View): Record<string, View> {
  const next: Record<string, View> = {};
  for (const x of problems) {
    const v = x.id === p.id ? view : viewOf(views, x);
    if (v !== 'open') next[failureOf(x)] = v;
  }
  return next;
}

export function saveViews(views: Record<string, View>): void {
  try {
    if (Object.keys(views).length === 0) localStorage.removeItem(viewsKey);
    else localStorage.setItem(viewsKey, JSON.stringify(views));
  } catch {
    // Not kept: the alert is open again on the next visit.
  }
}

/** The lines as they are shown and copied. */
export const logText = (log: DriveFault[]): string => log.map((f) => `${faultTime(f.at)}  ${f.text}`).join('\n');
