import { afterEach, describe, expect, it, vi } from 'vitest';
import { dashboardContainers, knownContainers } from './plugins.svelte';

afterEach(() => vi.unstubAllGlobals());

const list = (code?: string) => ({ control: true, engines: [{ engine: 'podman', rows: code ? [] : [{ id: 'a', name: 'a', image: 'x', state: 'running' }], code }] });

describe('dashboardContainers', () => {
  it('asks once for both cards, asks again while the system is busy, and keeps no busy answer', async () => {
    const answers = [list('busy'), list()];
    const fetchFn = vi.fn(async () => new Response(JSON.stringify(answers.shift())));
    vi.stubGlobal('fetch', fetchFn);
    const [one, two] = await Promise.all([dashboardContainers('containers', 1), dashboardContainers('containers', 1)]);
    expect(fetchFn).toHaveBeenCalledTimes(2);
    expect(one).toBe(two);
    expect(one.ok && one.value.engines[0]!.rows).toHaveLength(1);

    fetchFn.mockImplementation(async () => new Response(JSON.stringify(list('busy'))));
    await dashboardContainers('containers', 1, 2);
    expect(knownContainers('containers')!.engines[0]!.rows).toHaveLength(1);
  });
});
