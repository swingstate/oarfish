// What a drive is called where a place is chosen or named: its kind, for an
// array its level, and the name of its folder below /mnt. A folder name alone
// ("daten") does not say which drives it lies on.
import { fetchOverview, levelText, type DriveList } from './drives';
import { fmt, t } from './i18n';

const kinds = { nvme: 'NVME', sata: 'SATA', usb: 'USB' } as const;
const cards = { sd: 'driveTitle.sd', emmc: 'driveTitle.emmc' } as const;

/** The title of every drive and array mounted at /mnt/<name>, by that name. */
export function driveTitles(list: DriveList): Record<string, string> {
  const out: Record<string, string> = {};
  const add = (mount: string, title: (name: string) => string) => {
    const name = /^\/mnt\/([^/]+)$/.exec(mount)?.[1];
    if (name) out[name] = title(name.charAt(0).toUpperCase() + name.slice(1));
  };
  for (const d of list.drives) {
    for (const v of d.volumes) {
      add(v.mount, (name) => {
        if (d.kind in kinds) return fmt('driveTitle.disk', { kind: kinds[d.kind as keyof typeof kinds], name });
        return fmt(d.kind in cards ? cards[d.kind as keyof typeof cards] : 'driveTitle.other', { name });
      });
    }
  }
  for (const a of list.arrays) {
    if (!a.volume) continue;
    const found = new Set(a.members.map((m) => list.drives.find((d) => d.name === m)?.kind ?? ''));
    // The kind is said only when every member has the same one.
    const kind = found.size === 1 ? kinds[[...found][0] as keyof typeof kinds] : undefined;
    const level = levelText(a.level);
    add(a.volume.mount, (name) => (kind ? fmt('driveTitle.array', { kind, level, name }) : fmt('driveTitle.arrayMixed', { level, name })));
  }
  return out;
}

let titles = $state<Record<string, string>>({});

/** Reads the drives; without an answer the drives are named by their folder. */
export async function readDriveNames(fetchFn: typeof fetch = fetch): Promise<void> {
  const r = await fetchOverview(fetchFn);
  if (r.ok && r.value.list) titles = driveTitles(r.value.list);
}

/** The title of the drive at /mnt/<name>, undefined while the drives have not said it. */
export const driveTitle = (name: string): string | undefined => titles[name];

/** The place /mnt/<name> in words. */
export const driveText = (name: string): string => driveTitle(name) ?? fmt('appsPlaceNamed', { name });

/** A mount point by the title of its drive where that is known, else as it is. */
export const mountText = (mount: string): string => (mount.startsWith('/mnt/') ? (driveTitle(mount.slice(5)) ?? mount) : mount);
