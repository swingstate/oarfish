// Client for GET /api/v1/metrics and the shapes of the metrics event stream
// (docs/DASHBOARD.md). Everything that arrives is checked before it is used:
// a malformed event must never crash the page.
import { handleUnauthorized } from './session';

import { setCapacityLimits } from './storage';

export interface Load {
  one: number;
  five: number;
  fifteen: number;
}

export interface Temperature {
  id: string;
  name: string;
  source: string;
  cpu: boolean;
  celsius: number | null;
}

/** One fan with a tachometer (step HW1). */
export interface Fan {
  id: string;
  rpm: number | null;
  percent: number | null;
  /** From this temperature the kernel switches a fan on. */
  starts_at_celsius: number | null;
}

/** What the board says about its supply (step HW1); null where it reports nothing. */
export interface Power {
  undervoltage: boolean | null;
  supply_max_milliamps: number | null;
  clock_battery_millivolts: number | null;
}

export interface Storage {
  mount_point: string;
  fs_type: string;
  total_bytes: number;
  used_bytes: number;
  available_bytes: number;
  used_percent: number;
  /** Task ST1, missing before it: the kernel names of the block device and its disk, '' when unknown. */
  device?: string;
  disk?: string;
  /** The kernel's removable flag of the disk; null when unknown. */
  removable?: boolean | null;
  /** The disk hangs off a USB bus. */
  usb?: boolean;
}

/** A mount that is not real storage (task ST1): memory, overlay or network. Sizes are null for a network share. */
export interface OtherMount {
  mount_point: string;
  fs_type: string;
  kind: string;
  total_bytes: number | null;
  used_bytes: number | null;
  available_bytes: number | null;
  used_percent: number | null;
}

export interface NetworkInterface {
  name: string;
  kind: string;
  state: string;
  link_up: boolean;
  speed_mbps: number | null;
  rx_bytes: number | null;
  tx_bytes: number | null;
  ipv4: string[];
  ipv6: string[];
  /** The same addresses with their prefix length, in the same order (task N1); missing before N1. */
  ipv4_cidr?: string[];
  ipv6_cidr?: string[];
  /** The Wi-Fi signal (task N1): null when the interface is not Wi-Fi or the kernel lists no signal. */
  signal?: WifiSignal | null;
  /** How many IPv6 addresses are hidden because they contain the hardware address (task SF1); never the addresses. Missing before SF1. */
  ipv6_hidden?: number;
}

/** The signal of a Wi-Fi interface from /proc/net/wireless. The link quality is on the driver's own scale. */
export interface WifiSignal {
  level_dbm: number | null;
  link_quality: number | null;
}

/** Status of one routing part: read and found, read and empty, or not readable (task N0). */
export type RoutingStatus = 'found' | 'none' | 'unreadable';

/** The default route of one family. A hidden gateway contains a hardware address and is never sent. */
export interface DefaultRoute {
  status: string;
  interface: string | null;
  gateway: string | null;
  gateway_hidden: boolean;
}

export interface DnsServer {
  address: string;
  /** A resolver on the device itself (a loopback address), for example a stub. */
  local: boolean;
}

/** Default routes and name servers (ORB-NET-001). Each part has its own status. */
export interface Routing {
  ipv4: DefaultRoute;
  ipv6: DefaultRoute;
  /** via_local_resolver: the servers are those behind a resolver stub on the device (task N1); missing before N1. */
  dns: { status: string; servers: DnsServer[]; hidden: number; via_local_resolver?: boolean };
}

/** The traffic of the whole drives; rates, load and latency are null on the first sample. */
/** One whole drive, by its kernel name. */
export interface DriveIO {
  name: string;
  read_bytes_per_second: number | null;
  write_bytes_per_second: number | null;
  busy_percent: number | null;
}

export interface DiskIO {
  read_bytes_per_second: number | null;
  write_bytes_per_second: number | null;
  busy_percent: number | null;
  requests: number;
  latency_ms: number | null;
  /** Each drive on its own; missing in the answer of an older service. */
  drives?: DriveIO[];
}

/** One reading of the device (schema_version 1). Unknown values are null. */
export interface Snapshot {
  /** Set limits of the fill bars; absent for the defaults. */
  storage_limits?: { relevant: number; critical: number };
  schema_version: number;
  collected_at: string;
  hostname: string | null;
  uptime_seconds: number | null;
  cpu: {
    usage_percent: number | null;
    cores: number | null;
    load: Load | null;
    frequency: { current_mhz: number | null; max_mhz: number | null };
    governor: string | null;
    /** Per processor, empty for the first sample; missing from an older service. */
    core_usage?: number[];
  };
  memory: {
    cached_bytes?: number | null;
    total_bytes: number | null;
    available_bytes: number | null;
    used_bytes: number | null;
    swap_total_bytes: number | null;
    swap_used_bytes: number | null;
  };
  temperatures: Temperature[];
  /** Step HW1, missing before it. */
  fans?: Fan[];
  power?: Power;
  storage: Storage[];
  disk_io?: DiskIO | null;
  network: NetworkInterface[];
  /** Missing in the answer of a service before task N0; the page then shows no routing part. */
  routing?: Routing;
  /** Task ST1, missing before it: the other mounts of the page Speicher. */
  mounts?: OtherMount[];
  /** Task ST2, missing before it: the arrays of the kernel. */
  arrays?: ArrayState[];
}

/** An array of the kernel (task ST2). Sync is what it copies or checks now, '' when idle. */
export interface ArrayState {
  name: string;
  volume: string;
  state: string;
  degraded: number;
  sync: string;
  sync_percent: number | null;
}

export type AlertLevel = 'critical' | 'relevant' | 'informational';
export const alertLevels: readonly AlertLevel[] = ['critical', 'relevant', 'informational'];

export interface AlertMessage {
  key: string;
  params?: Record<string, string | number>;
}

export interface Alert {
  id: string;
  level: AlertLevel;
  cause: AlertMessage;
  impact: AlertMessage;
  next_step: AlertMessage;
}

export interface History {
  schema_version: number;
  interval_seconds: number;
  cpu_percent: (number | null)[];
  memory_used_percent: (number | null)[];
  temperature_celsius: (number | null)[];
}

export interface DeviceSummary {
  model: string | null;
  soc_family: string | null;
  arch: string | null;
  os_pretty_name: string | null;
  kernel_release: string | null;
  support_tier: string | null;
  support_reason: string | null;
  support_explanation_key: string | null;
  generic_mode: boolean;
}

/** Response of GET /api/v1/metrics: a snapshot plus device summary, alerts and history. */
export interface MetricsResponse extends Snapshot {
  device: DeviceSummary;
  alerts: Alert[];
  history: History;
}

// ---- validation ---------------------------------------------------------

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const isNum = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);
const isNumOrNull = (v: unknown): v is number | null => v === null || isNum(v);
const isStrOrNull = (v: unknown): v is string | null => v === null || typeof v === 'string';
const isStr = (v: unknown): v is string => typeof v === 'string';
const isStrList = (v: unknown): v is string[] => Array.isArray(v) && v.every(isStr);

function isLoad(v: unknown): v is Load {
  return isObject(v) && isNum(v.one) && isNum(v.five) && isNum(v.fifteen);
}

function isFan(v: unknown): boolean {
  return isObject(v) && typeof v.id === 'string' && isNumOrNull(v.rpm) && isNumOrNull(v.percent) && isNumOrNull(v.starts_at_celsius);
}

function isPower(v: unknown): boolean {
  return (
    isObject(v) &&
    (v.undervoltage === null || typeof v.undervoltage === 'boolean') &&
    isNumOrNull(v.supply_max_milliamps) &&
    isNumOrNull(v.clock_battery_millivolts)
  );
}

function isTemperature(v: unknown): v is Temperature {
  return isObject(v) && isStr(v.id) && isStr(v.name) && isStr(v.source) && typeof v.cpu === 'boolean' && isNumOrNull(v.celsius);
}

function isStorage(v: unknown): v is Storage {
  return (
    isObject(v) &&
    isStr(v.mount_point) &&
    isStr(v.fs_type) &&
    isNum(v.total_bytes) &&
    isNum(v.used_bytes) &&
    isNum(v.available_bytes) &&
    isNum(v.used_percent) &&
    (v.device === undefined || isStr(v.device)) &&
    (v.disk === undefined || isStr(v.disk)) &&
    (v.removable === undefined || v.removable === null || typeof v.removable === 'boolean') &&
    (v.usb === undefined || typeof v.usb === 'boolean')
  );
}

function isOtherMount(v: unknown): v is OtherMount {
  return (
    isObject(v) &&
    isStr(v.mount_point) &&
    isStr(v.fs_type) &&
    isStr(v.kind) &&
    isNumOrNull(v.total_bytes) &&
    isNumOrNull(v.used_bytes) &&
    isNumOrNull(v.available_bytes) &&
    isNumOrNull(v.used_percent)
  );
}

function isArrayState(v: unknown): v is ArrayState {
  return isObject(v) && isStr(v.name) && isStr(v.volume) && isStr(v.state) && isNum(v.degraded) && isStr(v.sync) && isNumOrNull(v.sync_percent);
}

function isInterface(v: unknown): v is NetworkInterface {
  return (
    isObject(v) &&
    isStr(v.name) &&
    isStr(v.kind) &&
    isStr(v.state) &&
    typeof v.link_up === 'boolean' &&
    isNumOrNull(v.speed_mbps) &&
    isNumOrNull(v.rx_bytes) &&
    isNumOrNull(v.tx_bytes) &&
    isStrList(v.ipv4) &&
    isStrList(v.ipv6) &&
    (v.ipv4_cidr === undefined || isStrList(v.ipv4_cidr)) &&
    (v.ipv6_cidr === undefined || isStrList(v.ipv6_cidr)) &&
    (v.ipv6_hidden === undefined || (Number.isInteger(v.ipv6_hidden) && (v.ipv6_hidden as number) >= 0)) &&
    (v.signal === undefined || v.signal === null || (isObject(v.signal) && isNumOrNull(v.signal.level_dbm) && isNumOrNull(v.signal.link_quality)))
  );
}

function isRoute(v: unknown): v is DefaultRoute {
  return isObject(v) && isStr(v.status) && isStrOrNull(v.interface) && isStrOrNull(v.gateway) && typeof v.gateway_hidden === 'boolean';
}

function isRouting(v: unknown): v is Routing {
  if (!isObject(v) || !isRoute(v.ipv4) || !isRoute(v.ipv6) || !isObject(v.dns)) return false;
  const d = v.dns;
  return (
    isStr(d.status) &&
    isNum(d.hidden) &&
    (d.via_local_resolver === undefined || typeof d.via_local_resolver === 'boolean') &&
    Array.isArray(d.servers) &&
    d.servers.every((s) => isObject(s) && isStr(s.address) && typeof s.local === 'boolean')
  );
}

function isDiskIO(v: unknown): v is DiskIO {
  return (
    isObject(v) &&
    isNumOrNull(v.read_bytes_per_second) &&
    isNumOrNull(v.write_bytes_per_second) &&
    isNumOrNull(v.busy_percent) &&
    isNumOrNull(v.latency_ms) &&
    typeof v.requests === 'number' &&
    (v.drives === undefined || (Array.isArray(v.drives) && v.drives.every(isDriveIO)))
  );
}

function isDriveIO(v: unknown): v is DriveIO {
  return (
    isObject(v) &&
    isStr(v.name) &&
    isNumOrNull(v.read_bytes_per_second) &&
    isNumOrNull(v.write_bytes_per_second) &&
    isNumOrNull(v.busy_percent)
  );
}

export function isSnapshot(v: unknown): v is Snapshot {
  if (!isObject(v) || v.schema_version !== 1 || !isStr(v.collected_at) || Number.isNaN(Date.parse(v.collected_at))) return false;
  if (!isStrOrNull(v.hostname) || !isNumOrNull(v.uptime_seconds)) return false;
  const cpu = v.cpu;
  if (
    !isObject(cpu) ||
    !isNumOrNull(cpu.usage_percent) ||
    !isNumOrNull(cpu.cores) ||
    !(cpu.load === null || isLoad(cpu.load)) ||
    !isStrOrNull(cpu.governor) ||
    !isObject(cpu.frequency) ||
    !isNumOrNull(cpu.frequency.current_mhz) ||
    !isNumOrNull(cpu.frequency.max_mhz) ||
    !(cpu.core_usage === undefined || (Array.isArray(cpu.core_usage) && cpu.core_usage.every((n) => typeof n === 'number')))
  ) {
    return false;
  }
  const mem = v.memory;
  if (
    !isObject(mem) ||
    !isNumOrNull(mem.total_bytes) ||
    !isNumOrNull(mem.available_bytes) ||
    !isNumOrNull(mem.used_bytes) ||
    !isNumOrNull(mem.swap_total_bytes) ||
    !isNumOrNull(mem.swap_used_bytes) ||
    !(mem.cached_bytes === undefined || isNumOrNull(mem.cached_bytes))
  ) {
    return false;
  }
  return (
    Array.isArray(v.temperatures) &&
    v.temperatures.every(isTemperature) &&
    (v.fans === undefined || (Array.isArray(v.fans) && v.fans.every(isFan))) &&
    (v.power === undefined || isPower(v.power)) &&
    Array.isArray(v.storage) &&
    v.storage.every(isStorage) &&
    Array.isArray(v.network) &&
    v.network.every(isInterface) &&
    (v.routing === undefined || isRouting(v.routing)) &&
    (v.mounts === undefined || (Array.isArray(v.mounts) && v.mounts.every(isOtherMount))) &&
    (v.disk_io === undefined || v.disk_io === null || isDiskIO(v.disk_io)) &&
    (v.arrays === undefined || (Array.isArray(v.arrays) && v.arrays.every(isArrayState)))
  );
}

function isMessage(v: unknown): v is AlertMessage {
  if (!isObject(v) || !isStr(v.key)) return false;
  if (v.params === undefined) return true;
  return isObject(v.params) && Object.values(v.params).every((p) => isStr(p) || isNum(p));
}

function isAlert(v: unknown): v is Alert {
  return (
    isObject(v) &&
    isStr(v.id) &&
    isStr(v.level) &&
    (alertLevels as readonly string[]).includes(v.level) &&
    isMessage(v.cause) &&
    isMessage(v.impact) &&
    isMessage(v.next_step)
  );
}

export function isHistory(v: unknown): v is History {
  const series = (x: unknown) => Array.isArray(x) && x.every(isNumOrNull);
  return (
    isObject(v) &&
    v.schema_version === 1 &&
    isNum(v.interval_seconds) &&
    series(v.cpu_percent) &&
    series(v.memory_used_percent) &&
    series(v.temperature_celsius)
  );
}

function isDeviceSummary(v: unknown): v is DeviceSummary {
  return (
    isObject(v) &&
    isStrOrNull(v.model) &&
    isStrOrNull(v.soc_family) &&
    isStrOrNull(v.arch) &&
    isStrOrNull(v.os_pretty_name) &&
    isStrOrNull(v.kernel_release) &&
    isStrOrNull(v.support_tier) &&
    isStrOrNull(v.support_reason) &&
    isStrOrNull(v.support_explanation_key) &&
    typeof v.generic_mode === 'boolean'
  );
}

function parseJSON(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
}

/** Parses the data of a `metrics` event. Returns null for anything malformed. */
export function parseSnapshot(text: string): Snapshot | null {
  const v = parseJSON(text);
  if (!isSnapshot(v)) return null;
    setCapacityLimits(v.storage_limits);
    return v;
}

/** Parses the data of an `alerts` event. Returns null for anything malformed; a single invalid alert is dropped. */
export function parseAlerts(text: string): Alert[] | null {
  const v = parseJSON(text);
  if (!isObject(v) || v.schema_version !== 1 || !Array.isArray(v.alerts)) return null;
  return v.alerts.filter(isAlert);
}

/** Parses the data of a `history` event. Returns null for anything malformed. */
export function parseHistory(text: string): History | null {
  const v = parseJSON(text);
  return isHistory(v) ? v : null;
}

export type MetricsResult = { ok: true; metrics: MetricsResponse } | { ok: false };

/** Reads one snapshot with device summary, alerts and history. Never throws. */
export async function fetchMetrics(fetchFn: typeof fetch = fetch, timeoutMs = 8000): Promise<MetricsResult> {
  try {
    const res = await fetchFn('/api/v1/metrics', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(timeoutMs) });
    if (await handleUnauthorized(res)) return { ok: false };
    if (!res.ok) return { ok: false };
    const body: unknown = await res.json();
    if (!isSnapshot(body)) return { ok: false };
    setCapacityLimits(body.storage_limits);
    const extra = body as unknown as Record<string, unknown>;
    if (!isDeviceSummary(extra.device) || !Array.isArray(extra.alerts) || !isHistory(extra.history)) return { ok: false };
    return {
      ok: true,
      metrics: { ...body, device: extra.device, alerts: (extra.alerts as unknown[]).filter(isAlert), history: extra.history },
    };
  } catch {
    return { ok: false };
  }
}

// ---- derived values -----------------------------------------------------

export interface Rate {
  rx: number | null; // bytes per second
  tx: number | null;
}

/**
 * Transfer rates per interface, computed in the browser from two snapshots
 * (the server sends counters only). A value is null when there is no previous
 * snapshot, the counter went backwards (reset), or the samples are too far
 * apart or too close together to mean anything.
 */
export function computeRates(prev: Snapshot | null, cur: Snapshot): Record<string, Rate> {
  const out: Record<string, Rate> = {};
  const seconds = prev ? (Date.parse(cur.collected_at) - Date.parse(prev.collected_at)) / 1000 : 0;
  const usable = seconds >= 0.2 && seconds <= 60;
  for (const n of cur.network) {
    const before = prev?.network.find((p) => p.name === n.name);
    const rate = (a: number | null, b: number | null | undefined) =>
      usable && a !== null && b !== null && b !== undefined && a >= b ? (a - b) / seconds : null;
    out[n.name] = { rx: rate(n.rx_bytes, before?.rx_bytes), tx: rate(n.tx_bytes, before?.tx_bytes) };
  }
  return out;
}

/** The hottest temperature of the sensors that stand for the processor. */
export function cpuTemperature(s: Snapshot): number | null {
  let best: number | null = null;
  for (const t of s.temperatures) {
    if (t.cpu && t.celsius !== null && (best === null || t.celsius > best)) best = t.celsius;
  }
  return best;
}

/** Memory in use, as a share of the total. */
export function memoryUsedPercent(s: Snapshot): number | null {
  const { total_bytes, used_bytes } = s.memory;
  return total_bytes && used_bytes !== null ? Math.round((used_bytes / total_bytes) * 1000) / 10 : null;
}

/** Appends one point to a series, keeping at most `max` points. */
export function pushPoint(series: (number | null)[], value: number | null, max = 60): (number | null)[] {
  const next = [...series, value];
  return next.length > max ? next.slice(next.length - max) : next;
}
