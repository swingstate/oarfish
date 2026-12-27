// Which storage a folder of the page Dateien lies on.
import { afterEach, describe, expect, it } from 'vitest';
import { fetchMounts, storageOf, type Mounts } from './fileStorage';
import { setLang } from './lang.svelte';
import type { Storage } from './metrics';

const fs = (mount_point: string, disk: string): Storage => ({ mount_point, disk, fs_type: 'ext4', total_bytes: 1, used_bytes: 0, available_bytes: 1, used_percent: 0 });
const mounts: Mounts = {
  storage: [fs('/', 'mmcblk0'), fs('/mnt/daten', 'md127'), fs('/media/STICK', 'sda'), fs('/home', 'mmcblk0')],
  other: [{ mount_point: '/mnt/nas' }, { mount_point: '/tmp' }],
  system: 'SD-Karte',
};
const at = (root: string | null, path = '', m: Mounts | null = mounts) => storageOf({ root, path }, m);

afterEach(() => setLang('de'));

describe('storage of a folder', () => {
  it('names the system drive for the folder of the apps, and a drive for a folder on it', () => {
    expect(at('srv', 'oarfish-apps')).toBe('SD-Karte (Systemlaufwerk)');
    expect(at('home', 'demo')).toBe('SD-Karte (Systemlaufwerk)');
    expect(at('mnt', 'daten/oarfish-apps/navidrome')).toBe('Laufwerk daten');
    expect(at('media', 'STICK')).toBe('Laufwerk STICK');
    setLang('en');
    expect(at('mnt', 'daten')).toBe('Drive daten');
  });

  it('a folder whose drive is not mounted lies on the system drive', () => {
    expect(at('mnt', 'daten2')).toBe('SD-Karte (Systemlaufwerk)');
  });

  it('says nothing where it is not known or not one storage', () => {
    for (const [root, path] of [[null, ''], ['mnt', ''], ['media', ''], ['mnt', 'nas/filme']] as const) expect(at(root, path)).toBeNull();
    expect(at('srv', '', null)).toBeNull();
    expect(at('srv', '', { ...mounts, storage: [], other: [{ mount_point: '/' }] })).toBeNull();
    expect(at('srv', '', { ...mounts, system: '' })).toBe('Systemlaufwerk');
  });

  it('is unknown while the service does not answer', async () => {
    const offline = () => Promise.reject(new TypeError('offline'));
    expect(await fetchMounts(offline as typeof fetch)).toBeNull();
  });
});
