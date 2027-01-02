// The updates of the operating system (OSU1): the client of /api/v1/os and the
// state the page Update keeps of it. Shared by the card of the system and the
// row of Tailscale. Nothing here throws.
import { withAdmin } from './admin.svelte';
import { fmt, t } from './i18n';
import { getJSON } from './plugins.svelte';
import { postJSON } from './session';
import { showToast } from './toast.svelte';

export type OsKind = 'security' | 'regular' | 'system' | 'tailscale' | 'kernel';
export type OsGroup = 'security' | 'all' | 'tailscale' | 'kernel';
/** Whether a new kernel is taken back by itself: no, yes, one waits for the restart, the last one did not start; direct: installed without a way back. */
export type OsBoot = '' | 'ready' | 'waiting' | 'failed' | 'direct';
export type OsAction = 'refresh' | 'apply' | 'repair';

export interface OsPackage {
  name: string;
  /** "" for a package that is new. */
  from: string;
  to: string;
  kind: OsKind;
  bytes: number;
}

export interface OsPlan {
  id: string;
  checked_at: string;
  refreshed_at: string;
  incomplete: boolean;
  broken: boolean;
  reboot: boolean;
  boot?: OsBoot;
  total: number;
  kept_back: number;
  free_bytes: number;
  packages: OsPackage[];
}

export interface OsOperation {
  name: string;
  done: boolean;
  phase: string;
  step: number;
  steps: number;
  result?: string;
}

export interface OsMessage {
  text: string;
  tone: 'success' | 'critical' | 'information';
}

/** The package lists count as old after a day. */
export const osListsMaxAgeMs = 24 * 60 * 60 * 1000;

export function osListsOld(plan: OsPlan, now = Date.now()): boolean {
  const at = Date.parse(plan.refreshed_at);
  return Number.isNaN(at) || now - at > osListsMaxAgeMs;
}

/** The packages one button installs; what is shown only belongs to none. */
export function osGroupPackages(plan: OsPlan, group: OsGroup): OsPackage[] {
  return plan.packages.filter((p) => (group === 'all' ? p.kind === 'security' || p.kind === 'regular' : p.kind === group));
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const isPlan = (v: unknown): v is OsPlan =>
  isObj(v) && typeof v.id === 'string' && Array.isArray(v.packages) && v.packages.every((p) => isObj(p) && typeof p.name === 'string' && typeof p.to === 'string' && typeof p.kind === 'string');

function resultText(action: OsAction, code: string): OsMessage {
  if (code === 'success') return { text: action === 'repair' ? t.osDoneRepair : t.osDoneApply, tone: 'success' };
  if (code === 'already_in_state') return { text: t.osNothing, tone: 'information' };
  const known: Record<string, string> = {
    os_busy: t.osErrBusy,
    busy: t.osErrBusy,
    plan_changed: t.osErrPlanChanged,
    not_enough_space: t.osErrSpace,
    os_needs_system: t.osErrNeedsSystem,
    os_broken: t.osErrBroken,
    os_no_fallback: t.osErrNoFallback,
    os_boot_restored: t.osErrBootRestored,
    package_install_failed: t.osErrInstall,
    partial: t.osErrPartial,
    admin_required: t.plgErrAdmin,
    network: t.errorNetwork,
  };
  return { text: known[code] ?? fmt('osErrOther', { code }), tone: code === 'busy' || code === 'os_busy' ? 'information' : 'critical' };
}

/**
 * What a finished check found, in words. null: a source did not answer and
 * nothing was found, so the card's warning says all there is to say.
 */
export function osCheckedMessage(plan: OsPlan): OsMessage | null {
  const n = osGroupPackages(plan, 'all').length;
  if (n > 0) return { text: n === 1 ? t.osFoundOne : fmt('osFound', { n }), tone: 'information' };
  if (plan.incomplete) return null;
  if (osGroupPackages(plan, 'kernel').length > 0) return { text: t.osFoundKernel, tone: 'information' };
  if (plan.packages.some((p) => p.kind === 'system')) return { text: t.osFoundSystem, tone: 'information' };
  if (osGroupPackages(plan, 'tailscale').length > 0) return { text: t.osFoundTailscale, tone: 'information' };
  return { text: t.osFoundNone, tone: 'success' };
}

export function createOsUpdates(pollMs = 2000) {
  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let reason = $state('');
  let plan = $state<OsPlan | null>(null);
  let running = $state<{ action: OsAction; operation: OsOperation | null } | null>(null);
  let sending = $state(false);
  let message = $state<OsMessage | null>(null);
  let alive = true;
  let timer: ReturnType<typeof setTimeout> | undefined;

  async function load(): Promise<void> {
    const r = await getJSON('/api/v1/os', fetch, 30000);
    if (!alive) return;
    const b = r.ok ? r.body : null;
    if (!isObj(b) || b.schema_version !== 1 || typeof b.reason !== 'string') {
      phase = 'error';
      return;
    }
    reason = b.reason;
    plan = isPlan(b.plan) ? b.plan : null;
    phase = 'ready';
    const other = isObj(b.running) ? b.running : null;
    if (running === null && other && typeof other.name === 'string' && typeof other.id === 'string') {
      const action = other.name.replace('os.', '') as OsAction;
      running = { action, operation: null };
      follow(action, other.id);
    }
  }

  function follow(action: OsAction, id: string): void {
    clearTimeout(timer);
    timer = setTimeout(() => void ask(action, id), pollMs);
  }

  async function ask(action: OsAction, id: string): Promise<void> {
    const r = await getJSON('/api/v1/os/operation?operation=' + encodeURIComponent(id), fetch, 30000);
    if (!alive) return;
    if (!r.ok) {
      // The service or the broker may be gone for a moment; the work runs on.
      if (['network', 'unavailable', 'rate_limited'].includes(r.code)) return follow(action, id);
      running = null;
      if (r.code !== 'operation_not_found') message = resultText(action, r.code);
      return load();
    }
    const o = isObj(r.body) && isObj(r.body.operation) ? (r.body.operation as unknown as OsOperation) : null;
    if (o === null || !o.done) {
      running = { action, operation: o };
      return follow(action, id);
    }
    const code = o.result ?? 'internal';
    // The new list first, so that the old one is not offered again.
    await load();
    // What a check found is read from the new list.
    const said = action === 'refresh' && code === 'success' ? (plan && osCheckedMessage(plan)) : resultText(action, code);
    if (said?.tone === 'success') showToast(said.text, 'os-message');
    else message = said;
    running = null;
  }

  async function run(action: OsAction, group?: OsGroup): Promise<void> {
    if (sending || running) return;
    sending = true;
    message = null;
    const body = action === 'apply' ? { action, plan: plan?.id ?? '', group } : { action };
    const r = await withAdmin(
      () => postJSON('/api/v1/os/action', body, fetch, 30000),
      (x) => !x.ok && x.code === 'admin_required',
    );
    sending = false;
    if (r === null || !alive) return;
    const id = r.ok && isObj(r.body) && typeof r.body.operation === 'string' ? r.body.operation : null;
    if (!r.ok || id === null) {
      message = resultText(action, r.ok ? 'shape' : r.code);
      if (!r.ok && r.code === 'plan_changed') await load();
      return;
    }
    running = { action, operation: null };
    follow(action, id);
  }

  return {
    get phase() {
      return phase;
    },
    get reason() {
      return reason;
    },
    get plan() {
      return plan;
    },
    get running() {
      return running;
    },
    get busy() {
      return sending || running !== null;
    },
    get message() {
      return message;
    },
    load,
    run,
    stop(): void {
      alive = false;
      clearTimeout(timer);
    },
  };
}

export type OsUpdates = ReturnType<typeof createOsUpdates>;
