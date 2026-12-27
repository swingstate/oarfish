// The busiest processes of the tab Prozesse (GET /api/v1/processes/all,
// schema_version 1; ORB-PRC-001). Never throws.
import { handleUnauthorized } from './session';

export interface ProcessRow {
  pid: number;
  name: string;
  user: string;
  kind: 'service' | 'container' | 'session' | '';
  unit: string;
  /** Share of all processors in percent; null on the first reading. */
  cpu_percent: number | null;
  memory_bytes: number;
}

export interface ProcessList {
  schema_version: 1;
  total: number;
  processes: ProcessRow[];
}

function isRow(v: unknown): v is ProcessRow {
  const p = v as Partial<ProcessRow> | null;
  return (
    typeof p === 'object' &&
    p !== null &&
    typeof p.pid === 'number' &&
    [p.name, p.user, p.kind, p.unit].every((x) => typeof x === 'string') &&
    (p.cpu_percent === null || typeof p.cpu_percent === 'number') &&
    typeof p.memory_bytes === 'number'
  );
}

/** The processes now, or null when they cannot be had. */
export async function fetchProcessList(fetchFn: typeof fetch = fetch, timeoutMs = 10000): Promise<ProcessList | null> {
  try {
    const res = await fetchFn('/api/v1/processes/all', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(timeoutMs) });
    if ((await handleUnauthorized(res)) || !res.ok) return null;
    const body = (await res.json()) as Partial<ProcessList> | null;
    if (body?.schema_version !== 1 || typeof body.total !== 'number' || !Array.isArray(body.processes) || !body.processes.every(isRow)) return null;
    return body as ProcessList;
  } catch {
    return null;
  }
}
