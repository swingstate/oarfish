// The live values of the Activity page: what each service uses right now
// (GET /api/v1/services/usage, schema_version 1). Never throws.
import { handleUnauthorized } from './session';

export interface UnitUsage {
  name: string;
  /** Share of all processors in percent; null on the first reading. */
  cpu_percent: number | null;
  memory_bytes: number | null;
}

export interface Usage {
  schema_version: 1;
  cpu_percent: number | null;
  memory_used_bytes: number | null;
  memory_total_bytes: number | null;
  /** The memory of a service is added up from its processes (the system does not count it per service). */
  memory_estimated: boolean;
  units: UnitUsage[];
}

const num = (v: unknown) => v === null || (typeof v === 'number' && Number.isFinite(v) && v >= 0);

export function isUsage(v: unknown): v is Usage {
  const u = v as Partial<Usage> | null;
  return (
    typeof u === 'object' &&
    u !== null &&
    u.schema_version === 1 &&
    num(u.cpu_percent) &&
    num(u.memory_used_bytes) &&
    num(u.memory_total_bytes) &&
    typeof u.memory_estimated === 'boolean' &&
    Array.isArray(u.units) &&
    u.units.every((x) => typeof x === 'object' && x !== null && typeof x.name === 'string' && num(x.cpu_percent) && num(x.memory_bytes))
  );
}

/** The values now, or null when they cannot be had; the list works without them. */
export async function fetchUsage(fetchFn: typeof fetch = fetch, timeoutMs = 10000): Promise<Usage | null> {
  try {
    const res = await fetchFn('/api/v1/services/usage', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(timeoutMs) });
    if (await handleUnauthorized(res)) return null;
    if (!res.ok) return null;
    const body: unknown = await res.json();
    return isUsage(body) ? body : null;
  } catch {
    return null;
  }
}
