// The managed page Speicher (ADR 0018 ST-8, ST2; ORB-STO-005, -006, -008 to
// -012): where a drive stands, what its row offers, the dialogs and what they
// send, a change until its end, the arrays, health, both languages.
import Toaster from '../components/Toaster.svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import Storage from './Storage.svelte';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { arrayState, driveLine, fsChoices, proposeName, sizeText, validName, type Drive, type DriveList, type Health } from '../lib/drives';
import { driveProblems } from '../lib/driveFaults';
import { arrayUse, broken, degraded, drive, emptyDrives, goodHealth, health, liveMirror, lost, mirrored, mountedStick, overview, stickUse, storageServer, volume, withStick } from '../lib/drives.fixtures';
import { FakeEventSource } from '../lib/eventsource.fake';
import { installFakes, metricsWith, snapshotAt, textOf } from '../lib/harness.fake';
import { de, en, fmt, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';
import { piSnapshot } from '../lib/metrics.fixtures';
import type { MetricsResponse } from '../lib/metrics';

beforeEach(() => {
  installFakes();
  adoptAdmin({ open: true, remaining_seconds: 900 });
});
afterEach(() => {
  cleanup();
  clearAdmin();
  setLang('de');
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function open(server: ReturnType<typeof storageServer>, change: (m: MetricsResponse) => void = () => {}) {
  const urls: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const u = new URL(url, 'http://localhost');
      urls.push(url);
      return server.reply(u.pathname, init?.body as string | undefined) ?? new Response(JSON.stringify(u.pathname === '/api/v1/metrics' ? metricsWith(change) : {}));
    }),
  );
  render(Toaster);
  render(Storage);
  await screen.findByTestId('system');
  await vi.waitFor(() => expect(textOf('tile-smart')).not.toContain('…'));
  return urls;
}
const click = (id: string) => fireEvent.click(screen.getByTestId(id));
async function menu(row: string): Promise<(string | undefined)[]> {
  await click('menu-' + row);
  return screen.getAllByRole('menuitem').map((e) => e.textContent?.trim());
}

describe('the managed page', () => {
  it('empty drives are available, the system drive is protected', async () => {
    await open(storageServer(emptyDrives));
    expect(textOf('line-nvme0n1')).toBe('NVME · 119 GiB · 53 °C · SMART 95 %');
    expect(within(screen.getByTestId('free')).getAllByRole('listitem')).toHaveLength(2);
    const system = within(screen.getByTestId('system'));
    expect(system.getByText(t.drvLocked)).toBeTruthy();
    expect(system.getByText(de['drvState.system'])).toBeTruthy();
    // The system drive offers its details and nothing else (ORB-STO-005).
    expect(await menu('mmcblk0')).toEqual([t.drvDetails]);
    expect(textOf('tile-arrays')).toContain(t.drvArraysNone);
    expect(textOf('tile-smart')).toContain(t.drvSmartAll);
    expect(screen.queryByTestId('off')).toBeNull();
    // An SD card has no health value, and none is made up (ORB-STO-006).
    expect(textOf('line-mmcblk0')).toBe(`${de['drvKind.sd']} · 60 GiB`);
  });

  it('the system drive alone: no cards for drives that are not there', async () => {
    await open(storageServer({ ...emptyDrives, drives: emptyDrives.drives.filter((d) => d.state === 'system') }));
    expect(screen.queryByTestId('active')).toBeNull();
    expect(screen.queryByTestId('free')).toBeNull();
    expect(screen.getByTestId('system')).toBeTruthy();
  });

  it('formats an empty drive: name, file system, the warning, the change until its end', async () => {
    const server = storageServer(emptyDrives, mirrored);
    await open(server);
    await click('format-nvme0n1');
    expect(textOf('storage-target')).toContain('nvme0n1 · NVME · 119 GiB');
    expect(textOf('storage-warning')).toBe(t.drvFormatWarning);
    expect(screen.queryByTestId('storage-erase')).toBeNull();
    expect((screen.getByTestId('storage-fs') as HTMLSelectElement).value).toBe('ext4');
    const name = screen.getByLabelText(t.drvName) as HTMLInputElement;
    expect(name.value).toBe('daten');
    await fireEvent.input(name, { target: { value: '../etc' } });
    await click('storage-confirm');
    expect(screen.getByText(t.drvNameInvalid)).toBeTruthy();
    expect(server.sent).toHaveLength(0);
    await fireEvent.input(name, { target: { value: 'fotos' } });
    vi.useFakeTimers();
    await click('storage-confirm');
    await vi.advanceTimersByTimeAsync(100);
    expect(server.sent).toEqual([{ action: 'format', drives: ['a'.repeat(32)], name: 'fotos', fs: 'ext4', erase: false }]);
    expect(screen.queryByTestId('storage-confirm')).toBeNull();
    expect(textOf('operation')).toBe(`${de['drvPhase.preparing']} · ${fmt('drvStep', { step: 1, steps: 2 })}`);
    // Nothing else can be started meanwhile.
    expect((screen.getByTestId('format-nvme1n1') as HTMLButtonElement).disabled).toBe(true);
    await vi.advanceTimersByTimeAsync(2100);
    expect(textOf('storage-note')).toBe(t.drvDone);
    expect(screen.getByTestId('array-md127')).toBeTruthy();
  });

  it('a drive with data shows what is on it, and is erased only after the tick', async () => {
    const server = storageServer(withStick);
    await open(server);
    expect(textOf('line-sda')).toBe('USB · 29 GiB · exFAT · „FOTOS“');
    expect(await menu('sda')).toEqual([t.drvDetails, `${t.drvMount} …`, `${t.drvFormat} …`]);
    await click('do-format');
    expect(textOf('storage-target')).toContain('„FOTOS“');
    expect((screen.getByTestId('storage-fs') as HTMLSelectElement).value).toBe('exfat');
    const confirm = screen.getByTestId('storage-confirm') as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
    await click('storage-erase');
    expect(confirm.disabled).toBe(false);
    await fireEvent.click(confirm);
    await vi.waitFor(() => expect(server.sent[0]).toMatchObject({ action: 'format', erase: true, fs: 'exfat', name: 'fotos' }));
  });

  it('mounts an existing file system with a name made from its label', async () => {
    const server = storageServer(withStick);
    await open(server);
    await click('mount-sda');
    expect((screen.getByLabelText(t.drvName) as HTMLInputElement).value).toBe('fotos');
    expect(screen.queryByTestId('storage-warning')).toBeNull();
    await click('storage-confirm');
    await vi.waitFor(() => expect(server.sent).toEqual([{ action: 'mount', id: 'e'.repeat(32), name: 'fotos' }]));
  });

  it('unmounts what Oarfish mounted; a refusal is said', async () => {
    const server = storageServer(mountedStick, mountedStick, 'volume_in_use', []);
    await open(server, (m) => (m.storage = [...m.storage, stickUse]));
    expect(textOf('tile-smart')).toContain(t.drvSmartNone);
    expect(within(screen.getByTestId('active')).getByText('/mnt/fotos')).toBeTruthy();
    expect(await menu('sda')).toEqual([t.drvDetails, t.drvUnmount]);
    vi.useFakeTimers();
    await click('do-unmount');
    await vi.advanceTimersByTimeAsync(2200);
    expect(server.sent).toEqual([{ action: 'unmount', id: 'e'.repeat(32) }]);
    expect(screen.getByRole('alert').textContent).toContain(de['drvErr.volume_in_use']);
  });

  it('a mirror: at least two drives, its size, the sentence about the backup', async () => {
    const server = storageServer(withStick);
    await open(server);
    await click('new-array');
    const confirm = screen.getByTestId('storage-confirm') as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
    await click('pick-nvme0n1');
    await click('pick-nvme1n1');
    expect(textOf('storage-target')).toBe('RAID 1 · 119 GiB');
    expect(screen.getByText(t.drvNoBackup)).toBeTruthy();
    expect([...(screen.getByTestId('storage-fs') as HTMLSelectElement).options].map((o) => o.value)).toEqual(['ext4', 'btrfs', 'xfs']);
    await fireEvent.click(confirm);
    await vi.waitFor(() => expect(server.sent[0]).toEqual({ action: 'array_create', level: 'raid1', drives: ['a'.repeat(32), 'b'.repeat(32)], name: 'daten', fs: 'ext4', erase: false }));
  });

  it('an array with its members, its use and its alignment from the live data', async () => {
    await open(storageServer(mirrored), (m) => {
      m.storage = [...m.storage, arrayUse];
      m.arrays = [liveMirror()];
    });
    expect(textOf('array-md127')).toContain('daten RAID 1 Synchron ext4 · /mnt/daten');
    // Usable: the array once, not its two drives.
    const others = metricsWith(() => {}).storage.reduce((n, x) => n + x.total_bytes, 0);
    expect(textOf('tile-capacity')).toContain(sizeText(others + arrayUse.total_bytes));
    expect(textOf('drive-nvme0n1')).toContain('Im Array · daten');
    expect(textOf('drive-nvme0n1')).toContain('18 %');
    FakeEventSource.last.open();
    FakeEventSource.last.send('metrics', snapshotAt(2, (s) => (s.arrays = [liveMirror({ sync: 'resync', sync_percent: 37.5 })])));
    await vi.waitFor(() => expect(textOf('array-md127')).toMatch(/Abgleich 3[78] %/));
    await click('tab-arrays');
    // The actions are buttons on the array; replacing is there when a drive is missing.
    const actions = () => [...screen.getByTestId('actions-md127').querySelectorAll('button')].map((b) => b.textContent!.trim());
    expect(actions()).toEqual([t.drvUnmount, t.drvCheck, `${t.drvReformat} …`, `${t.drvDissolve} …`]);
    // A resync runs: nothing to check now.
    expect((screen.getByTestId('check-md127') as HTMLButtonElement).disabled).toBe(true);
  });

  it('an array that does not run stands with what is not available and counts nowhere', async () => {
    await open(storageServer(lost, lost, 'success', []), (m) => {
      m.storage = [...m.storage, arrayUse];
      m.arrays = [liveMirror()];
    });
    expect(textOf('active')).toBe(`${t.drvActive} 0 ${t.drvActiveNone}`);
    expect(textOf('off')).toContain(`${t.drvOff} 2`);
    expect(textOf('off')).toContain(t.drvArrayOff);
    expect(textOf('off')).not.toContain('GiB belegt');
    expect(textOf('tile-arrays')).toContain(t.drvArraysNone);
    const others = metricsWith(() => {}).storage.reduce((n, x) => n + x.total_bytes, 0);
    expect(textOf('tile-capacity')).toContain(sizeText(others));
  });

  it('a missing member: the state, the replacement, dissolving', async () => {
    const server = storageServer(degraded, mirrored, 'success', [health({ warning: true, life_percent: 4 })]);
    await open(server, (m) => (m.arrays = [liveMirror({ degraded: 1 })]));
    expect(textOf('array-md127')).toContain(t.drvArrayDegraded);
    expect(textOf('tile-smart')).toContain(t.drvSmartOne);
    expect(textOf('line-nvme0n1')).toContain(t.drvSmartWarning);
    expect(textOf('off')).toContain(de['drvReason.no_medium']);
    await click('tab-arrays');
    await click('replace-md127');
    // The only drive that fits is chosen.
    await click('storage-confirm');
    await vi.waitFor(() => expect(server.sent[0]).toEqual({ action: 'array_add', id: 'f'.repeat(32), drives: ['b'.repeat(32)], erase: false }));
  });

  it('dissolving says that the data is lost', async () => {
    const server = storageServer(mirrored);
    await open(server, (m) => (m.arrays = [liveMirror()]));
    await click('tab-arrays');
    await click('dissolve-md127');
    expect(textOf('storage-warning')).toBe(t.drvDissolveWarning);
    await click('storage-confirm');
    await vi.waitFor(() => expect(server.sent[0]).toEqual({ action: 'array_remove', id: 'f'.repeat(32) }));
  });

  it('checks a mirror: start, progress, stop, and what was found', async () => {
    const checked: DriveList = { ...mirrored, arrays: [{ ...mirrored.arrays[0]!, check: { at: 1798200000, done: true, errors: 0 } }] };
    const server = storageServer(mirrored, checked);
    await open(server, (m) => (m.arrays = [liveMirror()]));
    await click('tab-arrays');
    expect(textOf('manage-md127')).toContain(t.drvCheckNone);
    await click('check-md127');
    await vi.waitFor(() => expect(server.sent[0]).toEqual({ action: 'array_check', id: 'f'.repeat(32) }));
    FakeEventSource.last.open();
    FakeEventSource.last.send('metrics', snapshotAt(2, (s) => (s.arrays = [liveMirror({ sync: 'check', sync_percent: 25 })])));
    await vi.waitFor(() => expect(textOf('array-md127')).toMatch(/Wird geprüft 25 %/));
    await vi.waitFor(() => expect(screen.getByTestId('check-stop-md127')).toBeTruthy());
    // When the live data says that it is over, the list is read again.
    FakeEventSource.last.send('metrics', snapshotAt(3, (s) => (s.arrays = [liveMirror()])));
    await vi.waitFor(() => expect(textOf('manage-md127')).toContain('keine Abweichungen'), { timeout: 5000 });
  });

  it('formats an array again only after the tick, keeping its name', async () => {
    const server = storageServer(mirrored);
    await open(server, (m) => (m.arrays = [liveMirror()]));
    await click('tab-arrays');
    await click('reformat-md127');
    expect((screen.getByLabelText(t.drvName) as HTMLInputElement).value).toBe('daten');
    expect([...(screen.getByTestId('storage-fs') as HTMLSelectElement).options].map((o) => o.value)).toEqual(['ext4', 'btrfs', 'xfs']);
    const confirm = screen.getByTestId('storage-confirm') as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
    await click('storage-erase');
    await fireEvent.click(confirm);
    await vi.waitFor(() => expect(server.sent[0]).toEqual({ action: 'array_format', id: 'f'.repeat(32), name: 'daten', fs: 'ext4', erase: true }));
  });

  it('missing programs are offered; a system without RAID says so', async () => {
    const server = storageServer({ ...withStick, raid: 'missing', smart: 'missing' });
    await open(server);
    expect(screen.queryByTestId('new-array')).toBeNull();
    await click('install-raid');
    expect(textOf('storage-target')).toBe(t.drvInstallRaid);
    await click('storage-cancel');
    await click('install-smart');
    await click('storage-confirm');
    await vi.waitFor(() => expect(server.sent[0]).toEqual({ action: 'tool_install', tool: 'smart' }));
    cleanup();
    await open(storageServer({ ...emptyDrives, raid: 'unsupported' }));
    expect(textOf('no-raid')).toBe(t.drvRaidUnsupported);
    expect(screen.queryByTestId('install-raid')).toBeNull();
  });

  it('reload asks the drives again; opening the page does not', async () => {
    const urls = await open(storageServer(emptyDrives));
    expect(urls.filter((u) => u.startsWith('/api/v1/storage'))).toEqual(['/api/v1/storage', '/api/v1/storage/health']);
    await click('reload');
    await vi.waitFor(() => expect(urls).toContain('/api/v1/storage/health?fresh=1'));
  });

  it('the details show what the drive reported and nothing else', async () => {
    await open(storageServer(emptyDrives));
    await menu('nvme1n1');
    await click('do-details');
    const text = textOf('storage-dialog')!;
    expect(text).toContain('Demo NVMe 128');
    expect(text).toContain('87 %');
    expect(text).not.toContain(t.drvHours);
  });

  it('the keyboard works the menu', async () => {
    await open(storageServer(emptyDrives));
    const button = screen.getByTestId('menu-nvme0n1');
    button.focus();
    await fireEvent.keyDown(button, { key: 'ArrowDown' });
    await vi.waitFor(() => expect(document.activeElement?.textContent?.trim()).toBe(t.drvDetails));
    await fireEvent.keyDown(document.activeElement!, { key: 'End' });
    expect(document.activeElement?.textContent?.trim()).toBe(`${t.drvFormat} …`);
    await fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
    expect(screen.queryByRole('menu')).toBeNull();
    expect(document.activeElement).toBe(button);
  });

  it('speaks English', async () => {
    setLang('en');
    await open(storageServer(emptyDrives));
    expect(screen.getByRole('heading', { level: 2, name: en.drvFree })).toBeTruthy();
    expect(screen.getByTestId('format-nvme0n1').textContent).toBe(en.drvFormat);
  });

  it('a root side without the operations: the read-only page and one line', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify(url === '/api/v1/storage' ? overview(null, { reason: 'needs_component_set' }) : metricsWith(() => {})))));
    render(Storage);
    expect((await screen.findByTestId('drives-notice')).textContent).toContain(de.drvReason_needs_component_set);
    expect(screen.getByTestId('fs-/')).toBeTruthy();
  });
});

describe('the rules', () => {
  it('names', () => {
    expect(['daten', 'a1', 'abcdefghijk'].every(validName)).toBe(true);
    expect(['', '1a', 'Daten', 'a-b', 'abcdefghijkl', '../x'].some(validName)).toBe(false);
    expect(proposeName('Müll & Fotos 2024', emptyDrives)).toBe('muellfotos2');
    expect(proposeName('日本', emptyDrives)).toBe('daten');
    expect(proposeName('', mirrored)).toBe('daten2');
  });

  it('the default file system', () => {
    const all = ['ext4', 'exfat', 'btrfs'];
    expect(fsChoices(all, drive({}))).toEqual(['ext4', 'exfat', 'btrfs']);
    expect(fsChoices(all, drive({ kind: 'usb' }))[0]).toBe('exfat');
    expect(fsChoices(all, null)).toEqual(['ext4', 'btrfs']);
  });

  it('a drive in use by the system is named as such', () => {
    const d: Drive = drive({ state: 'busy', reason: 'held' });
    const h: Health | undefined = undefined;
    expect(driveLine(d, h)).toBe(`${de['drvReason.held']} · NVME · 119 GiB`);
    expect(goodHealth).toHaveLength(2);
    const list: DriveList = mirrored;
    expect(arrayState({ ...list.arrays[0]!, active: false }, null).text).toBe(t.drvArrayOff);
    expect(volume({}).mount).toBe('');
    expect(piSnapshot.arrays).toBeUndefined();
  });
});

describe('a failing drive (ADR 0018 A4)', () => {
  it('two drives that stop at once: what is wrong, what to do, and the log', async () => {
    await open(storageServer(broken, broken, 'success', []), (m) => (m.arrays = [liveMirror({ state: 'broken', degraded: 1 })]));
    const box = within(screen.getByTestId('problem-md127'));
    expect(box.getByRole('heading', { level: 2 }).textContent).toBe(fmt('drvBrokenTitle', { name: 'daten' }));
    expect(textOf('problem-md127')).toContain('nvme0n1, nvme1n1');
    expect(box.getByText(t.drvCheckConnection)).toBeTruthy();
    expect(box.queryByRole('listitem')).toBeNull();
    // Nothing that could lose the data is offered here.
    expect(screen.queryByTestId('problem-replace')).toBeNull();
    const log = screen.getByTestId('problem-log') as HTMLDetailsElement;
    expect(log.open).toBe(false);
    expect(log.textContent).toContain(fmt('drvLog', { count: 5 }));
    expect(log.querySelector('pre')!.textContent).toContain('nvme nvme1: Disabling device after reset failure: -19');
    expect(textOf('array-md127')).toContain(t.drvArrayBroken);
    await click('tab-arrays');
    expect(screen.queryByTestId('replace-md127')).toBeNull();
    // The drives are told of once, not a second time each.
    expect(screen.queryByTestId('problem-nvme0n1')).toBeNull();
  });

  it('can be folded and closed; a line stays, and the next failure is shown in full', async () => {
    const live = (m: MetricsResponse) => (m.arrays = [liveMirror({ state: 'broken', degraded: 1 })]);
    await open(storageServer(broken, broken, 'success', []), live);
    const fold = screen.getByTestId('problem-fold');
    expect(fold.getAttribute('aria-expanded')).toBe('true');
    await fireEvent.click(fold);
    expect(fold.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByText(t.drvCheckConnection)).toBeNull();
    expect(textOf('problem-md127')).toContain(fmt('drvBrokenTitle', { name: 'daten' }));
    await click('problem-close');
    expect(screen.queryByTestId('problem-md127')).toBeNull();
    expect(textOf('hidden-md127')).toContain(fmt('drvBrokenTitle', { name: 'daten' }));
    await vi.waitFor(() => expect(document.activeElement?.textContent).toBe(t.skShow));

    // Kept for the next visit.
    cleanup();
    await open(storageServer(broken, broken, 'success', []), live);
    expect(screen.queryByTestId('problem-md127')).toBeNull();
    // A later failure of the same array is another one.
    cleanup();
    const later = { ...broken, faults: broken.faults!.map((f) => ({ ...f, at: f.at + 3600 })) };
    await open(storageServer(later, later, 'success', []), live);
    expect(screen.getByText(t.drvCheckConnection)).toBeTruthy();

    cleanup();
    await open(storageServer(broken, broken, 'success', []), live);
    await fireEvent.click(within(screen.getByTestId('hidden-md127')).getByRole('button'));
    expect(screen.getByText(t.drvCheckConnection)).toBeTruthy();
    // Nothing wrong any more: nothing is kept.
    await click('problem-close');
    cleanup();
    await open(storageServer(mirrored));
    await vi.waitFor(() => expect(localStorage.getItem('oarfish.driveAlerts')).toBeNull());
  });

  it('a missing drive can be replaced from the alert', async () => {
    await open(storageServer(degraded), (m) => (m.arrays = [liveMirror({ degraded: 1 })]));
    expect(textOf('problem-md127')).toContain(t.drvMissingText);
    expect(screen.queryByTestId('problem-log')).toBeNull();
    // An empty card reader is no fault.
    expect(screen.queryByTestId('problem-sdb')).toBeNull();
    await click('problem-replace');
    expect(screen.getByTestId('storage-confirm')).toBeTruthy();
  });

  it('single drives: gone, back again, failed accesses; a healthy page shows nothing', () => {
    const fault = (kind: string, device: string) => ({ at: 1767225600, kind, device, text: `${kind} <b>` });
    const ids = (l: DriveList) => driveProblems(l, piSnapshot).map((p) => [p.id, p.tone, p.title]);
    expect(ids(withStick)).toEqual([]);
    expect(ids({ ...withStick, faults: [fault('down', 'nvme0n1'), fault('io', 'sda'), fault('io', 'sdz')] })).toEqual([
      ['nvme0n1', 'warning', fmt('drvAwayTitle', { drive: 'nvme0n1' })],
      ['sda', 'warning', fmt('drvIoTitle', { drive: 'sda' })],
    ]);
    expect(ids({ ...emptyDrives, drives: [drive({ state: 'failed', reason: 'no_medium', size: 0 })], faults: [fault('lost', 'nvme0n1')] })).toEqual([['nvme0n1', 'critical', fmt('drvSilentTitle', { drive: 'nvme0n1' })]]);
    // While the mirror is built anew the alert has done its work.
    expect(driveProblems(degraded, { ...piSnapshot, arrays: [liveMirror({ degraded: 1, sync: 'recover' })] })).toEqual([]);
  });
});
