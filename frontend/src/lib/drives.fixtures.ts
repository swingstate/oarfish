// Synthetic drives for the tests and the development scenarios of the page
// Speicher (ST2). No value comes from real hardware.
import type { Change, Drive, DriveArray, DriveList, Health, Operation, Overview, Volume } from './drives';
import type { ArrayState, Storage } from './metrics';

const GiB = 1024 ** 3;
const id = (c: string) => c.repeat(32);

export const volume = (v: Partial<Volume>): Volume => ({ id: id('e'), name: 'sda1', fs: 'exfat', label: '', size: 29 * GiB, mount: '', read_only: false, managed: false, ...v });

export const drive = (d: Partial<Drive>): Drive => ({
  id: id('a'),
  name: 'nvme0n1',
  kind: 'nvme',
  model: 'Demo NVMe 128',
  size: 119 * GiB,
  removable: false,
  link: 'PCIe 5.0 GT/s x1',
  state: 'empty',
  reason: '',
  content: [],
  array: '',
  volumes: [],
  ...d,
});

const card = drive({ id: id('c'), name: 'mmcblk0', kind: 'sd', model: 'DEMO', size: 60 * GiB, link: '', state: 'system' });
const nvme0 = drive({});
const nvme1 = drive({ id: id('b'), name: 'nvme1n1' });
const stick = drive({
  id: id('d'),
  name: 'sda',
  kind: 'usb',
  model: 'Demo Stick',
  size: 29 * GiB,
  removable: true,
  link: 'USB 480 Mbit/s',
  state: 'available',
  content: ['dos', 'exfat'],
  volumes: [volume({ label: 'FOTOS' })],
});

const base: DriveList = { drives: [card, nvme0, nvme1], more: 0, arrays: [], formats: ['ext4', 'exfat', 'btrfs', 'xfs'], raid: 'ready', smart: 'ready', owner: true };

const mirror: DriveArray = {
  id: id('f'),
  name: 'md127',
  label: 'daten',
  level: 'raid1',
  size: 118 * GiB,
  active: true,
  slots: 2,
  degraded: 0,
  system: false,
  members: ['nvme0n1', 'nvme1n1'],
  volume: volume({ id: id('1'), name: 'md127', fs: 'ext4', label: 'daten', size: 118 * GiB, mount: '/mnt/daten', managed: true }),
  managed: true,
};
const inArray = (d: Drive): Drive => ({ ...d, state: 'array', array: 'md127', content: ['gpt', 'linux_raid_member'] });

export const emptyDrives: DriveList = base;
export const withStick: DriveList = { ...base, drives: [...base.drives, stick] };
export const mirrored: DriveList = { ...base, drives: [card, inArray(nvme0), inArray(nvme1), stick], arrays: [mirror] };
export const degraded: DriveList = {
  ...base,
  drives: [card, inArray(nvme0), { ...nvme1, state: 'empty' }, drive({ id: id('9'), name: 'sdb', kind: 'usb', model: '', size: 0, state: 'failed', reason: 'no_medium', link: '' })],
  arrays: [{ ...mirror, degraded: 1, members: ['nvme0n1'] }],
};
const dead = (d: Drive): Drive => ({ ...inArray(d), size: 0, state: 'failed', reason: 'no_medium', content: [] });
/** Both drives of the mirror stopped answering at once. */
export const broken: DriveList = {
  ...base,
  drives: [card, dead(nvme0), dead(nvme1)],
  arrays: [{ ...mirror, active: false, degraded: 1, volume: null }],
  faults: [
    { at: 1767225600, kind: 'down', device: 'nvme0n1', text: 'nvme nvme0: controller is down; will reset: CSTS=0xffffffff, PCI_STATUS=0xffff' },
    { at: 1767225600, kind: 'down', device: 'nvme1n1', text: 'nvme nvme1: controller is down; will reset: CSTS=0xffffffff, PCI_STATUS=0xffff' },
    { at: 1767225601, kind: 'lost', device: 'nvme1n1', text: 'nvme nvme1: Disabling device after reset failure: -19' },
    { at: 1767225601, kind: 'lost', device: 'nvme0n1', text: 'nvme nvme0: Disabling device after reset failure: -19' },
    { at: 1767225601, kind: 'array', device: 'md127', text: 'md/raid1:md127: Disk failure on nvme1n1p1, disabling device.' },
  ],
};
/** Both drives stopped answering: the array does not run, its file system is still mounted. */
export const lost: DriveList = {
  ...base,
  drives: [card, ...[nvme0, nvme1].map((d) => ({ ...d, model: '', size: 0, link: '', state: 'failed', reason: 'no_medium' }) as Drive)],
  arrays: [{ ...mirror, active: false, members: [], volume: null }],
};
export const mountedStick: DriveList = {
  ...base,
  drives: [card, { ...stick, state: 'mounted', volumes: [volume({ label: 'FOTOS', mount: '/mnt/fotos', managed: true })] }],
  raid: 'missing',
  smart: 'missing',
  formats: ['ext4', 'exfat'],
};

export const health = (h: Partial<Health>): Health => ({ name: 'nvme0n1', warning: false, life_percent: null, celsius: null, spare_percent: null, written_bytes: null, hours: null, starts: null, unsafe: null, media_errors: null, ...h });
export const goodHealth: Health[] = [
  health({ life_percent: 95, celsius: 53, spare_percent: 100, written_bytes: 4.2e12, hours: 2310, starts: 41, unsafe: 6, media_errors: 0 }),
  health({ name: 'nvme1n1', life_percent: 87, celsius: 49, spare_percent: 100 }),
];

const use = (mount_point: string, device: string, disk: string, fs_type: string, total: number, share: number): Storage => ({
  mount_point,
  fs_type,
  total_bytes: total * GiB,
  used_bytes: total * share * GiB,
  available_bytes: total * (1 - share) * GiB,
  used_percent: share * 100,
  device,
  disk,
  removable: false,
  usb: disk === 'sda',
});
export const arrayUse = use('/mnt/daten', 'md127', 'md127', 'ext4', 117, 0.18);
export const stickUse = use('/mnt/fotos', 'sda1', 'sda', 'exfat', 29, 0.4);
export const liveMirror = (a: Partial<ArrayState> = {}): ArrayState => ({ name: 'md127', volume: 'daten', state: 'clean', degraded: 0, sync: '', sync_percent: null, ...a });

export const overview = (list: DriveList | null, more: Partial<Overview> = {}) => ({ schema_version: 1, reason: list ? '' : 'broker_unavailable', storage: list, operation: more.operation ?? '', ...(more.reason ? { reason: more.reason } : {}) });

/** The answers of /api/v1/storage: a change runs for two questions and then ends with result. */
export function storageServer(list: DriveList, after: DriveList = list, result = 'success', health: Health[] = goodHealth) {
  let asked = 0;
  let last: Change | null = null;
  const sent: Change[] = [];
  const reply = (path: string, body?: string): Response | null => {
    const json = (v: unknown, status = 200) => new Response(JSON.stringify(v), { status });
    switch (path) {
      case '/api/v1/storage':
        return json(overview(asked >= 2 ? after : list));
      case '/api/v1/storage/health':
        return json({ schema_version: 1, read_at: '2026-01-01T00:00:00Z', drives: health });
      case '/api/v1/storage/action':
        last = JSON.parse(body ?? '{}') as Change;
        sent.push(last);
        asked = 0;
        return json({ schema_version: 1, code: 'accepted', operation: '0123456789abcdef' });
      case '/api/v1/storage/operation': {
        const done = ++asked >= 2;
        const operation: Operation = { name: `storage.${last?.action ?? 'format'}`, done, phase: done ? '' : 'preparing', step: done ? 2 : 1, steps: 2, ...(done ? { result } : {}) };
        return json({ schema_version: 1, operation });
      }
    }
    return null;
  };
  return { reply, sent };
}
