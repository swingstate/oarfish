// Client and texts of the managed part of the page Speicher (ADR 0018 ST-4,
// ST-8; ST2). The page names a drive, a volume or an array by the id of the last
// look; the root side decides again. Models, labels and mount points come from
// the hardware and are text, never markup. Nothing here throws.
import { waitText } from './authErrors';
import { formatBytes, formatPercent, formatDateTime } from './format';
import { fmt, has, msg, t } from './i18n';
import type { ArrayState, Snapshot, Storage } from './metrics';
import { handleUnauthorized, postJSON } from './session';
import type { KeyValueItem, MeterLevel, Tone } from './ui';
import { capacityLevel } from './storage';

export interface Volume {
  id: string;
  name: string;
  fs: string;
  label: string;
  size: number;
  /** Empty when it is not mounted. */
  mount: string;
  read_only: boolean;
  /** Oarfish mounted it and may unmount it. */
  managed: boolean;
}

export interface Drive {
  id: string;
  name: string;
  kind: string;
  model: string;
  size: number;
  removable: boolean;
  link: string;
  state: string;
  reason: string;
  content: string[];
  array: string;
  volumes: Volume[];
}

export interface DriveArray {
  id: string;
  name: string;
  label: string;
  level: string;
  size: number;
  active: boolean;
  slots: number;
  degraded: number;
  system: boolean;
  members: string[];
  volume: Volume | null;
  managed: boolean;
  /** How the last data check since the start of the system ended. */
  check?: ArrayCheck;
}

export interface ArrayCheck {
  /** Seconds since 1970. */
  at: number;
  done: boolean;
  /** Sectors in which the copies differed. */
  errors: number;
}

/** One line of the kernel about a failing drive since the start of the system. */
export interface DriveFault {
  /** Seconds since 1970. */
  at: number;
  kind: string;
  /** A drive or an array. */
  device: string;
  text: string;
}

export interface DriveList {
  drives: Drive[];
  more: number;
  arrays: DriveArray[];
  formats: string[];
  raid: string;
  smart: string;
  owner: boolean;
  /** Oldest first; an older root side sends none. */
  faults?: DriveFault[];
}

export interface Health {
  name: string;
  warning: boolean;
  life_percent: number | null;
  celsius: number | null;
  spare_percent: number | null;
  written_bytes: number | null;
  hours: number | null;
  starts: number | null;
  unsafe: number | null;
  media_errors: number | null;
}

export interface Operation {
  name: string;
  done: boolean;
  phase: string;
  step: number;
  steps: number;
  result?: string;
}

export interface Overview {
  /** Why storage cannot be managed here; empty when it can, and then list is there. */
  reason: string;
  list: DriveList | null;
  /** The id of the change that runs, or empty. */
  operation: string;
}

export interface Change {
  action: 'mount' | 'unmount' | 'format' | 'array_create' | 'array_add' | 'array_remove' | 'array_format' | 'array_check' | 'array_check_stop' | 'tool_install';
  id?: string;
  drives?: string[];
  name?: string;
  fs?: string;
  level?: 'raid1';
  tool?: 'raid' | 'smart' | 'smb' | 'nfs';
  erase?: boolean;
}

export type Answer<T> = { ok: true; value: T } | { ok: false; code: string; retryAfter: number | null };

// ---- requests -----------------------------------------------------------

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const str = (...v: unknown[]) => v.every((x) => typeof x === 'string');
const num = (...v: unknown[]) => v.every((x) => typeof x === 'number' && Number.isFinite(x));
const bool = (...v: unknown[]) => v.every((x) => typeof x === 'boolean');
const texts = (v: unknown) => Array.isArray(v) && str(...v);
const shape = { ok: false, code: 'shape', retryAfter: null } as const;

const isVolume = (v: unknown): v is Volume => isObj(v) && str(v.id, v.name, v.fs, v.label, v.mount) && num(v.size) && bool(v.read_only, v.managed);
const isDrive = (v: unknown): v is Drive =>
  isObj(v) && str(v.id, v.name, v.kind, v.model, v.link, v.state, v.reason, v.array) && num(v.size) && bool(v.removable) && texts(v.content) && Array.isArray(v.volumes) && v.volumes.every(isVolume);
const isArray = (v: unknown): v is DriveArray =>
  isObj(v) && str(v.id, v.name, v.label, v.level) && num(v.size, v.slots, v.degraded) && bool(v.active, v.system, v.managed) && texts(v.members) && (v.volume === null || isVolume(v.volume)) && (v.check === undefined || (isObj(v.check) && num(v.check.at, v.check.errors) && bool(v.check.done)));
const isList = (v: unknown): v is DriveList =>
  isObj(v) && Array.isArray(v.drives) && v.drives.every(isDrive) && Array.isArray(v.arrays) && v.arrays.every(isArray) && texts(v.formats) && num(v.more) && str(v.raid, v.smart) && bool(v.owner) && (v.faults === undefined || (Array.isArray(v.faults) && v.faults.every((f) => isObj(f) && num(f.at) && str(f.kind, f.device, f.text))));
const healthNumbers = ['life_percent', 'celsius', 'spare_percent', 'written_bytes', 'hours', 'starts', 'unsafe', 'media_errors'] as const;
const isHealth = (v: unknown): v is Health => isObj(v) && str(v.name) && bool(v.warning) && healthNumbers.every((k) => v[k] === null || num(v[k]));
const isOperation = (v: unknown): v is Operation => isObj(v) && str(v.name, v.phase) && bool(v.done) && num(v.step, v.steps) && (v.result === undefined || str(v.result));

async function getJSON(url: string, fetchFn: typeof fetch): Promise<Answer<unknown>> {
  try {
    const res = await fetchFn(url, { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(35000) });
    if (await handleUnauthorized(res)) return { ok: false, code: 'unauthenticated', retryAfter: null };
    const body = (await res.json()) as unknown;
    if (res.ok) return { ok: true, value: body };
    const e = isObj(body) && isObj(body.error) ? body.error : {};
    return { ok: false, code: typeof e.code === 'string' ? e.code : 'unknown', retryAfter: typeof e.retry_after_seconds === 'number' ? e.retry_after_seconds : null };
  } catch {
    return { ok: false, code: 'network', retryAfter: null };
  }
}

export async function fetchOverview(fetchFn: typeof fetch = fetch): Promise<Answer<Overview>> {
  const r = await getJSON('/api/v1/storage', fetchFn);
  if (!r.ok) return r;
  const b = r.value;
  if (!isObj(b) || !str(b.reason, b.operation) || !(b.storage === null || isList(b.storage)) || (b.reason === '') !== (b.storage !== null)) return shape;
  return { ok: true, value: { reason: b.reason as string, list: b.storage, operation: b.operation as string } };
}

/** What the drives say about themselves; fresh asks them again (the button "Neu laden"). */
export async function fetchHealth(fresh: boolean, fetchFn: typeof fetch = fetch): Promise<Answer<Health[]>> {
  const r = await getJSON('/api/v1/storage/health' + (fresh ? '?fresh=1' : ''), fetchFn);
  if (!r.ok) return r;
  const d = isObj(r.value) ? r.value.drives : null;
  return Array.isArray(d) && d.every(isHealth) ? { ok: true, value: d } : shape;
}

/** Starts a change and answers with the id of its operation. */
export async function startChange(c: Change, fetchFn: typeof fetch = fetch): Promise<Answer<string>> {
  const r = await postJSON('/api/v1/storage/action', c, fetchFn, 35000);
  if (!r.ok) return r;
  const id = isObj(r.body) ? r.body.operation : null;
  return typeof id === 'string' && id !== '' ? { ok: true, value: id } : shape;
}

export async function fetchOperation(id: string, fetchFn: typeof fetch = fetch): Promise<Answer<Operation>> {
  const r = await getJSON('/api/v1/storage/operation?operation=' + encodeURIComponent(id), fetchFn);
  if (!r.ok) return r;
  const o = isObj(r.value) ? r.value.operation : null;
  return isOperation(o) ? { ok: true, value: o } : shape;
}

// ---- where a drive stands -------------------------------------------------

export type Place = 'system' | 'active' | 'free' | 'off';

/** The card of a drive. Members of an array stand below the array. */
export function placeOfDrive(d: Drive): Place {
  switch (d.state) {
    case 'system':
      return 'system';
    case 'array':
    case 'mounted':
      return 'active';
    case 'empty':
    case 'available':
    case 'other':
      return 'free';
    case 'busy':
      return d.reason === 'mounted' ? 'active' : 'off';
  }
  return 'off';
}

/** The drives a mirror or a replacement can take. */
export const usable = (l: DriveList): Drive[] => l.drives.filter((d) => placeOfDrive(d) === 'free');

export const arrayName = (a: DriveArray): string => a.volume?.label || a.label || a.name;

export interface Use {
  used: number;
  free: number;
  total: number;
  percent: number;
  level: MeterLevel;
}

function useOf(list: Storage[]): Use | null {
  const total = list.reduce((n, s) => n + s.total_bytes, 0);
  if (total <= 0) return null;
  const used = list.reduce((n, s) => n + s.used_bytes, 0);
  const free = list.reduce((n, s) => n + s.available_bytes, 0);
  // One file system: the share the alerts use; it leaves out what is kept for root.
  const percent = list.length === 1 ? list[0]!.used_percent : (used / total) * 100;
  const worst = Math.max(...list.map((s) => s.used_percent));
  const level = capacityLevel(worst);
  return { used, free, total, percent, level };
}

/** The use of a drive or an array from the live data, null when nothing of it is mounted. */
export const useOfDisk = (name: string, s: Snapshot | null): Use | null => useOf((s?.storage ?? []).filter((x) => x.disk === name));

export const liveArray = (name: string, s: Snapshot | null): ArrayState | null => s?.arrays?.find((a) => a.name === name) ?? null;

// ---- texts ---------------------------------------------------------------

const word = (prefix: string, value: string): string => (has(`${prefix}.${value}`) ? msg(`${prefix}.${value}`) : t.unknownValue);

export const kindText = (d: Drive): string => word('drvKind', d.kind);
export const fsText = (fs: string): string => (has(`drvFs.${fs}`) ? msg(`drvFs.${fs}`) : fs);
export const levelText = (level: string): string => (/^raid\d+$/.test(level) ? `RAID ${level.slice(4)}` : level);

/** The state of a drive as one word. */
export function driveState(d: Drive, arrays: DriveArray[]): { text: string; tone: Tone } {
  if (d.state === 'array') {
    const a = arrays.find((x) => x.name === d.array);
    return { text: a ? fmt('drvInArray', { name: arrayName(a) }) : t['drvState.array'], tone: 'success' };
  }
  const tone: Tone = d.state === 'system' ? 'information' : d.state === 'mounted' ? 'success' : d.state === 'failed' ? 'critical' : 'neutral';
  return { text: d.state === 'busy' && d.reason === 'mounted' ? t['drvState.mounted'] : word('drvState', d.state), tone };
}

/** The state of an array, from the live data where it has them. */
export function arrayState(a: DriveArray, live: ArrayState | null): { text: string; tone: Tone; percent: number | null } {
  const sync = live?.sync ?? '';
  const percent = live?.sync_percent ?? null;
  if (sync === 'recover' || sync === 'resync' || sync === 'reshape') {
    const key = sync === 'recover' ? 'drvArrayRebuild' : 'drvArraySync';
    return { text: percent === null ? msg(key) : `${msg(key)} ${formatPercent(percent)}`, tone: sync === 'recover' ? 'warning' : 'information', percent };
  }
  if (sync === 'check') return { text: percent === null ? t.drvArrayCheck : `${t.drvArrayCheck} ${formatPercent(percent)}`, tone: 'information', percent };
  if (live?.state === 'broken') return { text: t.drvArrayBroken, tone: 'critical', percent: null };
  if (!a.active) return { text: t.drvArrayOff, tone: 'warning', percent: null };
  if ((live?.degraded ?? a.degraded) > 0) return { text: t.drvArrayDegraded, tone: 'critical', percent: null };
  return { text: t.drvArrayOk, tone: 'success', percent: null };
}

/** When the array was last checked and what was found, in one line. */
export function checkText(a: DriveArray): string {
  const c = a.check;
  if (!c) return t.drvCheckNone;
  const date = formatDateTime(new Date(c.at * 1000).toISOString()) ?? t.unavailableValue;
  if (!c.done) return fmt('drvCheckStopped', { date });
  return c.errors === 0 ? fmt('drvCheckClean', { date }) : fmt('drvCheckFound', { date, count: c.errors });
}

export function smartText(h: Health | undefined): string | null {
  if (!h) return null;
  if (h.warning) return t.drvSmartWarning;
  return h.life_percent === null ? t.drvSmartOk : `SMART ${formatPercent(h.life_percent)}`.replace(/ /g, '\u00a0');
}

/** What is on a drive that is not in use, in few words: "exFAT · „FOTOS“". */
export function contentText(d: Drive): string {
  if (d.volumes.length > 0) return d.volumes.map((v) => [fsText(v.fs), v.label ? fmt('drvQuoted', { label: v.label }) : ''].filter(Boolean).join(' · ')).join(', ');
  return d.content.map((c) => (has(`drvContent.${c}`) ? msg(`drvContent.${c}`) : fsText(c))).join(', ');
}

/** A size without a decimal from 10 on: the size of a drive is not read to a tenth. */
export const sizeText = (bytes: number): string => (formatBytes(bytes) ?? t.unavailableValue).replace(/^(\d{2,}),\d/, '$1');
const celsius = (v: number | null) => (v === null ? null : `${Math.round(v)} °C`);

/** The line below the name of a drive. */
export function driveLine(d: Drive, h: Health | undefined): string {
  const place = placeOfDrive(d);
  return [
    place === 'off' ? word('drvReason', d.reason) : null,
    kindText(d),
    d.size > 0 ? sizeText(d.size) : null,
    place === 'free' ? contentText(d) : null,
    h ? celsius(h.celsius) : null,
    smartText(h),
  ]
    .filter(Boolean)
    .join(' · ');
}

export function detailItems(d: Drive, h: Health | undefined): KeyValueItem[] {
  const count = (v: number | null | undefined) => (v === null || v === undefined ? null : new Intl.NumberFormat('de-DE').format(v));
  const items: KeyValueItem[] = [
    { label: t.drvModel, value: d.model || null, truncate: true },
    { label: t.drvKindLabel, value: [kindText(d), d.link].filter(Boolean).join(' · ') },
    { label: t.drvSize, value: sizeText(d.size), mono: true },
    { label: t.drvContentLabel, value: contentText(d) || t.drvNothing },
    ...d.volumes.filter((v) => v.mount).map((v) => ({ label: t.drvMountPoint, value: v.mount, mono: true, note: v.read_only ? t.drvReadOnly : null })),
  ];
  if (!h) return items;
  // Only what the drive reported (ORB-STO-006).
  const values: [string, string | null][] = [
    ['SMART', h.warning ? t.drvSmartWarning : h.life_percent === null ? t.drvSmartOk : formatPercent(h.life_percent)],
    [t.drvTemperature, celsius(h.celsius)],
    [t.drvSpare, formatPercent(h.spare_percent)],
    [t.drvWritten, formatBytes(h.written_bytes)],
    [t.drvHours, count(h.hours)],
    [t.drvStarts, count(h.starts)],
    [t.drvUnsafe, count(h.unsafe)],
    [t.drvMediaErrors, count(h.media_errors)],
  ];
  return [...items, ...values.filter(([, v]) => v !== null).map(([label, value]) => ({ label, value, mono: true }))];
}

/** The sentence for the code of a refusal or of an end; the server's own message is never shown. */
export function drivesErrorText(code: string, retryAfter: number | null = null): string {
  if (code === 'rate_limited') return waitText(retryAfter);
  if (code === 'network') return t.errorNetwork;
  return has(`drvErr.${code}`) ? msg(`drvErr.${code}`) : t.errorGeneric;
}

// ---- the fields of the dialogs ---------------------------------------------

export const validName = (s: string): boolean => /^[a-z][a-z0-9]{0,10}$/.test(s);

/** A free name for a volume: its label in the allowed form, else "daten", with a number when it is taken. */
export function proposeName(label: string, l: DriveList): string {
  const plain = label
    .toLowerCase()
    .replace(/ä/g, 'ae')
    .replace(/ö/g, 'oe')
    .replace(/ü/g, 'ue')
    .replace(/ß/g, 'ss')
    .replace(/[^a-z0-9]/g, '')
    .replace(/^[0-9]+/, '');
  const base = (plain || t.drvNameDefault).slice(0, 11);
  const mounts = [...l.drives.flatMap((d) => d.volumes), ...l.arrays.flatMap((a) => (a.volume ? [a.volume] : []))].map((v) => v.mount);
  let name = base;
  for (let n = 2; mounts.includes('/mnt/' + name) && n < 100; n++) name = base.slice(0, 11 - String(n).length) + n;
  return name;
}

/** The file systems offered, the default first (ST-5): exFAT for a removable drive, ext4 else; no exFAT on an array. */
export function fsChoices(formats: string[], d: Drive | null): string[] {
  const first = d && (d.removable || d.kind === 'usb' || d.kind === 'sd') ? 'exfat' : 'ext4';
  return formats.filter((f) => d !== null || f !== 'exfat').toSorted((a, b) => Number(b === first) - Number(a === first));
}
