// Fixtures of the page Überwachung (ADR 0031 M5): the answers of
// /api/v1/monitor in the shape of the service, for the development scenario
// mode. All values are synthetic; no host name, user name or address appears.
import type { MonitorCheck, MonitorHistory, MonitorJob, MonitorPageData } from './monitor.svelte';
import type { PluginEntry, PluginsOverview } from './plugins.svelte';
import { arrayUse, health as driveHealth, mirrored, storageServer } from './drives.fixtures';
import { piMetrics, piSnapshot } from './metrics.fixtures';

const at = '2027-01-01T12:00:00Z';
const earlier = '2027-01-01T11:55:00Z';

function job(id: string, everyMin: number, choices: number[], checks: MonitorJob['checks'], on = true, lastRun?: string): MonitorJob {
  return { id, on, every_min: everyMin, choices_min: choices, last_run: lastRun, checks };
}

const ok = (id: string, params?: Record<string, string | number>) => ({ id, state: 'ok', at, params });

/** The sensors job: temperature, fan, power, disk space and RAID. */
function sensors(state: 'ok' | 'finding' | 'absent' | 'failed' = 'ok'): MonitorJob {
  const checks: MonitorCheck[] =
    state === 'absent'
      ? [
          { id: 'temperature', state: 'ok', at, params: { celsius: 52 } },
          { id: 'fan', state: 'absent', at },
          { id: 'power', state: 'absent', at },
          { id: 'disk', state: 'ok', at, params: { percent: 41 } },
          { id: 'raid', state: 'absent', at },
        ]
      : state === 'failed'
        ? ['temperature', 'fan', 'power', 'disk', 'raid'].map((id) => ({ id, state: 'failed', at }))
        : [
            { id: 'temperature', state: state === 'finding' ? 'finding' : 'ok', at, params: { celsius: state === 'finding' ? 76 : 52 } },
            { id: 'fan', state: 'ok', at, params: { rpm: 2400 } },
            { id: 'power', state: 'ok', at },
            { id: 'disk', state: state === 'finding' ? 'finding' : 'ok', at, params: { percent: state === 'finding' ? 91 : 41, volumes: { '/': 41, '/srv/data': state === 'finding' ? 91 : 63 } } },
            { id: 'raid', state: 'ok', at, params: { arrays: 1 } },
          ];
  return job('sensors', 5, [5, 15, 60], checks, true, at);
}

function health(state: 'ok' | 'finding' | 'absent' | 'failed' = 'ok'): MonitorJob {
  const checks: MonitorCheck[] =
    state === 'absent'
      ? [{ id: 'drive_health', state: 'absent', at }]
      : state === 'failed'
        ? [{ id: 'drive_health', state: 'failed', at }]
        : [{ id: 'drive_health', state: state === 'finding' ? 'finding' : 'ok', at, params: { drives: state === 'finding' ? 1 : 1 } }];
  return job('health', 360, [360, 1440], checks, true, at);
}

function release(state: 'ok' | 'finding' | 'failed' = 'ok'): MonitorJob {
  const checks: MonitorCheck[] =
    state === 'failed'
      ? [{ id: 'release', state: 'failed', at }]
      : [{ id: 'release', state: state === 'finding' ? 'finding' : 'ok', at, params: state === 'finding' ? { version: 'v0.2.0' } : undefined }];
  return job('release', 1440, [1440, 10080], checks, true, at);
}

function applist(state: 'ok' | 'finding' | 'absent' | 'failed' = 'ok'): MonitorJob {
  const checks: MonitorCheck[] =
    state === 'absent'
      ? [{ id: 'applist', state: 'absent', at }]
      : state === 'failed'
        ? [{ id: 'applist', state: 'failed', at }]
        : [{ id: 'applist', state: 'ok', at }];
  checks.push({ id: 'own_images', state, at, params: state === 'finding' ? { count: 1 } : undefined });
  return job('applist', 10080, [1440, 4320, 10080, 20160, 43200], checks, true, at);
}

function os(state: 'ok' | 'finding' | 'absent' | 'failed' | 'running' = 'ok'): MonitorJob {
  const params = state === 'finding' ? { count: 7, security: 2 } : undefined;
  return job('os', 1440, [1440, 10080], [{ id: 'system', state, at, params }], true, at);
}

function apps(state: 'ok' | 'finding' | 'absent' | 'failed' = 'ok'): MonitorJob {
  const checks: MonitorCheck[] = [
    { id: 'apps', state, at, params: state === 'absent' || state === 'failed' ? undefined : { apps: 3, faults: state === 'finding' ? 1 : 0, memory_kib: 524288 } },
    { id: 'app_updates', state, at, params: state === 'finding' ? { count: 1 } : undefined },
  ];
  return job('apps', 5, [5, 15, 60], checks, true, at);
}

function auto(state: 'ok' | 'finding' | 'absent' | 'failed' = 'ok'): MonitorJob {
  return job('auto', 15, [15], [{ id: 'auto_update', state, at }], true, at);
}

/** The page data of a scenario. */
export function monitorScenario(name: string): MonitorPageData | null {
  const jobs: Record<string, MonitorJob[]> = {
    'monitor-ok': [sensors(), health(), release(), applist(), os(), apps(), auto()],
    'monitor-finding': [sensors('finding'), health('finding'), release('finding'), applist('finding'), os('finding'), apps('finding'), auto('finding')],
    'monitor-absent': [sensors('absent'), health('absent'), release(), applist('absent'), os('absent'), apps('absent'), auto('absent')],
    'monitor-failed': [sensors('failed'), health(), release('failed'), applist('failed'), os('failed'), apps('failed'), auto('failed')],
    'monitor-never': [
      job('sensors', 5, [5, 15, 60], ['temperature', 'fan', 'power', 'disk', 'raid'].map((id) => ({ id, state: 'never' }))),
      job('health', 360, [360, 1440], [{ id: 'drive_health', state: 'never' }]),
      job('release', 1440, [1440, 10080], [{ id: 'release', state: 'never' }]),
      job('applist', 10080, [1440, 4320, 10080, 20160, 43200], [{ id: 'applist', state: 'never' }, { id: 'own_images', state: 'never' }]),
      job('os', 1440, [1440, 10080], [{ id: 'system', state: 'never' }]),
      job('apps', 5, [5, 15, 60], [{ id: 'apps', state: 'never' }, { id: 'app_updates', state: 'never' }]),
      job('auto', 15, [15], [{ id: 'auto_update', state: 'never' }]),
    ],
    'monitor-off-job': [sensors(), job('health', 360, [360, 1440], [{ id: 'drive_health', state: 'ok', at }], false, earlier), release(), applist(), os('running'), apps(), auto()],
  };
  const found = jobs[name];
  return found ? { schema_version: 1, on: true, history: name === 'monitor-ok' || name === 'monitor-finding', limits: { temp_relevant: 70, temp_critical: 80, storage_relevant: 85, storage_critical: 95 }, jobs: found } : null;
}

/** Synthetic history of a scenario that records one. */
export function monitorHistory(name: string, now = Date.now()): MonitorHistory {
  const on = monitorScenario(name)?.history === true;
  const warm = name === 'monitor-finding';
  const series = (count: number, stepMs: number, value: (i: number) => number) =>
    Array.from({ length: count }, (_, i) => ({ at: new Date(now - (count - 1 - i) * stepMs).toISOString(), value: value(i) }));
  const values = (count: number, stepMs: number) => ({
    temp: series(count, stepMs, (i) => Math.round((warm ? 64 : 50) + 6 * Math.sin(i / 15) + (warm ? (i / count) * 10 : 0))),
    fan: series(count, stepMs, (i) => Math.round(2300 + 250 * Math.sin(i / 15))),
    memory: series(count, stepMs, (i) => Math.round(480000 + 40000 * Math.sin(i / 21))),
    power: series(count, stepMs, () => 0),
    raid: series(count, stepMs, () => 0),
    drive: series(count, stepMs, (i) => (warm && i > count - 4 ? 1 : 0)),
    apps: series(count, stepMs, (i) => (warm && i === count - 1 ? 1 : 0)),
  });
  return {
    on,
    day: on ? values(288, 5 * 60_000) : {},
    month: on ? values(30, 86_400_000) : {},
    full_in_days: on && warm ? { '/mnt/daten': 12 } : {},
    limits: { temp_relevant: 70, temp_critical: 80, storage_relevant: 85, storage_critical: 95 },
  };
}

/** The storage routes of a scenario: a system card and a mirrored pair, one drive ailing in the finding case. */
export function monitorStorage(name: string, path: string): Response | null {
  const warm = name === 'monitor-finding';
  const snapshot = { ...piMetrics, storage: [...piSnapshot.storage, { ...arrayUse, used_percent: warm ? 91 : 63 }] };
  if (path === '/api/v1/metrics') return new Response(JSON.stringify(snapshot));
  const drives = [driveHealth({ name: 'nvme0n1', life_percent: 95, celsius: 53, spare_percent: 100, written_bytes: 4.2e12, hours: 2310, starts: 41, unsafe: 6, media_errors: 0 }), driveHealth({ name: 'nvme1n1', warning: warm, life_percent: 87, celsius: 49, media_errors: warm ? 12 : 0 })];
  return storageServer(mirrored, mirrored, 'success', drives).reply(path);
}

/** The names of the scenarios of the page. */
export function monitorScenarioNames(): string[] {
  return ['monitor-ok', 'monitor-finding', 'monitor-absent', 'monitor-failed', 'monitor-never', 'monitor-off-job'];
}

const monitorTexts = {
  de: {
    'plg.monitor.name': 'Monitoring',
    'plg.monitor.summary': 'Prüft Hardware, Laufwerke und Updates nach einem Zeitplan.',
    'plg.monitor.why.system_read': 'Liest Temperatur, Lüfter, Strom, Speicherplatz, RAID-Zustand, Laufwerksgesundheit, den Zustand der Apps und den Stand der Updates.',
    'plg.monitor.page.text': 'Das Monitoring öffnen Sie über die Seite Aktivität.',
  },
  en: {
    'plg.monitor.name': 'Monitoring',
    'plg.monitor.summary': 'Checks hardware, drives and updates on a schedule.',
    'plg.monitor.why.system_read': 'Reads temperature, fan, power, disk space, RAID state, drive health, the state of the apps and the state of updates.',
    'plg.monitor.page.text': 'Open Monitoring from the page Activity.',
  },
};

/** The registry entry of the plugin, active with its page contribution. */
export function monitorEntry(state = 'active'): PluginEntry {
  return {
    id: 'monitor',
    version: '0.1.0',
    name_key: 'plg.monitor.name',
    summary_key: 'plg.monitor.summary',
    state,
    failures: 0,
    contributions: state === 'active' || state === 'needs_approval' ? [{ point: 'page', group: 'system', view: 'overview' }] : [],
    texts: monitorTexts,
  };
}

/** The registry answer with the plugin monitor. */
export function monitorOverview(state = 'active'): PluginsOverview {
  return { schema_version: 1, system: 'ok', any_available: true, plugins: [monitorEntry(state)] };
}
