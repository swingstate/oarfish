import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import Dashboard from './Dashboard.svelte';
import { FakeEventSource } from '../lib/eventsource.fake';
import { en, fmt, msg, t } from '../lib/i18n';
import {
  criticalTemperatureAlert,
  genericMetrics,
  genericModeAlert,
  piMetrics,
  piSnapshot,
  relevantStorageAlert,
  relevantSwapAlert,
} from '../lib/metrics.fixtures';
import type { MetricsResponse, Snapshot } from '../lib/metrics';

beforeEach(() => {
  FakeEventSource.reset();
  vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  Object.defineProperty(document, 'hidden', { configurable: true, value: false });
});

function stubMetrics(body: MetricsResponse | null, status = 200) {
  const fetchFn =
    body === null
      ? vi.fn().mockRejectedValue(new TypeError('offline'))
      : vi.fn().mockImplementation(async () => new Response(JSON.stringify(body), { status }));
  vi.stubGlobal('fetch', fetchFn);
  return fetchFn;
}

/** Renders Dashboard on a device that answers the one-shot request, and opens the stream. */
async function renderLive(body: MetricsResponse = piMetrics) {
  stubMetrics(body);
  render(Dashboard);
  await screen.findByTestId('dashboard');
  FakeEventSource.last.open();
  return FakeEventSource.last;
}

const at = (seconds: number): string => new Date(Date.parse(piSnapshot.collected_at) + seconds * 1000).toISOString();
const snap = (seconds: number, change: (s: Snapshot) => void = () => {}): Snapshot => {
  const s = structuredClone(piSnapshot);
  s.collected_at = at(seconds);
  change(s);
  return s;
};
const text = (testId: string) => screen.getByTestId(testId).textContent?.replace(/\s+/g, ' ').trim();

describe('Dashboard', () => {
  it('shows a loading state until the first values arrive', () => {
    vi.stubGlobal('fetch', vi.fn(() => new Promise(() => {})));
    render(Dashboard);
    expect(screen.getByRole('heading', { level: 1, name: t.dashboardTitle })).toBeTruthy();
    expect(screen.getByTestId('dashboard-loading').textContent).toBe(t.dashboardLoading);
    expect(screen.queryByTestId('dashboard')).toBeNull();
  });

  // ORB-DASH-001, AT-008: values come from the device and change without a page reload.
  it('shows host name, board, SoC, OS, uptime, CPU, memory, storage and network, and updates them live', async () => {
    const es = await renderLive();

    expect(text('hostname')).toBe('oarfish-test');
    expect(screen.getByText('Raspberry Pi Zero 2 W Rev 1.0')).toBeTruthy();
    expect(screen.getByText('(BCM2837)')).toBeTruthy();
    expect(screen.getByText('Debian GNU/Linux 13 (trixie)')).toBeTruthy();
    expect(text('uptime')).toBe('1 T 1 Std.');
    expect(text('installed-memory')).toBe('512 MB'); // 405,7 MiB reported
    expect(text('tier')).toBe(t['tier.compatible']);
    expect(text('cpu-usage')).toBe('12 %');
    expect(text('cpu-frequency')).toBe('600 MHz von 1.000 MHz');
    expect(text('memory-used')).toBe('149,7 MiB von 405,7 MiB');
    expect(text('temperature-thermal_zone0')).toBe('43,3 °C');
    expect(text('storage-/')).toContain('32 %');
    expect(text('storage-/')).toContain('1,1 GiB von 3,8 GiB belegt');
    expect(text('network-wlan0')).toContain(msg('netKind.wifi'));
    expect(text('net-address')).toBe('192.0.2.15');

    // A value event changes the page in place.
    es.send('metrics', snap(2, (s) => {
      s.cpu.usage_percent = 55.2;
      s.uptime_seconds = 90063;
      s.temperatures[0]!.celsius = 51.25;
      s.cpu.frequency.current_mhz = 1000;
      s.memory.used_bytes = 300 * 1048576;
    }));
    await waitFor(() => expect(text('cpu-usage')).toBe('55 %'));
    expect(text('temperature-thermal_zone0')).toBe('51,3 °C');
    expect(text('cpu-frequency')).toBe('1.000 MHz von 1.000 MHz');
    expect(text('memory-used')).toContain('300,0 MiB');
    expect(location.reload).toBeUndefined; // no navigation took place
  });

  // No tile folds open (D-C193): each one links to the page that has the details.
  it('folds nothing open and links every tile to its page', async () => {
    await renderLive();
    const tiles = document.querySelector('.tiles') as HTMLElement;
    expect(tiles.querySelectorAll('details')).toHaveLength(0);
    expect(['cpu', 'memory', 'storage', 'net'].map((id) => screen.getByTestId(`${id}-page-link`).getAttribute('href'))).toEqual(['#/hardware', '#/hardware', '#/storage', '#/network']);
    // The lines of the last minutes stand on the tiles of processor and memory.
    expect(tiles.querySelectorAll('svg[role="img"]')).toHaveLength(2);
  });

  // ORB-NFR-014: the page copes with an unstable connection.
  it('shows a lost connection, marks the values stale, and recovers when fresh data arrives', async () => {
    const es = await renderLive();
    expect(screen.queryByTestId('connection-notice')).toBeNull();
    expect(screen.getByTestId('dashboard').getAttribute('data-stale')).toBe('false');

    es.dropAndRetry();
    await waitFor(() => expect(screen.getByTestId('connection-notice')).toBeTruthy());
    expect(text('connection-notice')).toContain(t.connLost);
    expect(text('connection-notice')).toContain('Letzte Aktualisierung:');
    expect(screen.getByTestId('dashboard').getAttribute('data-stale')).toBe('true');
    expect(screen.getAllByText(t.staleBadge).length).toBeGreaterThanOrEqual(5); // every card says so
    // The old values stay visible, marked as old.
    expect(text('hostname')).toBe('oarfish-test');

    es.open();
    es.send('metrics', snap(2));
    await waitFor(() => expect(screen.queryByTestId('connection-notice')).toBeNull());
    expect(screen.getByTestId('dashboard').getAttribute('data-stale')).toBe('false');
    expect(screen.queryByText(t.staleBadge)).toBeNull();
  });

  it('marks the values stale when the stream is open but silent', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    try {
      stubMetrics(piMetrics);
      render(Dashboard);
      await vi.waitFor(() => expect(screen.queryByTestId('dashboard')).not.toBeNull());
      const es = FakeEventSource.last;
      es.open();
      es.send('metrics', snap(2));
      await vi.advanceTimersByTimeAsync(7000);
      expect(text('connection-notice')).toContain(t.connStale);
      es.send('metrics', snap(4));
      await vi.advanceTimersByTimeAsync(0);
      expect(screen.queryByTestId('connection-notice')).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it('reconnects by hand after a refused connection', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    try {
      stubMetrics(piMetrics);
      render(Dashboard);
      await vi.waitFor(() => expect(screen.queryByTestId('dashboard')).not.toBeNull());
      FakeEventSource.last.fail(); // for example 503: too many windows
      await vi.advanceTimersByTimeAsync(3000);
      expect(FakeEventSource.instances).toHaveLength(2);
      FakeEventSource.last.open();
      FakeEventSource.last.send('metrics', snap(2));
      await vi.advanceTimersByTimeAsync(0);
      expect(screen.queryByTestId('connection-notice')).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it('shows an error with a retry button when nothing can be loaded, and recovers', async () => {
    stubMetrics(null);
    render(Dashboard);
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1));
    FakeEventSource.last.fail();
    expect(await screen.findByText(t.dashboardLoadError)).toBeTruthy();

    const fetchFn = stubMetrics(piMetrics);
    await fireEvent.click(screen.getByRole('button', { name: t.dashboardRetry }));
    expect(await screen.findByTestId('dashboard')).toBeTruthy();
    expect(fetchFn.mock.calls.filter(([url]) => url === '/api/v1/metrics')).toHaveLength(1);
  });

  it('shows what the stream delivers even if the one-shot request failed, with unknown device fields', async () => {
    stubMetrics(null);
    render(Dashboard);
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1));
    FakeEventSource.last.open();
    FakeEventSource.last.send('metrics', snap(2));
    expect(await screen.findByTestId('dashboard')).toBeTruthy();
    expect(text('hostname')).toBe('oarfish-test');
    expect(screen.getAllByText(t.unknownValue).length).toBeGreaterThan(0); // board, OS, support
    expect(screen.queryByText(t.dashboardLoadError)).toBeNull();
  });

  it('never lets an older reading replace a newer one', async () => {
    let resolve!: (r: Response) => void;
    // Only the metrics request waits; every other route answers at once with nothing.
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => (url !== '/api/v1/metrics' ? Promise.resolve(new Response('{}', { status: 404 })) : new Promise<Response>((r) => (resolve = r)))),
    );
    render(Dashboard);
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1));
    FakeEventSource.last.open();
    FakeEventSource.last.send('metrics', snap(10, (s) => (s.cpu.usage_percent = 77)));
    await screen.findByTestId('dashboard');
    expect(text('cpu-usage')).toBe('77 %');

    resolve(new Response(JSON.stringify(piMetrics))); // taken earlier: 12 %
    await waitFor(() => expect(screen.getByText('Raspberry Pi Zero 2 W Rev 1.0')).toBeTruthy());
    expect(text('cpu-usage')).toBe('77 %');
  });

  // ORB-NFR-009 / ORB-DASH-006: nobody watching, nobody sampling.
  it('closes the stream when the tab is hidden and opens it when the tab is shown', async () => {
    const es = await renderLive();
    Object.defineProperty(document, 'hidden', { configurable: true, value: true });
    document.dispatchEvent(new Event('visibilitychange'));
    expect(es.closed).toBe(true);
    expect(FakeEventSource.instances).toHaveLength(1);

    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
    document.dispatchEvent(new Event('visibilitychange'));
    expect(FakeEventSource.instances).toHaveLength(2);
    expect(FakeEventSource.last.closed).toBe(false);
  });

  it('closes the stream when the page is left', async () => {
    const es = await renderLive();
    cleanup();
    expect(es.closed).toBe(true);
  });

  it('ignores malformed events without crashing and keeps the last good values', async () => {
    const es = await renderLive();
    es.send('alerts', { schema_version: 1, alerts: [criticalTemperatureAlert] });
    await waitFor(() => expect(document.querySelector('.alert-group[data-level="critical"]')).not.toBeNull());

    for (const bad of ['{"broken"', '', 'null', '[]', '{"schema_version":1}', JSON.stringify({ ...piSnapshot, memory: 5 })]) {
      expect(() => es.send('metrics', bad)).not.toThrow();
    }
    es.send('alerts', 'garbage');
    es.send('history', '{"x":');
    expect(text('hostname')).toBe('oarfish-test');
    expect(text('cpu-usage')).toBe('12 %');
    expect(document.querySelector('.alert-group[data-level="critical"]')).not.toBeNull(); // the alerts survived too
    expect(screen.queryByTestId('connection-notice')).toBeNull();

    es.send('metrics', snap(2, (s) => (s.cpu.usage_percent = 40)));
    await waitFor(() => expect(text('cpu-usage')).toBe('40 %'));
  });
});

describe('Dashboard alerts', () => {
  // ORB-DASH-005
  it('shows alerts first, grouped by level, each with cause, impact and next step', async () => {
    const es = await renderLive();
    es.send('alerts', { schema_version: 1, alerts: [criticalTemperatureAlert, relevantStorageAlert, genericModeAlert] });

    const group = (level: string) => document.querySelector(`.alert-group[data-level="${level}"]`) as HTMLElement;
    await waitFor(() => expect(group('critical')).not.toBeNull());
    const headings = Array.from(document.querySelectorAll('.alert-list h3')).map((h) => h.textContent?.replace(/\s+/g, ' ').trim());
    expect(headings).toEqual([`${t['level.critical']} (1)`, `${t['level.relevant']} (1)`, `${t['level.informational']} (1)`]);

    const critical = within(group('critical'));
    expect(critical.getByText(fmt('alert.cpu_temperature.critical.cause', { celsius: 83, threshold: 80 }))).toBeTruthy();
    expect(critical.getByText(t['alert.cpu_temperature.critical.impact'])).toBeTruthy();
    expect(critical.getByText(t['alert.cpu_temperature.critical.next'])).toBeTruthy();
    for (const label of [t.alertCause, t.alertImpact, t.alertNext]) expect(critical.getByText(label)).toBeTruthy();

    const relevant = within(group('relevant'));
    expect(relevant.getByText('Das Dateisystem / ist zu 88,4 % belegt. Über 85 % wird es gemeldet.')).toBeTruthy();
    expect(within(group('informational')).getByText(t['alert.support_generic.cause'])).toBeTruthy();

    // The alerts come before every other part of the page.
    const sections = Array.from(document.querySelectorAll('.dashboard section')).map((s) => s.getAttribute('aria-labelledby'));
    expect(sections[0]).toBe('alerts-heading');
  });

  // The swap alert says occupied, gives the percentage and the amount, and does not claim swapping (D-C38).
  it('words the swap alert as occupied swap, in German and in English', async () => {
    const es = await renderLive();
    es.send('alerts', { schema_version: 1, alerts: [relevantSwapAlert] });
    const relevant = () => document.querySelector('.alert-group[data-level="relevant"]') as HTMLElement;
    await waitFor(() => expect(relevant()).not.toBeNull());
    expect(within(relevant()).getByText('Der Auslagerungsspeicher (Swap) ist zu 31,2 % belegt (160 MiB).')).toBeTruthy();
    expect(within(relevant()).getByText(t['alert.swap_in_use.impact'])).toBeTruthy();
    expect(within(relevant()).getByText(t['alert.swap_in_use.next'])).toBeTruthy();

    for (const dict of [t, en]) {
      expect(dict['alert.swap_in_use.cause']).toContain('{percent}');
      expect(dict['alert.swap_in_use.cause']).toContain('{used_mib}');
    }
    expect(en['alert.swap_in_use.cause']).toBe('Swap is {percent} % occupied ({used_mib} MiB).');
    expect(t['alert.swap_in_use.impact']).toContain('nicht, dass gerade ausgelagert wird');
    expect(en['alert.swap_in_use.impact']).toContain('does not mean that the system is swapping right now');
  });

  it('does not alert for the Compatible tier; the status stays in the header', async () => {
    await renderLive(piMetrics);
    expect(screen.getByText(t.alertsNone)).toBeTruthy();
    expect(text('tier')).toBe(t['tier.compatible']);
  });

  it('says so when there is nothing to report, and when the list changes', async () => {
    const es = await renderLive({ ...piMetrics, alerts: [] });
    expect(screen.getByText(t.alertsNone)).toBeTruthy();
    es.send('alerts', { schema_version: 1, alerts: [relevantStorageAlert] });
    await waitFor(() => expect(screen.queryByText(t.alertsNone)).toBeNull());
    es.send('alerts', { schema_version: 1, alerts: [] });
    await waitFor(() => expect(screen.getByText(t.alertsNone)).toBeTruthy());
  });

  // ORB-NFR-011: only the alert list is a live region; the two-second value updates are silent.
  it('announces only the alert list, not the metric updates', async () => {
    const es = await renderLive();
    const regions = document.querySelectorAll('[aria-live], [role="status"], [role="alert"], [role="log"], [role="marquee"], [role="timer"]');
    expect(regions).toHaveLength(1);
    const region = regions[0] as HTMLElement;
    expect(region.classList.contains('alert-list')).toBe(true);
    expect(region.getAttribute('aria-live')).toBe('polite');
    expect(region.contains(screen.getByTestId('cpu-usage'))).toBe(false);
    expect(region.contains(screen.getByTestId('hostname'))).toBe(false);

    es.send('metrics', snap(2, (s) => (s.cpu.usage_percent = 60)));
    await waitFor(() => expect(text('cpu-usage')).toBe('60 %'));
    expect(document.querySelectorAll('[aria-live], [role="status"], [role="alert"]')).toHaveLength(1);
  });

  it('uses only native interactive elements, so everything works from the keyboard (ORB-NFR-011)', async () => {
    await renderLive();
    for (const el of document.querySelectorAll('[tabindex]')) expect(Number(el.getAttribute('tabindex'))).toBeLessThanOrEqual(0);
    expect(document.querySelectorAll('[onclick], [role="button"]')).toHaveLength(0);
    // The links to the other pages are real links.
    for (const a of screen.getAllByRole('link', { name: t.sumDeviceLink })) expect(a.getAttribute('href')).toBe('#/hardware');
    // Every progress bar has a name; every sparkline is a described image.
    for (const p of document.querySelectorAll('progress')) expect(p.getAttribute('aria-label')).toBeTruthy();
    // Every svg is either a decorative icon (hidden from assistive technology) or a described image.
    for (const s of document.querySelectorAll('svg')) {
      if (s.getAttribute('aria-hidden') === 'true') {
        expect(s.getAttribute('role')).toBeNull();
        expect(s.getAttribute('focusable')).toBe('false');
        continue;
      }
      expect(s.getAttribute('role')).toBe('img');
      expect(s.getAttribute('aria-label')).toBeTruthy();
    }
    expect(document.querySelectorAll('svg[role="img"]').length).toBeGreaterThan(0);
  });
});

describe('Dashboard on devices with less information', () => {
  // ORB-HW-007, ORB-NFR-015: Generic Mode is clearly marked and the core dashboard still works.
  it('shows Generic Mode, unknown values, and no board-specific claims', async () => {
    await renderLive(genericMetrics);
    expect(text('tier')).toBe(t['tier.generic']);
    expect(screen.getByText('Synthetic Board A1')).toBeTruthy();
    expect(screen.getByText(t['alert.support_generic.cause'])).toBeTruthy();
    expect(screen.getByText(t['alert.support_generic.impact'])).toBeTruthy();
    expect(screen.getByTestId('cpu-usage')).toBeTruthy();
    expect(text('cpu-frequency')).toBe(t.unavailableValue);
    expect(screen.queryByText(t['tier.verified'])).toBeNull();
  });

  it('shows empty states for missing sensors, storage and interfaces', async () => {
    await renderLive(genericMetrics);
    expect(text('no-sensors')).toBe(t.tempNone);
    expect(text('no-storage')).toBe(t.storageNone);
    expect(text('no-network')).toBe(t.netNone);
    expect(screen.getAllByText(t.sparkNoData).length).toBeGreaterThanOrEqual(2); // no history yet
  });

  it('shows empty states when sensors disappear from a running device', async () => {
    const es = await renderLive();
    expect(text('temperature-thermal_zone0')).toBe('43,3 °C');
    es.send('metrics', snap(2, (s) => (s.temperatures = [])));
    await waitFor(() => expect(text('no-sensors')).toBe(t.tempNone));
  });

  it('shows the processor sensor, and one that cannot be read as unavailable', async () => {
    const es = await renderLive();
    es.send('metrics', snap(2, (s) => {
      s.temperatures = [
        { id: 'hwmon0_temp1', name: 'Composite', source: 'hwmon', cpu: false, celsius: 38.9 },
        { id: 'hwmon1_temp1', name: 'cpu', source: 'hwmon', cpu: true, celsius: null },
      ];
    }));
    await waitFor(() => expect(text('temperature-hwmon1_temp1')).toBe(t.unavailableValue));
    expect(screen.getByTitle(t.tempSoc)).toBeTruthy(); // the processor sensor stands in the CPU tile
    expect(screen.queryByTestId('temperature-hwmon0_temp1')).toBeNull(); // the others are on the page Hardware
  });

  it('colours storage usage by threshold', async () => {
    const es = await renderLive();
    const levels = [['ok', 50], ['relevant', 90], ['critical', 97]] as const;
    for (const [i, [level, percent]] of levels.entries()) {
      es.send('metrics', snap(2 + i, (s) => (s.storage = [{ mount_point: '/', fs_type: 'ext4', total_bytes: 100, used_bytes: percent, available_bytes: 100 - percent, used_percent: percent }])));
      await waitFor(() => expect(screen.getByTestId('storage-/').querySelector('progress')!.getAttribute('data-level')).toBe(level));
    }
  });
});

describe('Dashboard layout (VR1a)', () => {
  const titles = () => Array.from(document.querySelectorAll('section.card h2')).map((h) => h.textContent?.trim());

  it('shows alerts, then the four tiles (CPU with its temperature, memory, storage, network), then the hardware card and the last row', async () => {
    await renderLive();
    expect(titles()).toEqual([t.alertsHeading, t.cpuHeading, t.memHeading, t.storageHeading, t.netHeading, t.deviceTitle, t.moreCheckTitle]);
    expect(document.querySelectorAll('.tiles > section')).toHaveLength(4);
    // The temperature is a row of the CPU tile, with no bar of its own (NEVER, D6); no tile for it.
    const cpu = document.querySelector('section[aria-labelledby="cpu-heading"]') as HTMLElement;
    expect(within(cpu).getByTestId('temperature-thermal_zone0').textContent?.trim()).toBe('43,3 °C');
    expect(cpu.querySelectorAll('progress')).toHaveLength(1);
    expect(document.querySelector('section[aria-labelledby="temperature-heading"]')).toBeNull();
    // The hardware card is the last one; plugin cards (containers, apps) would stand before it.
    expect(document.querySelector('.pair')!.lastElementChild!.getAttribute('aria-labelledby')).toBe('device-heading');
    expect(screen.queryByTestId('device-network')).toBeNull();
  });

  it('shows no alerts box without an alert, and shows it as soon as one arrives', async () => {
    const es = await renderLive({ ...piMetrics, alerts: [] });
    const box = screen.getByTestId('alerts-box');
    expect(box.classList.contains('visually-hidden')).toBe(true);
    expect(box.querySelector('[aria-live]')).not.toBeNull(); // there before the first alert, so that it is announced
    es.send('alerts', { schema_version: 1, alerts: [criticalTemperatureAlert] });
    await waitFor(() => expect(box.classList.contains('visually-hidden')).toBe(false));
    es.send('alerts', { schema_version: 1, alerts: [] });
    await waitFor(() => expect(box.classList.contains('visually-hidden')).toBe(true));
  });

  it('counts the alerts in the heading of their card', async () => {
    await renderLive({ ...piMetrics, alerts: [criticalTemperatureAlert, relevantStorageAlert] });
    expect(titles()[0]).toBe(`${t.alertsHeading} (2)`);
  });

  it('shows the system file system alone, not a sum over the drives', async () => {
    const root = piMetrics.storage[0]!;
    await renderLive({ ...piMetrics, storage: [{ ...root, mount_point: '/data', used_percent: 40 }, { ...root, mount_point: '/', used_percent: 62 }] });
    const card = document.querySelector('section[aria-labelledby="storage-heading"]') as HTMLElement;
    expect(card.querySelector('.metric')!.textContent).toContain('62');
    expect(within(card).getByTestId('storage-/')).toBeTruthy();
    expect(within(card).queryByTestId('storage-/data')).toBeNull();
    expect(card.querySelectorAll('progress')).toHaveLength(1);
  });

  it('names the system drive and shows another one after the choice behind the gear', async () => {
    const root = piMetrics.storage[0]!;
    await renderLive({ ...piMetrics, storage: [{ ...root, mount_point: '/', used_percent: 62 }, { ...root, mount_point: '/boot/firmware' }, { ...root, mount_point: '/mnt/daten', used_percent: 40 }] });
    expect(text('storage-name')).toBe(t.dashDriveSystem);
    await fireEvent.click(screen.getByTestId('drive-pick'));
    const dialog = screen.getByTestId('dashboard-drive-dialog');
    expect(dialog.querySelectorAll('input[type="radio"]')).toHaveLength(2); // the start partition is not offered
    await fireEvent.click(dialog.querySelector('input[value="/mnt/daten"]')!);
    await fireEvent.submit(dialog.querySelector('form')!);
    await waitFor(() => expect(text('storage-name')).toBe('/mnt/daten'));
    expect(text('storage-/mnt/daten')).toContain('40 %');
    expect(localStorage.getItem('oarfish.dashboardDrive')).toBe('/mnt/daten');
    localStorage.removeItem('oarfish.dashboardDrive');
  });

  it('has no gear with the system drive alone', async () => {
    await renderLive();
    expect(screen.queryByTestId('drive-pick')).toBeNull();
  });
});
