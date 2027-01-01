import { expect, test } from 'vitest';
import { driveTitles } from './driveNames.svelte';
import type { DriveList } from './drives';

const volume = (mount: string) => ({ mount }) as DriveList['drives'][number]['volumes'][number];
const drive = (name: string, kind: string, mounts: string[] = []) => ({ name, kind, volumes: mounts.map(volume) }) as unknown as DriveList['drives'][number];
const array = (members: string[], mount: string) => ({ members, level: 'raid1', volume: volume(mount) }) as unknown as DriveList['arrays'][number];

test('a drive is named by its kind, an array by kind and level', () => {
  const list = {
    drives: [drive('nvme0n1', 'nvme'), drive('nvme1n1', 'nvme'), drive('sda', 'usb', ['/mnt/stick']), drive('mmcblk1', 'sd', ['/mnt/karte', '/boot'])],
    arrays: [array(['nvme0n1', 'nvme1n1'], '/mnt/daten')],
  } as DriveList;
  expect(driveTitles(list)).toEqual({ daten: 'Daten (NVME RAID 1)', stick: 'Stick (USB)', karte: 'Karte (SD-Karte)' });
});

test('no kind is said for an array of different drives', () => {
  const list = { drives: [drive('nvme0n1', 'nvme'), drive('sda', 'usb')], arrays: [array(['nvme0n1', 'sda'], '/mnt/daten')] } as DriveList;
  expect(driveTitles(list)).toEqual({ daten: 'Daten (RAID 1)' });
});

test('a single drive is never called a RAID', () => {
  const list = { drives: [drive('nvme0n1', 'nvme', ['/mnt/daten'])], arrays: [] } as unknown as DriveList;
  expect(driveTitles(list)).toEqual({ daten: 'Daten (NVME)' });
});
