import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, test, vi } from 'vitest';
import MonitorPage from './MonitorPage.svelte';
import { monitorHistory, monitorStorage, monitorScenario, monitorScenarioNames } from '../../../lib/monitor.fixtures';
import { forgetMonitor } from '../../../lib/monitor.svelte';
import { installMonitorMock } from '../../../dev/monitorMock';
import type { PluginEntry } from '../../../lib/plugins.svelte';

// The page of the plugin Überwachung (ADR 0031 M5): one row per check with
// state, last run, interval and "Jetzt prüfen", and the settings in a dialog.

vi.mock('../../../lib/admin.svelte', () => ({
  ensureAdmin: () => Promise.resolve(true),
  withAdmin: (f: () => unknown) => f(),
}));

const plugin = {
  id: 'monitor',
  name_key: 'plg.monitor.name',
  texts: { de: { 'plg.monitor.name': 'Monitoring' }, en: { 'plg.monitor.name': 'Monitoring' } },
} as unknown as PluginEntry;

function serve(scenario: string, checkStatus = 200): void {
  const data = monitorScenario(scenario)!;
  vi.stubGlobal('fetch', vi.fn(async (u: string, init?: RequestInit) => {
    const url = String(u);
    if (url.includes('/api/v1/monitor/check')) {
      return new Response(JSON.stringify({ schema_version: 1, code: 'success' }), { status: checkStatus });
    }
    if (url.includes('/api/v1/monitor/history')) {
      return new Response(JSON.stringify(monitorHistory(scenario)));
    }
    if (url.includes('/api/v1/monitor/settings')) {
      return new Response(JSON.stringify(data));
    }
    if (url.includes('/api/v1/monitor')) {
      return new Response(JSON.stringify(data));
    }
    return monitorStorage(scenario, url) ?? new Response('{}', { status: 404 });
  }));
}

afterEach(() => {
  cleanup();
  forgetMonitor();
  vi.unstubAllGlobals();
});

test('the three areas show every check, each area with its last run and one button', async () => {
  serve('monitor-ok');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getByText('Temperatur')).toBeTruthy());
  for (const area of ['Hardware', 'Speicher', 'Updates und Software']) {
    expect(screen.getByRole('heading', { name: area })).toBeTruthy();
  }
  // Thirteen checks of the seven jobs.
  for (const name of ['Temperatur', 'Lüfter', 'Strom', 'Speicherplatz', 'RAID-Zustand', 'Laufwerksgesundheit', 'Neue Oarfish-Version', 'Neue App-Liste', 'Eigene Container', 'Systemupdates', 'Apps', 'App-Updates', 'Automatische Updates']) {
    expect(screen.getByText(name)).toBeTruthy();
  }
  expect(screen.getAllByText('Jetzt prüfen').length).toBe(3);
  expect(screen.getAllByText(/Zuletzt/).length).toBe(3);
  expect(screen.getByText('52 °C')).toBeTruthy();
  await vi.waitFor(() => expect(screen.getByText('/mnt/daten')).toBeTruthy());
  expect(screen.getByTestId('mon-hints').textContent).toBe('Hinweise: 0');
});

test('the history draws the chosen series with its thresholds and both ranges', async () => {
  serve('monitor-finding');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getByRole('img', { name: /^Verlauf Temperatur/ })).toBeTruthy());
  expect(screen.getByText('Hinweis ab 70 °C')).toBeTruthy();
  expect(screen.getByText('kritisch ab 80 °C')).toBeTruthy();
  (screen.getByRole('button', { name: '30 Tage' }) as HTMLButtonElement).click();
  await vi.waitFor(() => expect(screen.getByText('vor 30 Tagen')).toBeTruthy());
  (screen.getByRole('button', { name: 'Verlauf von Lüfter zeigen' }) as HTMLButtonElement).click();
  await vi.waitFor(() => expect(screen.getByRole('img', { name: /^Verlauf Lüfter/ })).toBeTruthy());
  expect(screen.queryByText('Hinweis ab 70 °C')).toBeNull();
});

test('storage is grouped by drive, names the affected folders and opens the SMART values', async () => {
  serve('monitor-finding');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getByText(/Fehler am Laufwerk nvme1n1\. Betroffen: \/mnt\/daten\./)).toBeTruthy());
  // The system card carries the system folders, the mirror its own.
  expect(screen.getByTestId('mon-drive-md127').textContent).toContain('/mnt/daten');
  expect(screen.getByTestId('mon-drive-md127').textContent).toContain('läuft voll');
  expect(screen.getByTestId('mon-drive-mmcblk0').textContent).toContain('/boot/firmware');
  (screen.getByRole('button', { name: 'SMART-Werte von nvme0n1' }) as HTMLButtonElement).click();
  await vi.waitFor(() => expect(screen.getByText('SMART-Werte nvme0n1')).toBeTruthy());
  expect(screen.getByText('2.310')).toBeTruthy();
});

test('the warning limits are set in the dialog and wrong ones are not sent', async () => {
  serve('monitor-ok');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getByText('Temperatur')).toBeTruthy());
  (screen.getByText('Einstellungen') as HTMLButtonElement).click();
  await vi.waitFor(() => expect(screen.getByLabelText('Temperatur: Hinweis ab (°C)')).toBeTruthy());
  const hint = screen.getByLabelText('Temperatur: Hinweis ab (°C)') as HTMLInputElement;
  const saveButton = screen.getByRole('button', { name: 'Speichern' }) as HTMLButtonElement;
  await fireEvent.input(hint, { target: { value: '95' } });
  expect(saveButton.disabled).toBe(true);
  await fireEvent.input(hint, { target: { value: '65' } });
  expect(saveButton.disabled).toBe(false);
  saveButton.click();
  await vi.waitFor(() => expect(vi.mocked(fetch).mock.calls.some(([u]) => String(u).includes('/monitor/settings'))).toBe(true));
  const call = vi.mocked(fetch).mock.calls.find(([u]) => String(u).includes('/monitor/settings'));
  expect(JSON.parse(String(call?.[1]?.body)).limits).toEqual({ temp_relevant: 65, temp_critical: 80, storage_relevant: 85, storage_critical: 95 });
});

test('the history is kept on the system drive, or in a named folder of another drive', async () => {
  serve('monitor-finding');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getByText('Temperatur')).toBeTruthy());
  (screen.getByText('Einstellungen') as HTMLButtonElement).click();
  await vi.waitFor(() => expect(screen.getByText('Gespeichert in /var/lib/oarfish/oarfish-monitoring.')).toBeTruthy());
  const select = screen.getByTestId('mon-place') as HTMLSelectElement;
  await vi.waitFor(() => expect(select.options.length).toBeGreaterThan(1));
  const drive = select.options[1].value;
  await fireEvent.change(select, { target: { value: drive } });
  expect((screen.getByTestId('mon-folder') as HTMLInputElement).value).toBe('oarfish-monitoring');
  await fireEvent.input(screen.getByTestId('mon-folder'), { target: { value: '../x' } });
  expect((screen.getByText('Speichern') as HTMLButtonElement).disabled).toBe(true);
  await fireEvent.input(screen.getByTestId('mon-folder'), { target: { value: 'verlauf' } });
  (screen.getByText('Speichern') as HTMLButtonElement).click();
  await vi.waitFor(() => {
    const sent = vi.mocked(fetch).mock.calls.find(([u]) => String(u).includes('/api/v1/monitor/settings'));
    expect(JSON.parse(String(sent?.[1]?.body)).place).toEqual({ drive, folder: 'verlauf' });
  });
});

test('without a history there is no range and no chart, and the page says how to switch it on', async () => {
  serve('monitor-never');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getByText(/Der Verlauf ist aus/)).toBeTruthy());
  expect(screen.queryByRole('button', { name: '30 Tage' })).toBeNull();
  expect(vi.mocked(fetch).mock.calls.some(([u]) => String(u).includes('/history'))).toBe(false);
});

test('what is not there says nicht vorhanden, never in Ordnung', async () => {
  serve('monitor-absent');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getAllByText('Nicht vorhanden').length).toBeGreaterThan(0));
  const row = screen.getByText('Lüfter').closest('li');
  expect(row?.textContent).toContain('Nicht vorhanden');
  expect(row?.textContent).not.toContain('In Ordnung');
});

test('a finding and a failed check show their state', async () => {
  serve('monitor-finding');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getAllByText('Hinweis').length).toBeGreaterThan(0));
  serve('monitor-failed');
  cleanup();
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getAllByText('Fehlgeschlagen').length).toBeGreaterThan(0));
});

test('Jetzt prüfen runs the jobs of its area and locks the button for a minute', async () => {
  serve('monitor-ok');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getAllByText('Jetzt prüfen').length).toBe(3));
  (screen.getByTestId('mon-run-hardware') as HTMLButtonElement).click();
  await vi.waitFor(() => expect((screen.getByTestId('mon-run-hardware') as HTMLButtonElement).textContent).not.toContain('Jetzt prüfen'));
  const calls = vi.mocked(fetch).mock.calls.filter(([u]) => String(u).includes('/api/v1/monitor/check'));
  expect(calls.map(([, init]) => JSON.parse(String(init?.body)))).toEqual([{ job: 'sensors' }]);
  // Storage can still check the drives.
  expect((screen.getByTestId('mon-run-storage') as HTMLButtonElement).disabled).toBe(false);
});

test('a job that is off shows Aus and is not run', async () => {
  serve('monitor-off-job');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getByText('Aus')).toBeTruthy());
  (screen.getByTestId('mon-run-storage') as HTMLButtonElement).click();
  await vi.waitFor(() => expect(vi.mocked(fetch).mock.calls.some(([u]) => String(u).includes('/api/v1/monitor/check'))).toBe(true));
  const jobs = vi.mocked(fetch).mock.calls.filter(([u]) => String(u).includes('/api/v1/monitor/check')).map(([, init]) => JSON.parse(String(init?.body)).job);
  expect(jobs).toEqual(['sensors']);
});

test('the settings dialog lists the jobs with their intervals', async () => {
  serve('monitor-ok');
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getByText('Temperatur')).toBeTruthy());
  (screen.getByText('Einstellungen') as HTMLButtonElement).click();
  await vi.waitFor(() => expect(screen.getByText('Einstellungen des Monitorings')).toBeTruthy());
  // The checkbox labels are the job names only; the intro sentence carries
  // the meaning (corrected 2027-01-01).
  expect(screen.getByLabelText('Verlauf aufzeichnen')).toBeTruthy();
  for (const name of ['Hardware-Werte', 'Laufwerksgesundheit', 'Oarfish-Version', 'App-Liste', 'Systemupdates', 'Apps']) {
    expect(screen.getAllByText(name).length).toBeGreaterThan(0);
  }
  expect(screen.queryByText(/Regelmäßig prüfen/)).toBeNull();
});

test('a failed load says so', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 500 })));
  render(MonitorPage, { plugin });
  await vi.waitFor(() => expect(screen.getByText('Das Monitoring konnte nicht geladen werden.')).toBeTruthy());
});

// ---- the development scenario mode (ADR 0031 M1, docs/DEVELOPMENT.md) ---------

describe('monitor scenario mode', () => {
  it('has the scenarios of docs/DEVELOPMENT.md, and refuses an unknown name', () => {
    expect(monitorScenarioNames()).toEqual([
      'monitor-ok',
      'monitor-finding',
      'monitor-absent',
      'monitor-failed',
      'monitor-never',
      'monitor-off-job',
    ]);
    expect(installMonitorMock('not-a-scenario')).toBe(false);
  });

  for (const name of monitorScenarioNames()) {
    it(`scenario ${name} renders the page through the mock`, async () => {
      vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 404 })));
      const realES = window.EventSource;
      try {
        expect(installMonitorMock(name)).toBe(true);
        render(MonitorPage, { plugin });
        await vi.waitFor(() => expect(screen.getByText('Temperatur')).toBeTruthy());
        expect(screen.getAllByText('Jetzt prüfen').length).toBeGreaterThan(0);
      } finally {
        window.EventSource = realES;
      }
    });
  }
});
