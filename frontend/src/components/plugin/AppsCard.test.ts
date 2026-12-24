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
  });
});
