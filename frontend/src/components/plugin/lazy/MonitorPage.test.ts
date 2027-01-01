import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, test, vi } from 'vitest';
import MonitorPage from './MonitorPage.svelte';
import { monitorScenario, monitorScenarioNames } from '../../../lib/monitor.fixtures';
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
  texts: { de: { 'plg.monitor.name': 'Überwachung' }, en: { 'plg.monitor.name': 'Monitoring' } },
} as unknown as PluginEntry;

function serve(scenario: string, checkStatus = 200): void {
  const data = monitorScenario(scenario)!;
  vi.stubGlobal('fetch', vi.fn(async (u: string, init?: RequestInit) => {
    const url = String(u);
    if (url.includes('/api/v1/monitor/check')) {
      return new Response(JSON.stringify({ schema_version: 1, code: 'success' }), { status: checkStatus });
    }
    if (url.includes('/api/v1/monitor/settings')) {
      return new Response(JSON.stringify(data));
    }
    if (url.includes('/api/v1/monitor')) {
      return new Response(JSON.stringify(data));
    }
    return new Response('{}', { status: 404 });
  }));
}

afterEach(() => {
  cleanup();
  forgetMonitor();
  vi.unstubAllGlobals();
});

test('one row per check with state, last run, interval and the button', async () => {
  serve('monitor-ok');
  render(MonitorPage, { plugin, view: 'overview' });
  await vi.waitFor(() => expect(screen.getByText('Temperatur')).toBeTruthy());
  // Thirteen checks of the seven jobs.
  for (const name of ['Temperatur', 'Lüfter', 'Strom', 'Plattenplatz', 'RAID-Zustand', 'Laufwerksgesundheit', 'Neue Oarfish-Version', 'Neue App-Liste', 'Eigene Container', 'Systemupdates', 'Apps', 'App-Updates', 'Automatische Updates']) {
    expect(screen.getByText(name)).toBeTruthy();
  }
  expect(screen.getAllByText('Jetzt prüfen').length).toBe(13);
  expect(screen.getAllByText('Alle 5 Minuten').length).toBeGreaterThan(0);
  expect(screen.getAllByText(/Zuletzt/).length).toBeGreaterThan(0);
});

test('what is not there says nicht vorhanden, never in Ordnung', async () => {
  serve('monitor-absent');
  render(MonitorPage, { plugin, view: 'overview' });
  await vi.waitFor(() => expect(screen.getAllByText('Nicht vorhanden').length).toBeGreaterThan(0));
  const row = screen.getByText('Lüfter').closest('li');
  expect(row?.textContent).toContain('Nicht vorhanden');
  expect(row?.textContent).not.toContain('In Ordnung');
});

test('a finding and a failed check show their state', async () => {
  serve('monitor-finding');
  render(MonitorPage, { plugin, view: 'overview' });
  await vi.waitFor(() => expect(screen.getAllByText('Hinweis').length).toBeGreaterThan(0));
  serve('monitor-failed');
  cleanup();
  render(MonitorPage, { plugin, view: 'overview' });
  await vi.waitFor(() => expect(screen.getAllByText('Fehlgeschlagen').length).toBeGreaterThan(0));
});

test('Jetzt prüfen runs the job and locks the button for a minute', async () => {
  serve('monitor-ok');
  render(MonitorPage, { plugin, view: 'overview' });
  await vi.waitFor(() => expect(screen.getAllByText('Jetzt prüfen').length).toBe(13));
  const button = screen.getAllByText('Jetzt prüfen')[0] as HTMLButtonElement;
  button.click();
  await vi.waitFor(() => expect(vi.mocked(fetch).mock.calls.some(([u]) => String(u).includes('/api/v1/monitor/check'))).toBe(true));
  const call = vi.mocked(fetch).mock.calls.find(([u]) => String(u).includes('/api/v1/monitor/check'));
  expect(JSON.parse(String(call?.[1]?.body))).toEqual({ job: 'sensors' });
  // The button waits, it does not run again at once. The five rows of the
  // sensors job share its lock, so eight buttons keep their text.
  await vi.waitFor(() => expect(screen.getAllByText('Jetzt prüfen').length).toBe(8));
});

test('a job that is off shows Aus and its button is disabled', async () => {
  serve('monitor-off-job');
  render(MonitorPage, { plugin, view: 'overview' });
  await vi.waitFor(() => expect(screen.getByText('Aus')).toBeTruthy());
  const row = screen.getByText('Laufwerksgesundheit').closest('li');
  const button = row?.querySelector('button') as HTMLButtonElement;
  expect(button.disabled).toBe(true);
});

test('the settings dialog lists the jobs with their intervals', async () => {
  serve('monitor-ok');
  render(MonitorPage, { plugin, view: 'overview' });
  await vi.waitFor(() => expect(screen.getByText('Temperatur')).toBeTruthy());
  (screen.getByText('Einstellungen') as HTMLButtonElement).click();
  await vi.waitFor(() => expect(screen.getByText('Einstellungen der Überwachung')).toBeTruthy());
  // The checkbox labels are the job names only; the intro sentence carries
  // the meaning (corrected 2027-01-01).
  for (const name of ['Hardware-Werte', 'Laufwerksgesundheit', 'Oarfish-Version', 'App-Liste', 'Systemupdates', 'Apps']) {
    expect(screen.getAllByText(name).length).toBeGreaterThan(0);
  }
  expect(screen.queryByText(/Regelmäßig prüfen/)).toBeNull();
});

test('a failed load says so', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 500 })));
  render(MonitorPage, { plugin, view: 'overview' });
  await vi.waitFor(() => expect(screen.getByText('Die Überwachung konnte nicht geladen werden.')).toBeTruthy());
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
        render(MonitorPage, { plugin, view: 'overview' });
        await vi.waitFor(() => expect(screen.getByText('Temperatur')).toBeTruthy());
        expect(screen.getAllByText('Jetzt prüfen').length).toBeGreaterThan(0);
      } finally {
        window.EventSource = realES;
      }
    });
  }
});
