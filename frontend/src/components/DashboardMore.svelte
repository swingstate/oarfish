<script lang="ts">
  import { onMount } from 'svelte';
  import Card from './Card.svelte';
  import { activityHash } from '../lib/activityTab';
  import { appName } from '../lib/appTemplates';
  import { backupState, loadBackupState } from '../lib/backupState.svelte';
  import { fetchChanges, kindOf, type Change } from '../lib/changes';
  import { formatBytes, formatDateTime, formatDay } from '../lib/format';
  import { fmt, has, msg, t } from '../lib/i18n';
  import { osGroupPackages, osListsOld, type OsPlan } from '../lib/os.svelte';
  import { appsPage, backupPage, dashboardContainers, getJSON, type ContainerList } from '../lib/plugins.svelte';
  import { fetchUpdateState, type UpdateState } from '../lib/update';
  import { fetchUsage, type Usage } from '../lib/usage';
  import { SETTINGS_UPDATE_HASH } from '../lib/settingsArea';

  // The last row of the Dashboard: what takes the memory, and whether anything
  // waits for the person. Only what Oarfish already knows is shown; nothing here
  // starts a check or reaches out to the internet.
  let { stale = false, everyMs = 10000 }: { stale?: boolean; everyMs?: number } = $props();

  const rowsShown = 5;
  const changesShown = 3;

  let usage = $state<Usage | null>(null);
  let containers = $state<ContainerList | null>(null);
  let update = $state<UpdateState | null>(null);
  let os = $state<{ reason: string; plan: OsPlan | null } | null>(null);
  let changes = $state<Change[] | null>(null);

  const apps = $derived(appsPage());
  const backup = $derived(backupPage());

  async function loadOs(): Promise<{ reason: string; plan: OsPlan | null } | null> {
    const r = await getJSON('/api/v1/os', fetch, 30000);
    const b = r.ok ? (r.body as { schema_version?: unknown; reason?: unknown; plan?: OsPlan | null } | null) : null;
    if (b?.schema_version !== 1 || typeof b.reason !== 'string') return null;
    return { reason: b.reason, plan: b.plan && Array.isArray(b.plan.packages) ? b.plan : null };
  }

  onMount(() => {
    let alive = true;
    let timer: ReturnType<typeof setInterval> | undefined;
    // Memory is read while the page is seen (ORB-DASH-006); the rest once, when it opens.
    async function read(): Promise<void> {
      const u = await fetchUsage();
      if (alive && u) usage = u;
    }
    const start = () => {
      if (timer !== undefined || document.hidden) return;
      void read();
      timer = setInterval(() => void read(), everyMs);
    };
    const stop = () => {
      clearInterval(timer);
      timer = undefined;
    };
    const onVisibility = () => (document.hidden ? stop() : start());
    document.addEventListener('visibilitychange', onVisibility);
    start();
    void fetchUpdateState().then((r) => alive && r.ok && (update = r.state));
    void loadOs().then((r) => alive && (os = r));
    void fetchChanges().then((r) => alive && (changes = r?.changes ?? null));
    return () => {
      alive = false;
      stop();
      document.removeEventListener('visibilitychange', onVisibility);
    };
  });

  // The plugin list may arrive after the card.
  $effect(() => {
    if (apps) void dashboardContainers(apps.plugin.id).then((r) => r.ok && (containers = r.value));
  });
  $effect(() => {
    if (backup) void loadBackupState();
  });

  interface Use {
    name: string;
    app: boolean;
    bytes: number;
  }
  // The user manager's unit holds the containers of the apps, which have rows of their own.
  const userManager = /^user@\d+\.service$/;
  const uses = $derived.by((): Use[] => {
    if (!usage) return [];
    const out: Use[] = [];
    for (const u of usage.units) {
      if (u.memory_bytes && !userManager.test(u.name)) out.push({ name: u.name.replace(/\.service$/, ''), app: false, bytes: u.memory_bytes });
    }
    for (const row of (containers?.engines ?? []).flatMap((e) => e.rows)) {
      if (row.state !== 'running') continue;
      const parts = (usage.containers ?? []).filter((c) => c.id === row.id || c.id === row.part_id || row.part_ids?.includes(c.id));
      const measured = parts.reduce((sum, p) => sum + (p.memory_bytes ?? 0), 0);
      const bytes = measured || (row.memory_kib ?? 0) * 1024;
      if (bytes) out.push({ name: appName(row), app: true, bytes });
    }
    return out.sort((a, b) => b.bytes - a.bytes || a.name.localeCompare(b.name)).slice(0, rowsShown);
  });

  type Mark = 'ok' | 'todo' | 'unknown';
  interface Check {
    id: string;
    label: string;
    text: string;
    mark: Mark;
    href: string;
  }

  const oarfishCheck = (u: UpdateState | null): { text: string; mark: Mark } => {
    if (!u) return { text: t.unknownValue, mark: 'unknown' };
    if (u.available) return { text: fmt('moreUpdateAvailable', { version: u.available.version }), mark: 'todo' };
    if (u.check.state !== 'ok') return { text: t.moreNotChecked, mark: 'unknown' };
    const day = formatDay(u.check.checked_at);
    return { text: day ? fmt('moreCurrentAsOf', { day }) : t.moreCurrent, mark: 'ok' };
  };

  const osCheck = (o: typeof os): { text: string; mark: Mark } => {
    if (!o || o.reason !== '') return { text: t.unknownValue, mark: 'unknown' };
    const plan = o.plan;
    if (!plan) return { text: t.moreNotChecked, mark: 'unknown' };
    if (plan.broken) return { text: t.moreOsBroken, mark: 'todo' };
    const n = osGroupPackages(plan, 'all').length + osGroupPackages(plan, 'kernel').length + osGroupPackages(plan, 'tailscale').length;
    if (n > 0) {
      const security = osGroupPackages(plan, 'security').length;
      return { text: security > 0 ? fmt('moreOsOpenSecurity', { n, security }) : n === 1 ? t.moreOsOpenOne : fmt('moreOsOpen', { n }), mark: 'todo' };
    }
    if (plan.reboot) return { text: t.moreOsReboot, mark: 'todo' };
    const day = formatDay(plan.refreshed_at);
    if (plan.incomplete || osListsOld(plan)) return { text: day ? fmt('moreNotCheckedSince', { day }) : t.moreNotChecked, mark: 'unknown' };
    return { text: day ? fmt('moreCurrentAsOf', { day }) : t.moreCurrent, mark: 'ok' };
  };

  const backupCheck = (): { text: string; mark: Mark; href: string } => {
    if (!backup) return { text: t.moreBackupOff, mark: 'unknown', href: '#/plugins' };
    const href = `#/x/${backup.plugin.id}/${backup.c.view}`;
    const state = backupState();
    // With the reminder off nothing is compared, so nothing can be said.
    if (!state || !state.notice) return { text: t.moreBackupUnchecked, mark: 'unknown', href };
    if (state.pending) return { text: t.moreBackupPending, mark: 'todo', href };
    const made = formatDay(changes?.find((c) => c.action === 'backup_created' && c.result === 'success')?.time);
    return { text: made ? fmt('moreBackupDoneOn', { day: made }) : t.moreBackupDone, mark: 'ok', href };
  };

  const checks = $derived<Check[]>([
    { id: 'oarfish', label: 'Oarfish', ...oarfishCheck(update), href: SETTINGS_UPDATE_HASH },
    { id: 'os', label: t.moreOs, ...osCheck(os), href: SETTINGS_UPDATE_HASH },
    { id: 'backup', label: t.moreBackup, ...backupCheck() },
  ]);

  // Sign-ins are on the page Aktivität; here stands what changed something.
  const recent = $derived((changes ?? []).filter((c) => kindOf(c.action) !== 'login').slice(0, changesShown));
  const actionText = (a: string) => (has(`auditAction.${a}`) ? msg(`auditAction.${a}`) : has(`accAct.${a}`) ? msg(`accAct.${a}`) : a);
</script>

<div class="more-box">
  <div class="more-row">
    {#if uses.length > 0}
      <Card id="memory-users" title={t.moreMemTitle} icon="activity" {stale}>
        <ul class="list">
          {#each uses as use (`${use.app}/${use.name}`)}
            <li data-testid="memory-user">
              <span class="name" title={use.name}>{use.name}</span>
              <span class="kind">{use.app ? t.moreKindApp : t.moreKindService}</span>
              <span class="bar" aria-hidden="true"><span style:width="{(100 * use.bytes) / uses[0]!.bytes}%"></span></span>
              <span class="value num">{formatBytes(use.bytes)}</span>
            </li>
          {/each}
        </ul>
        <p class="link">
          <a href={activityHash.services} data-testid="memory-users-all">{t.moreMemAll}</a>
          {#if usage?.memory_estimated}<span class="hint">{t.moreEstimated}</span>{/if}
        </p>
      </Card>
    {/if}
    <Card id="all-good" title={t.moreCheckTitle} icon="info" {stale}>
      <ul class="list checks">
        {#each checks as check (check.id)}
          <li data-testid="check-{check.id}" data-mark={check.mark}>
            <span class="dot" aria-hidden="true"></span>
            <a class="name" href={check.href}>{check.label}</a>
            <span class="value">{check.text}</span>
          </li>
        {/each}
      </ul>
      {#if recent.length > 0}
        <h3>{t.moreRecent}</h3>
        <ul class="list recent">
          {#each recent as change, i (i)}
            <li data-testid="recent-change">
              <span class="name">{actionText(change.action)}{change.result === 'success' ? '' : ` (${t.accFailedMark})`}</span>
              <span class="value hint num">{formatDateTime(change.time)}</span>
            </li>
          {/each}
        </ul>
      {/if}
      <p class="link"><a href={activityHash.changes} data-testid="changes-all">{t.moreRecentAll}</a></p>
    </Card>
  </div>
</div>

<style>
  .more-box {
    container-type: inline-size;
    min-height: 0;
  }

  .more-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--grid-gap);
  }

  @container (min-width: 58rem) {
    .more-row {
      grid-auto-flow: column;
      grid-auto-columns: minmax(0, 1fr);
      grid-template-columns: none;
    }
  }

  /* A laptop window: the two cards take what is left below the others. They stay as high as their content
     while there is room; in a lower window (alerts, a browser with many bars) their lists scroll inside,
     so the page itself does not. */
  @media (min-width: 60rem) and (min-height: 36rem) {
    @container (min-width: 58rem) {
      .more-row {
        height: 100%;
        grid-template-rows: minmax(0, max-content);
        align-content: start;
      }

      .more-row > :global(.card) {
        min-height: 0;
      }

      .more-row :global(.card > .body) {
        min-height: 0;
        overflow-y: auto;
        overscroll-behavior: contain;
      }
    }
  }

  .list {
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-sm);
  }

  li {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding: 0.1875rem 0;
    min-width: 0;
  }

  li + li {
    border-top: 1px solid var(--color-border);
  }

  .name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: var(--weight-semibold);
  }

  .kind,
  .hint {
    color: var(--color-text-secondary);
    font-weight: var(--weight-regular);
    white-space: nowrap;
  }

  .bar {
    flex: none;
    width: 30%;
    height: 0.375rem;
    margin-inline-start: auto;
    border-radius: 1rem;
    background: var(--color-border);
    overflow: hidden;
  }

  .bar span {
    display: block;
    height: 100%;
    background: var(--color-accent);
  }

  .value {
    margin-inline-start: auto;
    text-align: end;
  }

  .bar + .value {
    flex: none;
    min-width: 5.5rem;
    margin-inline-start: 0;
  }

  .dot {
    flex: none;
    width: 0.5rem;
    height: 0.5rem;
    border-radius: 50%;
    background: var(--color-text-secondary);
  }

  [data-mark='ok'] .dot {
    background: var(--color-success-fg);
  }

  [data-mark='todo'] .dot {
    background: var(--color-warning-fg);
  }

  .checks a {
    color: inherit;
    text-decoration: none;
  }

  .checks a:hover {
    text-decoration: underline;
  }

  h3 {
    margin: var(--space-2) 0 0;
    color: var(--color-text-secondary);
    font-size: var(--text-xs);
    font-weight: var(--weight-semibold);
    letter-spacing: 0.05em;
    text-transform: uppercase;
  }

  .link {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    margin-top: auto;
    font-size: var(--text-sm);
  }

  .link a {
    display: inline-flex;
    align-items: center;
    min-height: var(--target-min);
    font-weight: var(--weight-semibold);
    text-decoration: none;
  }

  .link a:hover {
    text-decoration: underline;
  }
</style>
