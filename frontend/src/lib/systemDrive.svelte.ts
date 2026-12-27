// The system drive as a place for app data: whether it is a microSD card and how
// much of it is free. Read when the page Apps is opened; without it the place is
// named without either.
import { fmt, t } from './i18n';
import { fetchMetrics } from './metrics';

let root = $state<{ card: boolean; free: number | null } | null>(null);

export async function readSystemDrive(): Promise<void> {
  const r = await fetchMetrics();
  if (!r.ok) return;
  const s = r.metrics.storage?.find((x) => x.mount_point === '/');
  if (!s) return;
  const free = s.total_bytes && s.available_bytes !== null ? Math.round((100 * s.available_bytes) / s.total_bytes) : null;
  root = { card: !!s.disk?.startsWith('mmcblk'), free };
}

export function systemPlaceText(): string {
  const name = root?.card ? t.appsPlaceCard : t.appsPlaceSystem;
  return root && root.free !== null ? fmt('appsPlaceFree', { name, percent: String(root.free) }) : name;
}
