// Which file system the storage tile of the Dashboard shows (D-C193), kept in
// this browser. Without a choice, or while the chosen one is not mounted, the
// tile shows the system file system.
import type { Storage } from './metrics';

export const DRIVE_KEY = 'oarfish.dashboardDrive';

export function storedDrive(): string {
  try {
    return localStorage.getItem(DRIVE_KEY) ?? '/';
  } catch {
    return '/';
  }
}

export function storeDrive(mount: string): void {
  try {
    localStorage.setItem(DRIVE_KEY, mount);
  } catch {
    // Without a storage the choice lasts until the page is left.
  }
}

/** What can be chosen: the start partitions are parts of the system drive, not drives of their own. */
export const driveChoices = (list: Storage[]): Storage[] => list.filter((d) => d.mount_point !== '/boot' && !d.mount_point.startsWith('/boot/'));

export const shownDrive = (list: Storage[], chosen: string): Storage | undefined =>
  list.find((d) => d.mount_point === chosen) ?? list.find((d) => d.mount_point === '/') ?? list[0];
