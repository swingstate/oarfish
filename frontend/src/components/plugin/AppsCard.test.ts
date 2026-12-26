import { render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import AppsCard from './lazy/AppsCard.svelte';

const row = (id: string, state: string, memory_kib?: number) => ({ id: id.repeat(64), name: id, image: 'i', state, memory_kib });

afterEach(() => vi.unstubAllGlobals());

describe('AppsCard', () => {
  it('shows the four containers that use most, the stopped last', async () => {
    const rows = [row('a', 'exited'), row('b', 'running', 10), row('c', 'running', 50), row('d', 'running', 30), row('e', 'running', 20)];
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ schema_version: 1, control: true, engines: [{ engine: 'podman', usable: true, rows, more: false }] }), { status: 200, headers: { 'content-type': 'application/json' } })));
    render(AppsCard, { plugin: { id: 'containers' } as never, view: 'engine' });
    await waitFor(() => expect(screen.getAllByTestId('apps-card-row')).toHaveLength(4));
    expect(screen.getAllByTestId('apps-card-row').map((li) => li.querySelector('.name')!.textContent)).toEqual(['c', 'd', 'e', 'b']);
    expect(screen.getByTestId('apps-card-all').getAttribute('href')).toBe('#/x/containers/engine');
    expect(screen.getByTestId('apps-card-count').textContent).toBe('4 von 5 laufen');
  });

  it('names an app as the list does and shows what it uses now', async () => {
    const id = 'a'.repeat(64);
    const answers: Record<string, unknown> = {
      '/api/v1/plugins/containers': { schema_version: 1, control: true, engines: [{ engine: 'podman', usable: true, rows: [{ id, name: 'oarfish-adguard', template: 'adguard', image: 'i', state: 'running', memory_kib: 10 }], more: false }] },
      '/api/v1/services/usage': { schema_version: 1, containers: [{ id, cpu_percent: 4, memory_bytes: 52 * 1048576, memory_limit_bytes: null }] },
    };
    vi.stubGlobal('fetch', vi.fn(async (url: string) => new Response(JSON.stringify({ units: [], cpu_percent: 1, memory_used_bytes: 1, memory_total_bytes: 1, memory_estimated: false, ...(answers[String(url).split('?')[0]!] as object) }), { status: 200 })));
    render(AppsCard, { plugin: { id: 'containers' } as never, view: 'engine' });
    const line = await screen.findByTestId('apps-card-row');
    expect(line.textContent).toContain('AdGuard Home');
    expect(line.textContent).toContain('Podman');
    await waitFor(() => expect(line.textContent).toContain('52'));
    expect(line.textContent).toMatch(/4\s%/);
  });
});
