import { describe, expect, it } from 'vitest';
import { pluginCost } from './pluginUsage';
import type { Usage } from './usage';

const base: Usage = { schema_version: 1, cpu_percent: 1, memory_used_bytes: 1, memory_total_bytes: 2, memory_estimated: true, units: [], containers: [] };

describe('what a plugin costs (ORB-MON-020)', () => {
  it('adds up the containers and says nothing it cannot read', () => {
    const containers = [
      { id: 'a', cpu_percent: 1, memory_bytes: 10, memory_limit_bytes: null },
      { id: 'b', cpu_percent: null, memory_bytes: 5, memory_limit_bytes: null },
    ];
    expect(pluginCost('containers', { ...base, containers })).toEqual({ memory: 15, cpu: null, estimated: false });
    expect(pluginCost('containers', { ...base, containers: undefined })).toEqual({ memory: null, cpu: null, estimated: false });
    expect(pluginCost('containers', null)).toEqual({ memory: null, cpu: null, estimated: false });
  });

  it('marks the estimate of a service and never shows zero for a missing one', () => {
    expect(pluginCost('tailscale', base)).toEqual({ memory: null, cpu: null, estimated: true });
    expect(pluginCost('tailscale', { ...base, units: [{ name: 'tailscaled.service', cpu_percent: 2, memory_bytes: 7 }] })).toEqual({ memory: 7, cpu: 2, estimated: true });
  });

  it('gives no number for a plugin inside the service', () => {
    for (const id of ['files', 'backup', 'monitor']) expect(pluginCost(id, base)).toBe('part');
    expect(pluginCost('probe', base)).toBeNull();
  });
});
