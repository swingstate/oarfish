// The tabs of the page Aktivität: their addresses, Prozesse and Änderungen.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import Activity from './Activity.svelte';
import { kindOf } from '../lib/changes';
import { t } from '../lib/i18n';
import { routeFromHash } from '../routes';

const row = (pid: number, name: string, cpu: number, mem: number, kind = 'service', unit = `${name}.service`) => ({
  pid,
  name,
  user: 'root',
  kind,
  unit,
  cpu_percent: cpu,
  memory_bytes: mem * 1048576,
});

function serve(table: Record<string, unknown>): void {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      const body = table[url];
      return { ok: body !== undefined, status: body === undefined ? 404 : 200, headers: new Headers(), json: async () => body } as unknown as Response;
    }),
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  location.hash = '';
});

describe('tabs of the page Aktivität', () => {
  it('belong to the one route', () => {
    for (const hash of ['#/activity', '#/activity/processes', '#/activity/changes']) expect(routeFromHash(hash).id).toBe('activity');
  });

  it('lists the processes and sorts by either column', async () => {
    location.hash = '#/activity/processes';
    serve({ '/api/v1/processes/all': { schema_version: 1, total: 87, processes: [row(1, 'small-busy', 9, 1), row(2, '<b>big</b>', 1, 500, 'container', '')] } });
    render(Activity);
    const names = () => screen.getAllByTestId('proc-row').map((r) => r.querySelector('code')!.textContent);
    await vi.waitFor(() => expect(names()).toEqual(['small-busy', '<b>big</b>']));
    await fireEvent.click(screen.getByTestId('proc-sort-mem'));
    expect(names()).toEqual(['<b>big</b>', 'small-busy']);
    expect(screen.getByTestId('proc-count').textContent).toContain('87');
  });

  it('lists the changes and filters them by kind', async () => {
    location.hash = '#/activity/changes';
    const c = (action: string, target: string, result = 'success') => ({ time: '2026-12-26T10:00:00Z', user: 'admin', action, target, result, count: 1 });
    serve({
      '/api/v1/changes': { schema_version: 1, truncated: false, changes: [c('service_restart', 'service/cron.service'), c('login_failed', 'session', 'invalid_credentials')] },
    });
    render(Activity);
    await vi.waitFor(() => expect(screen.getAllByTestId('chg-row').length).toBe(2));
    expect(screen.getAllByTestId('chg-row')[0]!.textContent).toContain('cron.service');
    expect(screen.getAllByTestId('chg-row')[1]!.textContent).toContain(t.actNotDone);
    await fireEvent.change(screen.getByTestId('chg-kind'), { target: { value: 'login' } });
    expect(screen.getAllByTestId('chg-row').length).toBe(1);
  });

  it('sorts every action into a kind', () => {
    expect([kindOf('admin_opened'), kindOf('container_started'), kindOf('os_updated')]).toEqual(['login', 'apps', 'system']);
  });
});
