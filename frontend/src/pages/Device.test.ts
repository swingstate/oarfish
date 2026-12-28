import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/svelte';
import Device from './Device.svelte';
import { FakeEventSource } from '../lib/eventsource.fake';
import { genericMetrics, piMetrics, sixDrives, threeDrives } from '../lib/metrics.fixtures';
import { genericArm64, piZero2W, unsupportedX86 } from '../lib/device.fixtures';
import { hostFixture } from '../lib/host.fixtures';
import { fmt, msg, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';

beforeEach(() => {
  FakeEventSource.reset();
  vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

// The page Hardware reads /api/v1/device, the live values, and in its Diagnose card /api/v1/host.
function stubDevice(body: unknown, status = 200, host: unknown = hostFixture, metrics: unknown = body === genericArm64 ? genericMetrics : piMetrics) {
  const fetchFn = vi.fn().mockImplementation((url: string) =>
    Promise.resolve(
      url === '/api/v1/host'
        ? new Response(JSON.stringify(host))
        : url === '/api/v1/processes'
          ? new Response(JSON.stringify({ schema_version: 1, processes: [{ name: 'oarfish', cpu_percent: 0.6, memory_bytes: 23 * 1048576 }] }))
        : url === '/api/v1/metrics'
          ? new Response(JSON.stringify(metrics))
          : new Response(JSON.stringify(body), { status }),
    ),
  );
  vi.stubGlobal('fetch', fetchFn);
  return fetchFn;
}

const deviceCalls = (fetchFn: ReturnType<typeof vi.fn>) => fetchFn.mock.calls.filter((c) => c[0] === '/api/v1/device').length;

describe('Gerät page: installed memory (task N0)', () => {
  const row = () => screen.getByTestId('memory').textContent?.replace(/\s+/g, ' ').trim();

  it('says the installed size where the board profile knows it, in German and English', async () => {
    stubDevice(piZero2W);
    const { unmount } = render(Device);
    await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0');
    expect(row()).toBe('512 MiB (406 MiB nutzbar)');
    unmount();
    setLang('en');
    try {
      stubDevice(piZero2W);
      render(Device);
      await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0');
      expect(row()).toBe('512 MiB (406 MiB usable)');
      expect(screen.getByText(fmt('limitationMemoryInstalled', { installed: '512 MiB' }))).toBeTruthy();
    } finally {
      setLang('de');
    }
  });

  it('shows only the usable memory for a board without the value, and never a size rounded from it', async () => {
    stubDevice(genericArm64);
    render(Device);
    await screen.findByText('Synthetic Board A1');
    expect(row()).toBe('7970 MiB');
    expect(screen.queryByText(/8192 MiB|(?<![,.\d])8 GiB/)).toBeNull();
  });

  it('keeps "etwa" in the limitation when the size is not known (a service before task N0)', async () => {
    const old = structuredClone(piZero2W);
    delete old.hardware.memory_installed_bytes;
    stubDevice(old);
    render(Device);
    await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0');
    expect(row()).toBe('406 MiB');
    expect(screen.getByText('Etwa 512 MiB Arbeitsspeicher')).toBeTruthy();
  });

  it('shows the installed size with an unknown total, without a note', async () => {
    const d = structuredClone(piZero2W);
    d.hardware.memory_total_bytes = null;
    stubDevice(d);
    render(Device);
    await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0');
    expect(row()).toBe('512 MiB');
  });
});

describe('Gerät page', () => {
  it('shows model, SoC, OS, kernel, sensors, boot medium and support for a Compatible Raspberry Pi', async () => {
    stubDevice(piZero2W);
    render(Device);

    expect(await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0')).toBeTruthy();
    expect(screen.getByRole('heading', { level: 1, name: t.deviceTitle })).toBeTruthy();
    expect(screen.getByText('BCM2837')).toBeTruthy();
    expect(screen.getByText('Debian GNU/Linux 13 (trixie)')).toBeTruthy();
    expect(screen.getByText('6.18.50+rpt-rpi-v8')).toBeTruthy();
    // Task N0: the installed size from the board profile, the usable memory as a note.
    expect(screen.getByTestId('memory').textContent?.replace(/\s+/g, ' ').trim()).toBe('512 MiB (406 MiB nutzbar)');
    expect(screen.getByTestId('cpu-temperature').textContent).toContain('43,3 °C');
    expect(screen.getByTestId('cpu-temperature').textContent).toContain(t.tempNormal);
    expect(screen.getByText(t['bootMedium.mmc'])).toBeTruthy();
    expect((await screen.findByText(new RegExp(msg('adapter.raspberry_pi_os')))).textContent).toContain(t.fieldOsAdapter);
    expect(screen.getByTestId('cpu-model').textContent).toContain('4× Cortex-A53 · 1,0 GHz');
    expect(screen.getByTestId('board-picture').getAttribute('src')).toContain('raspberry-pi-zero-2-w');

    // Supportstatus: tier and its explanation, with the known limitations.
    expect(screen.getByTestId('tier').textContent).toBe(t['tier.compatible']);
    expect(screen.getByText(t['support.compatible.profile_not_verified'])).toBeTruthy();
    // Task N0: with the installed size known the limitation says it without "etwa".
    expect(screen.getByText('512 MiB Arbeitsspeicher')).toBeTruthy();
    expect(screen.queryByText(t['limitation.memory_512mb'])).toBeNull();
    expect(t['limitation.memory_512mb']).toBe('Etwa 512 MiB Arbeitsspeicher'); // binary unit like the rest of the UI
    // How much was tested is no limitation (D-C177): the memory is the only one.
    expect(screen.getByText('512 MiB Arbeitsspeicher').closest('ul')?.children.length).toBe(1);
    // It is never presented as verified, and it is not generic mode.
    expect(screen.queryByText(t['tier.verified'])).toBeNull();
    expect(screen.queryByText(t['tier.generic'])).toBeNull();
  });

  it('lists every capability with its state, and keeps the list behind a disclosure', async () => {
    stubDevice(genericArm64);
    render(Device);
    await screen.findByText('Synthetic Board A1');

    const items = document.querySelectorAll('.checks li');
    expect(items.length).toBe(genericArm64.capabilities.length);
    const journald = Array.from(items).find((li) => li.textContent?.includes(t['capability.journald']))!;
    expect(journald.getAttribute('data-available')).toBe('false');
    expect(within(journald as HTMLElement).getByText(t.capUnavailable)).toBeTruthy();
    expect(within(journald as HTMLElement).getByText(t['capabilityReason.not_found'], { exact: false })).toBeTruthy();
    expect(journald.textContent).toContain('/run/systemd/journal/socket');
    // The whole card is closed by default; its head says how many are there.
    const details = journald.closest('details')!;
    expect(details.open).toBe(false);
    const available = genericArm64.capabilities.filter((c) => c.available).length;
    expect(details.querySelector('summary')!.textContent).toContain(fmt('diagChecks', { available, total: genericArm64.capabilities.length }));
  });

  it('shows Generic Mode with a clear notice, unknown values, and no board-specific action', async () => {
    stubDevice(genericArm64);
    render(Device);
    await screen.findByText('Synthetic Board A1');

    expect(screen.getByTestId('tier').textContent).toBe(t['tier.generic']);
    expect(screen.getByTestId('support-text').textContent).toBe(t['support.generic.no_board_profile']);
    expect(screen.getByText(t['limitation.generic_mode'])).toBeTruthy();
    // Unknown values are labelled, not blank.
    expect(screen.getAllByText(t.unknownValue).length).toBeGreaterThan(0);
    expect(screen.getByTestId('cpu-temperature').textContent?.trim()).toBe(t.unavailableValue);
    expect(t['bootMedium.unknown']).toBe(t.unknownValue); // boot medium "unknown" is one of the labelled unknowns
    // There is no control; nothing can change the board.
    expect(screen.queryAllByRole('button')).toHaveLength(0);
    expect(document.querySelector('[data-board-action]')).toBeNull();
  });

  it('shows Unsupported with a diagnostic hint', async () => {
    stubDevice(unsupportedX86);
    render(Device);
    await screen.findByText(t['tier.unsupported']);

    expect(screen.getByTestId('support-text').textContent).toBe(t['support.unsupported.not_arm64']);
    expect(screen.getByText('amd64')).toBeTruthy();
    expect(screen.queryAllByRole('button')).toHaveLength(0);
  });

  it('shows an error and can retry when the API is not reachable', async () => {
    let first = true;
    const fetchFn = vi.fn().mockImplementation((url: string) => {
      if (url === '/api/v1/device' && first) {
        first = false;
        return Promise.reject(new TypeError('offline'));
      }
      return Promise.resolve(new Response(JSON.stringify(url === '/api/v1/host' ? hostFixture : piZero2W)));
    });
    vi.stubGlobal('fetch', fetchFn);
    render(Device);

    expect((await screen.findByRole('alert')).textContent).toContain(t.deviceError);
    await fireEvent.click(screen.getByRole('button', { name: t.deviceReload }));
    expect(await screen.findByText('Raspberry Pi Zero 2 W Rev 1.0')).toBeTruthy();
    expect(deviceCalls(fetchFn)).toBe(2);
  });

  it('shows a value the translations do not know as its key, not blank', async () => {
    stubDevice({ ...piZero2W, support: { ...piZero2W.support, limitations: ['brand_new_limitation'] } });
    render(Device);
    expect(await screen.findByText('limitation.brand_new_limitation')).toBeTruthy();
  });

  it('shows every drive on its own when there is more than one, and no sum', async () => {
    stubDevice(piZero2W, 200, hostFixture, { ...piMetrics, disk_io: threeDrives });
    render(Device);
    const rows = [...(await screen.findByTestId('io-drives')).children].map((x) => x.textContent?.replace(/\s+/g, ' ').trim());
    expect(rows).toHaveLength(3);
    expect(rows[1]).toMatch(/^nvme0n1 31 % ↓ lesen↓ 12,0 MiB\/s ↑ schreiben↑ 1,0 MiB\/s$/);
    expect(screen.queryByTestId('io-read')).toBeNull();
    expect(screen.queryByTestId('io-sum')).toBeNull();
  });

  it('gives a drive one line from four drives on, with the rates of all drives below', async () => {
    const four = { ...sixDrives, drives: sixDrives.drives!.slice(0, 4) };
    stubDevice(piZero2W, 200, hostFixture, { ...piMetrics, disk_io: four });
    render(Device);
    const rows = [...(await screen.findByTestId('io-drives')).children].map((x) => x.textContent?.replace(/\s+/g, ' ').trim());
    expect(rows).toHaveLength(4);
    expect(rows[1]).toMatch(/^nvme0n1 31 %$/);
    expect(screen.getByTestId('io-sum').textContent?.replace(/\s+/g, ' ').trim()).toMatch(/^↓ lesen 12,5 MiB\/s ↑ schreiben 2,1 MiB\/s$/);
  });

  it('shows the cores, the cache, the drives, the busiest processes, and the container engines only in the diagnostics', async () => {
    const host = structuredClone(hostFixture);
    host.kinds.find((k) => k.kind === 'container_engine')!.facts = [{ ref: 'podman', state: 'inactive', version: '5.6.2' }];
    stubDevice(piZero2W, 200, host);
    render(Device);

    expect((await screen.findByTestId('cores')).children).toHaveLength(4);
    expect(screen.getByTestId('cache').textContent).toContain('63,0 MiB');
    expect(screen.getByTestId('io-read').textContent).toBe('512,0 KiB/s');
    expect((await screen.findByTestId('processes')).textContent).toContain('oarfish');
    const engine = await screen.findByText(/Podman/i);
    expect(engine.closest('details')).toBeTruthy();
    expect(document.querySelector('#os-heading')!.parentElement!.textContent).not.toMatch(/Podman/i);
  });

  it('draws the neutral board for a profile without a drawing', async () => {
    stubDevice(genericArm64);
    render(Device);
    expect((await screen.findByTestId('board-picture')).getAttribute('src')).toContain('generic-arm64');
  });

  it('shows the load of the moment from the live values, and closes the stream with the page', async () => {
    stubDevice(piZero2W);
    const { unmount } = render(Device);
    const now = await screen.findByTestId('load-now');
    expect(within(now).getByRole('region', { name: t.cpuHeading })).toBeTruthy();
    expect(within(now).getByRole('region', { name: t.memHeading })).toBeTruthy();
    expect(screen.getByTestId('cpu-usage').textContent).toContain('%');
    expect(FakeEventSource.instances).toHaveLength(1);
    unmount();
    expect(FakeEventSource.last.closed).toBe(true);
  });
});

describe('Gerät page: fan, sensors and power (step HW1)', () => {
  const withBoard = (sensors: string[]) => ({ ...piZero2W, profile: { ...piZero2W.profile, sensors, supply_required_milliamps: 5000 } });
  const live = {
    ...piMetrics,
    fans: [{ id: 'hwmon4', rpm: 3115, percent: 29, starts_at_celsius: 50 }],
    power: { undervoltage: false, supply_max_milliamps: 3000, clock_battery_millivolts: 0 },
  };
  const stub = (device: unknown, metrics: unknown) =>
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation((url: string) =>
        Promise.resolve(new Response(JSON.stringify(url === '/api/v1/metrics' ? metrics : url === '/api/v1/host' ? hostFixture : device))),
      ),
    );
  const text = (id: string) => screen.getByTestId(id).textContent?.replace(/\s+/g, ' ').trim();

  it('shows fan, weak supply, no undervoltage and a missing clock battery', async () => {
    stub(withBoard(['cpu_temperature', 'undervoltage']), live);
    render(Device);
    await screen.findByTestId('sensors');
    expect(text('fan-hwmon4')).toContain('3.115 U/min · 29 %');
    expect(text('psu')).toContain(fmt('psuAmps', { amps: '3' }));
    expect(text('psu')).toContain(fmt('psuWeak', { amps: '5' }));
    expect(text('undervoltage')).toContain(t.undervoltageNo);
    expect(text('clock-battery')).toContain(t.clockBatteryNone);
  });

  it('has no card for the processor temperature alone', async () => {
    stub(piZero2W, piMetrics);
    render(Device);
    await screen.findByTestId('load-now');
    expect(screen.queryByTestId('sensors')).toBeNull();
  });

  it('says nothing about undervoltage where the profile names no monitor', async () => {
    stub(withBoard(['cpu_temperature']), live);
    render(Device);
    await screen.findByTestId('sensors');
    expect(screen.queryByTestId('undervoltage')).toBeNull();
  });
});

describe('Gerät page: board profile list (ADR 0026 A1)', () => {
  it('shows no list and no way to change it', async () => {
    stubDevice({ ...piZero2W, profile_list: { number: 3, skipped: 1 } });
    render(Device);
    const card = (await screen.findByTestId('board-picture')).closest('section.card') as HTMLElement;
    expect(within(card).queryAllByRole('button')).toEqual([]);
    expect(card.querySelector('input')).toBeNull();
  });
});
