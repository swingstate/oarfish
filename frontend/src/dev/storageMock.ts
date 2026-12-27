// Development scenario mode of the managed page Speicher (docs/DEVELOPMENT.md):
// only in the development server and only with one of the names below. The live
// data comes from the metrics mock; this part answers the routes of storage from
// synthetic data. Not in the production build (vite.config.ts checks that).
import { arrayUse, broken, degraded, emptyDrives, liveMirror, lost, mirrored, mountedStick, health, stickUse, storageServer, withStick } from '../lib/drives.fixtures';
import { piSnapshot } from '../lib/metrics.fixtures';
import type { Snapshot } from '../lib/metrics';

/** A unique string: the production build is checked for it. */
export const devMockMarker = 'oarfish-dev-mock';

const system = piSnapshot.storage;
const withArray = (sync = {}): Partial<Snapshot> => ({ storage: [...system, arrayUse], arrays: [liveMirror(sync)] });

const scenarios: Record<string, { server: ReturnType<typeof storageServer>; snapshot: Partial<Snapshot> }> = {
  'drives-none': { server: storageServer({ ...emptyDrives, drives: emptyDrives.drives.filter((d) => d.state === 'system') }), snapshot: {} },
  'drives-empty': { server: storageServer(emptyDrives, mirrored), snapshot: {} },
  'drives-stick': { server: storageServer(withStick), snapshot: {} },
  'drives-raid': { server: storageServer(mirrored), snapshot: withArray() },
  'drives-sync': { server: storageServer(mirrored), snapshot: withArray({ sync: 'resync', sync_percent: 37.5 }) },
  'drives-degraded': { server: storageServer(degraded, mirrored, 'success', [health({ warning: true, life_percent: 4, celsius: 61 })]), snapshot: withArray({ degraded: 1 }) },
  'drives-broken': { server: storageServer(broken, broken, 'success', []), snapshot: withArray({ state: 'broken', degraded: 1 }) },
  'drives-lost': { server: storageServer(lost, lost, 'success', []), snapshot: withArray() },
  'drives-no-tools': { server: storageServer(mountedStick, mountedStick, 'success', []), snapshot: { storage: [...system, stickUse] } },
};

/** The live data of a scenario, for the metrics mock; null when the name is not one of these. */
export function storageScenario(name: string): Partial<Snapshot> | null {
  return Object.hasOwn(scenarios, name) ? scenarios[name]!.snapshot : null;
}

export function installStorageMock(name: string): boolean {
  if (!Object.hasOwn(scenarios, name)) return false;
  const { reply } = scenarios[name]!.server;
  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, location.href);
    if (url.pathname === '/api/v1/files') return new Response(JSON.stringify({ schema_version: 1, available: true }));
    if (url.pathname === '/api/v1/admin') return new Response(JSON.stringify({ schema_version: 1, admin: { open: true, remaining_seconds: 900 } }));
    const r = url.origin === location.origin ? reply(url.pathname, typeof init?.body === 'string' ? init.body : undefined) : null;
    return r ?? real(input, init);
  };
  console.info(`[${devMockMarker}] storage scenario "${name}"`);
  return true;
}
