// What each plugin costs right now (ADR 0031 M12, ORB-MON-020), from the live
// values of the services. A value that cannot be read is null, never zero.
import type { Usage } from './usage';

export interface PluginCost {
  memory: number | null;
  cpu: number | null;
  /** The memory is added up from processes. */
  estimated: boolean;
}

/** Plugins that run inside the Oarfish service and cannot be measured alone. */
const inside = ['files', 'backup', 'monitor'];

const sum = (values: (number | null)[]): number | null => (values.some((v) => v === null) ? null : values.reduce<number>((a, b) => a + (b ?? 0), 0));

/** "part" for a plugin of the service, null for a plugin nothing is known of. */
export function pluginCost(id: string, usage: Usage | null): PluginCost | 'part' | null {
  if (inside.includes(id)) return 'part';
  if (id === 'containers') {
    const list = usage?.containers;
    return { memory: list ? sum(list.map((c) => c.memory_bytes)) : null, cpu: list ? sum(list.map((c) => c.cpu_percent)) : null, estimated: false };
  }
  if (id === 'tailscale') {
    const unit = usage?.units.find((u) => u.name === 'tailscaled.service');
    return { memory: unit?.memory_bytes ?? null, cpu: unit?.cpu_percent ?? null, estimated: !!usage?.memory_estimated };
  }
  return null;
}
