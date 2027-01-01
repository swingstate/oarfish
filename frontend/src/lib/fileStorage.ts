// Which storage a folder of the page Dateien lies on (docs/UI.md, "Files
// page"). It reads what the service already knows: the mounted file systems of
// the live data, and the kind of the system drive. Nothing here throws; what is
// not known is not said.
import { driveTitles } from './driveNames.svelte';
import { fetchOverview, kindText } from './drives';
import { placeText, type Place } from './files.svelte';
import { fmt, t } from './i18n';
import { fetchMetrics, type OtherMount, type Storage } from './metrics';

export interface Mounts {
  storage: Storage[];
  other: Pick<OtherMount, 'mount_point'>[];
  /** The kind of the system drive as a word ("SD-Karte"), empty when unknown. */
  system: string;
  /** The drives below /mnt in words, by the name of their folder. */
  titles?: Record<string, string>;
}

export async function fetchMounts(fetchFn: typeof fetch = fetch): Promise<Mounts | null> {
  const m = await fetchMetrics(fetchFn);
  if (!m.ok) return null;
  const o = await fetchOverview(fetchFn);
  const drive = o.ok ? o.value.list?.drives.find((d) => d.state === 'system' && d.kind !== 'unknown') : undefined;
  return { storage: m.metrics.storage ?? [], other: m.metrics.mounts ?? [], system: drive ? kindText(drive) : '', titles: o.ok && o.value.list ? driveTitles(o.value.list) : {} };
}

/** The storage of a place in words, null when it is not known or the place only holds the folders of drives. */
export function storageOf(place: Place, m: Mounts | null): string | null {
  if (!m || place.root === null || (place.path === '' && (place.root === 'mnt' || place.root === 'media'))) return null;
  const path = placeText(place.root, place.path);
  const holds = (x: { mount_point: string }): boolean => x.mount_point === '/' || path === x.mount_point || path.startsWith(x.mount_point + '/');
  const deepest = <T extends { mount_point: string }>(list: T[]): T | undefined => list.filter(holds).toSorted((a, b) => b.mount_point.length - a.mount_point.length)[0];
  const at = deepest(m.storage);
  // A network share or a file system in memory lies over it.
  if (!at || (deepest(m.other)?.mount_point.length ?? 0) >= at.mount_point.length) return null;
  const root = m.storage.find((s) => s.mount_point === '/');
  if (at === root || (at.disk && at.disk === root?.disk)) return m.system ? fmt('filesOnSystem', { kind: m.system }) : t.filesOnSystemDrive;
  const name = at.mount_point.slice(at.mount_point.lastIndexOf('/') + 1);
  return (at.mount_point === '/mnt/' + name && m.titles?.[name]) || fmt('filesOnDrive', { name });
}
