// The busiest processes of the page Hardware (GET /api/v1/processes,
// schema_version 1; D-C153). Never throws.
import { handleUnauthorized } from './session';

export interface Process {
  name: string;
  /** Share of all processors in percent; null on the first reading. */
  cpu_percent: number | null;
  memory_bytes: number;
}

function isProcess(v: unknown): v is Process {
  const p = v as Partial<Process> | null;
  return (
    typeof p === 'object' &&
    p !== null &&
    typeof p.name === 'string' &&
    (p.cpu_percent === null || typeof p.cpu_percent === 'number') &&
    typeof p.memory_bytes === 'number'
  );
}

/** The processes now, or null when they cannot be had. */
export async function fetchProcesses(fetchFn: typeof fetch = fetch, timeoutMs = 5000): Promise<Process[] | null> {
  try {
    const res = await fetchFn('/api/v1/processes', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(timeoutMs) });
    if (await handleUnauthorized(res)) return null;
    if (!res.ok) return null;
    const body = (await res.json()) as { schema_version?: unknown; processes?: unknown } | null;
    if (body?.schema_version !== 1 || !Array.isArray(body.processes) || !body.processes.every(isProcess)) return null;
    return body.processes;
  } catch {
    return null;
  }
}
