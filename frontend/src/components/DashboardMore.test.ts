import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import DashboardMore from './DashboardMore.svelte';
import { formatInstalledMemory } from '../lib/format';
import { t } from '../lib/i18n';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const usage = {
  schema_version: 1,
  cpu_percent: null,
  memory_used_bytes: 1,
  memory_total_bytes: 2,
  memory_estimated: true,
  units: [
    { name: 'user@992.service', cpu_percent: null, memory_bytes: 900 },
    { name: 'a.service', cpu_percent: null, memory_bytes: 10 },
    ...['b', 'c', 'd', 'e', 'f'].map((n, i) => ({ name: `${n}.service`, cpu_percent: null, memory_bytes: 100 + i })),
  ],
};

function answer(routes: Record<string, unknown>) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => (url in routes ? new Response(JSON.stringify(routes[url])) : new Response('{}', { status: 404 }))),
  );
}

describe('DashboardMore', () => {
  it('lists the five services with most memory, without the user manager that holds the apps', async () => {
    answer({ '/api/v1/services/usage': usage });
    render(DashboardMore);
    await waitFor(() => expect(screen.getAllByTestId('memory-user')).toHaveLength(5));
    expect(screen.getAllByTestId('memory-user').map((li) => li.querySelector('.name')!.textContent)).toEqual(['f', 'e', 'd', 'c', 'b']);
    expect(screen.getByText(t.moreEstimated)).toBeTruthy();
  });

  it('never says "up to date" for what it could not read', async () => {
    answer({});
    render(DashboardMore);
    for (const id of ['oarfish', 'os', 'backup']) expect(screen.getByTestId(`check-${id}`).getAttribute('data-mark')).toBe('unknown');
    expect(screen.queryAllByTestId('memory-user')).toHaveLength(0);
  });

  it('shows the changes without sign-ins, and the open system updates', async () => {
    const change = (action: string) => ({ time: '2026-12-28T10:00:00Z', user: 'a', action, target: '', result: 'success', count: 1 });
    answer({
      '/api/v1/changes': { schema_version: 1, truncated: false, changes: [change('login_succeeded'), change('system_reboot')] },
      '/api/v1/os': {
        schema_version: 1,
        reason: '',
        plan: { id: 'p', checked_at: '', refreshed_at: new Date().toISOString(), incomplete: false, broken: false, reboot: false, packages: [{ name: 'x', to: '2', kind: 'security' }] },
      },
    });
    render(DashboardMore);
    await waitFor(() => expect(screen.getByTestId('check-os').getAttribute('data-mark')).toBe('todo'));
    await waitFor(() => expect(screen.getAllByTestId('recent-change')).toHaveLength(1));
  });
});

describe('formatInstalledMemory', () => {
  it('names the usual size, and keeps an unusual value as it is', () => {
    const MiB = 1048576;
    expect([416, 4041, 8059, null].map((m) => formatInstalledMemory(m === null ? null : m * MiB))).toEqual(['512 MB', '4 GB', '8 GB', null]);
    expect(formatInstalledMemory(5900 * MiB)).toContain('GiB');
  });
});
