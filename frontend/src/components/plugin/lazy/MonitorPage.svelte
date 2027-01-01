<script lang="ts">
  import { onMount } from 'svelte';
  import PageHeader from '../../PageHeader.svelte';
  import { isPhone } from '../../../lib/phone.svelte';
  import MonitorChart from './MonitorChart.svelte';
  import Dialog from '../../Dialog.svelte';
  import FormMessage from '../../FormMessage.svelte';
  import { t, fmt, msg } from '../../../lib/i18n';
  import { formatBytes, formatDateTime } from '../../../lib/format';
  import { pluginName, type PluginEntry } from '../../../lib/plugins.svelte';
  import { waitText } from '../../../lib/authErrors';
  import { withAdmin } from '../../../lib/admin.svelte';
  import {
    checkName,
    everyText,
    loadHistory,
    loadMonitor,
    monitorPage,
    runMonitorCheck,
    saveMonitorSettings,
    stateText,
    type MonitorCheck,
    type MonitorHistory,
    type MonitorJob,
  } from '../../../lib/monitor.svelte';

  // The page of the plugin Überwachung, #/x/monitor/overview (ADR 0031 M5 and
  // M11, ORB-MON-008, -019): a compiled core page under Erweiterungen, no menu
  // entry of its own. Three areas (Hardware, Speicher, Updates und Software),
  // each with its last run and one "Jetzt prüfen"; the intervals and the
  // switch of the history stand in a dialog. The data comes from the routes of
  // the core; no plugin process runs for this page.
  interface Props {
    plugin: PluginEntry;
    view: string;
  }
  let { plugin }: Props = $props();

  let loading = $state(true);
  let loadError = $state(false);
  let running = $state<string | null>(null);
  let runError = $state('');
  // The rate limit of "Jetzt prüfen" per job: after a run the button waits.
  let lockUntil = $state<Record<string, number>>({});
  let now = $state(Date.now());
  let settingsOpen = $state(false);
  let saving = $state(false);
  let saveError = $state('');
  // The dialog works on a copy; cancel leaves the loaded state untouched.
  let draft = $state<Record<string, { on: boolean; every_min: number }>>({});
  let draftHistory = $state(false);
  let history = $state<MonitorHistory | null>(null);
  let span = $state<'day' | 'month'>('day');
  let chosen = $state<'temp' | 'fan' | 'memory'>('temp');

  const data = $derived(monitorPage());

  onMount(() => {
    const timer = setInterval(() => (now = Date.now()), 1000);
    void reload();
    return () => clearInterval(timer);
  });

  async function reload(): Promise<void> {
    loading = true;
    const answer = await loadMonitor();
    loading = false;
    loadError = !answer.ok;
    history = answer.ok && answer.value.history ? await loadHistory() : null;
  }

  // The checks by id, each with its job.
  const rows = $derived(new Map((data?.jobs ?? []).flatMap((job) => job.checks.map((check) => [check.id, { job, check }] as const))));
  const stateOf = (id: string): string => {
    const row = rows.get(id);
    return !row ? 'never' : row.job.on ? row.check.state : 'off';
  };
  const param = (id: string, name: string): unknown => (rows.get(id)?.check.params as Record<string, unknown> | undefined)?.[name];
  const num = (id: string, name: string): number | null => {
    const v = param(id, name);
    return typeof v === 'number' ? v : null;
  };
  const checks = $derived<MonitorCheck[]>((data?.jobs ?? []).flatMap((j) => j.checks.map((c) => ({ ...c, state: j.on ? c.state : 'off' }))));
  const hints = $derived(checks.filter((c) => c.state === 'finding' || c.state === 'failed').length);
  const good = $derived(checks.filter((c) => c.state === 'ok').length);

  // The three areas and the jobs one "Jetzt prüfen" of each runs.
  const areaJobs = { hardware: ['sensors'], storage: ['sensors', 'health'], software: ['release', 'applist', 'os', 'apps', 'auto'] } as const;
  type Area = keyof typeof areaJobs;
  const runnable = (area: Area): MonitorJob[] => (data?.jobs ?? []).filter((j) => j.on && (areaJobs[area] as readonly string[]).includes(j.id) && (lockUntil[j.id] ?? 0) <= now);
  const areaWait = (area: Area): number => {
    const waits = (data?.jobs ?? []).filter((j) => j.on && (areaJobs[area] as readonly string[]).includes(j.id)).map((j) => Math.ceil(((lockUntil[j.id] ?? 0) - now) / 1000));
    return waits.length > 0 && waits.every((w) => w > 0) ? Math.min(...waits) : 0;
  };

  async function runNow(area: Area): Promise<void> {
    if (running !== null) return;
    const jobs = runnable(area);
    if (jobs.length === 0) return;
    running = area;
    runError = '';
    let ran = false;
    for (const job of jobs) {
      const result = await runMonitorCheck(job.id);
      if (result.ok) {
        ran = true;
        // The service rate limits a manual run per job to one a minute.
        lockUntil = { ...lockUntil, [job.id]: Date.now() + 60_000 };
        continue;
      }
      if (result.code === 'rate_limited' && result.retryAfter) {
        lockUntil = { ...lockUntil, [job.id]: Date.now() + result.retryAfter * 1000 };
      }
      runError = result.retryAfter ? waitText(result.retryAfter) : t.monRunError;
    }
    running = null;
    if (ran) await reload();
  }

  const lastRun = (area: Area): string => {
    const stamps = (data?.jobs ?? []).filter((j) => (areaJobs[area] as readonly string[]).includes(j.id) && j.last_run).map((j) => j.last_run as string);
    const formatted = stamps.length > 0 ? formatDateTime(stamps.sort().at(-1) as string) : null;
    return formatted ? fmt('monLastRun', { at: formatted }) : t.monNever;
  };

  // ---- the history ----------------------------------------------------------
  const DAY = 86_400_000;
  const points = (series: string) => (history?.[span]?.[series] ?? []);
  const chartFrom = $derived(span === 'day' ? now - DAY : now - 30 * DAY);
  // A gap is more than twice the usual distance of two values.
  const gapFor = (series: 'temp' | 'fan' | 'memory'): number =>
    span === 'day' ? 2.5 * 60_000 * (data?.jobs.find((j) => j.id === (series === 'memory' ? 'apps' : 'sensors'))?.every_min ?? 5) : 1.5 * DAY;
  const memoryText = (kib: number): string => formatBytes(kib * 1024) ?? '–';
  const valueText = (series: 'temp' | 'fan' | 'memory', v: number): string =>
    series === 'temp' ? fmt('monCelsius', { n: Math.round(v) }) : series === 'fan' ? fmt('monRpm', { n: Math.round(v) }) : memoryText(v);
  const seriesName = { temp: () => checkName('temperature'), fan: () => checkName('fan'), memory: () => t.monAppsMemory };
  const limitLines = $derived(
    chosen === 'temp' && history
      ? [
          { at: history.limits.temp_relevant, text: fmt('monLimitRelevant', { value: fmt('monCelsius', { n: history.limits.temp_relevant }) }) },
          { at: history.limits.temp_critical, text: fmt('monLimitCritical', { value: fmt('monCelsius', { n: history.limits.temp_critical }) }), critical: true },
        ]
      : [],
  );
  /** How often a state series was a finding, for its strip. */
  const bad = (series: string): number => points(series).filter((p) => p.value > 0).length;

  interface Tile {
    id: string;
    series?: 'temp' | 'fan' | 'memory';
    name: string;
    state: string;
    value: string;
  }
  const tiles = $derived<Tile[]>([
    { id: 'temperature', series: 'temp', name: checkName('temperature'), state: stateOf('temperature'), value: num('temperature', 'celsius') === null ? '–' : valueText('temp', num('temperature', 'celsius') as number) },
    { id: 'fan', series: 'fan', name: checkName('fan'), state: stateOf('fan'), value: num('fan', 'rpm') === null ? '–' : valueText('fan', num('fan', 'rpm') as number) },
    { id: 'power', name: checkName('power'), state: stateOf('power'), value: stateOf('power') === 'ok' ? t.monPowerStable : '–' },
    ...(num('apps', 'memory_kib') === null ? [] : [{ id: 'memory', series: 'memory' as const, name: t.monAppsMemory, state: 'none', value: memoryText(num('apps', 'memory_kib') as number) }]),
  ]);

  // ---- the volumes and the software rows ------------------------------------
  const volumes = $derived(Object.entries((param('disk', 'volumes') as Record<string, number> | undefined) ?? {}).sort(([a], [b]) => a.localeCompare(b)));
  const fullText = (mount: string): string => {
    const days = history?.full_in_days[mount];
    return days === undefined ? '' : fmt('monFullIn', { n: days });
  };

  interface Row {
    id: string;
    detail: string;
    href?: string;
  }
  function softwareDetail(id: string): string {
    const version = param(id, 'version');
    const count = num(id, 'count');
    const apps = num('apps', 'apps');
    if (id === 'release' && typeof version === 'string') return fmt('monVersionThere', { version });
    if ((id === 'system' || id === 'app_updates' || id === 'own_images') && count !== null) return fmt('monCountWaiting', { count });
    if (id === 'apps' && apps !== null) return fmt('monAppsCount', { count: apps });
    if (id === 'auto_update') return t.monAutoWindow;
    return '';
  }
  const software = $derived<Row[]>(
    ['release', 'system', 'apps', 'app_updates', 'auto_update', 'applist', 'own_images']
      .filter((id) => rows.has(id))
      .map((id) => ({
        id,
        detail: softwareDetail(id),
        href: stateOf(id) !== 'finding' ? undefined : id === 'release' || id === 'system' ? '#/settings/update' : '#/plugins',
      })),
  );

  function openSettings(): void {
    const jobs = data?.jobs ?? [];
    draft = Object.fromEntries(jobs.map((j) => [j.id, { on: j.on, every_min: j.every_min }]));
    draftHistory = !!data?.history;
    saveError = '';
    settingsOpen = true;
  }

  async function save(): Promise<void> {
    const jobs = (data?.jobs ?? []).map((j) => ({ id: j.id, on: draft[j.id]?.on ?? j.on, every_min: draft[j.id]?.every_min ?? j.every_min }));
    saving = true;
    saveError = '';
    const result = await withAdmin(
      () => saveMonitorSettings(jobs, draftHistory),
      (r) => !r.ok && r.code === 'admin_required',
    );
    saving = false;
    if (result === null) return; // the administration mode was closed
    if (!result.ok) {
      saveError = result.retryAfter ? waitText(result.retryAfter) : t.monSaveError;
      return;
    }
    settingsOpen = false;
    await reload();
  }
</script>

{#snippet dot(value: string)}
  <span class="state" data-state={value}><span class="dot" aria-hidden="true"></span>{stateText(value)}</span>
{/snippet}

{#snippet head(area: Area, title: string)}
  <div class="area-head">
    <h2>{title}</h2>
    <span class="secondary">{lastRun(area)}</span>
    <button type="button" class="run" data-testid="mon-run-{area}" disabled={running !== null || runnable(area).length === 0} onclick={() => void runNow(area)}>
      {running === area ? t.monRunning : areaWait(area) > 0 ? waitText(areaWait(area)) : t.monRunNow}
    </button>
  </div>
{/snippet}

{#snippet strip(series: string, name: string)}
  {#if history && points(series).length > 0}
    <span class="strip" role="img" aria-label={fmt('monStripLabel', { name, total: points(series).length, count: bad(series) })}>
      {#each points(series).slice(-48) as p (p.at)}
        <i class:bad={p.value > 0}></i>
      {/each}
    </span>
  {/if}
{/snippet}

<!-- The controls of the head stand left of the user menu, which is top right on
     every page; on a phone they get their own row below the bar. -->
{#snippet controls()}
    <span class="pill" data-testid="mon-hints">{fmt('monHints', { n: hints })}</span>
    <span class="pill" data-testid="mon-good">{fmt('monGood', { n: good })}</span>
    {#if data?.history}
      <span class="range" role="group" aria-label={t.monRange}>
        <button type="button" aria-pressed={span === 'day'} onclick={() => (span = 'day')}>{t.monRangeDay}</button>
        <button type="button" aria-pressed={span === 'month'} onclick={() => (span = 'month')}>{t.monRangeMonth}</button>
      </span>
    {/if}
    <button type="button" onclick={openSettings}>{t.monSettings}</button>
{/snippet}

<PageHeader title={pluginName(plugin)} aside={data && !isPhone() ? controls : undefined} />

<div class="page">
  {#if data && isPhone()}<div class="top">{@render controls()}</div>{/if}
  <p class="back"><a href="#/plugins">{t.plgBackToList}</a></p>

  {#if loading && !data}
    <p role="status" class="secondary">{t.plgPartLoading}</p>
  {:else if loadError && !data}
    <FormMessage tone="critical">{t.monLoadError}</FormMessage>
  {:else if data}
    {#if runError}<FormMessage tone="critical">{runError}</FormMessage>{/if}
    <section class="box" aria-label={t.monAreaHardware}>
      {@render head('hardware', t.monAreaHardware)}
      <ul class="tiles">
        {#each tiles as tile (tile.id)}
          <li class="tile" class:chosen={data.history && tile.series === chosen}>
            <div class="tile-head">
              <strong>{tile.name}</strong>
              {#if tile.state !== 'none'}{@render dot(tile.state)}{/if}
            </div>
            <div class="value">{tile.value}</div>
            {#if data.history && tile.series}
              <button type="button" class="pick" aria-pressed={tile.series === chosen} aria-label={fmt('monShowChart', { name: tile.name })} onclick={() => (chosen = tile.series ?? 'temp')}>
                <MonitorChart small points={points(tile.series)} from={chartFrom} to={now} gapMs={gapFor(tile.series)} label={tile.name} start="" end="" />
              </button>
            {:else if tile.id === 'power'}
              {@render strip('power', tile.name)}
            {/if}
          </li>
        {/each}
      </ul>
      {#if data.history}
        {#if points(chosen).length > 0}
          <MonitorChart
            points={points(chosen)}
            from={chartFrom}
            to={now}
            gapMs={gapFor(chosen)}
            lines={limitLines}
            label={fmt('monChartLabel', { name: seriesName[chosen](), value: valueText(chosen, points(chosen).at(-1)?.value ?? 0) })}
            start={span === 'day' ? t.monAgoDay : t.monAgoMonth}
            end={t.monNow}
          />
        {:else}
          <p class="secondary">{t.monNoValues}</p>
        {/if}
      {:else}
        <p class="secondary">{t.monHistoryOff}</p>
      {/if}
    </section>

    <div class="lower">
      <section class="box" aria-label={t.monAreaStorage}>
        {@render head('storage', t.monAreaStorage)}
        <ul class="rows">
          <li class="row">
            <span class="name">{checkName('disk')}</span>
            <span class="detail"></span>
            {@render dot(stateOf('disk'))}
          </li>
          {#each volumes as [mount, percent] (mount)}
            <li class="row volume">
              <span class="name mono">{mount}</span>
              <span class="detail">
                <meter min="0" max="100" high={history?.limits.storage_relevant ?? 85} value={percent} aria-label={mount}></meter>
                <span class="secondary">{fullText(mount)}</span>
              </span>
              <span>{fmt('monPercent', { n: Math.round(percent) })}</span>
            </li>
          {/each}
          <li class="row">
            <span class="name">{checkName('raid')}</span>
            <span class="detail">{@render strip('raid', checkName('raid'))}</span>
            {@render dot(stateOf('raid'))}
          </li>
          <li class="row">
            <span class="name">{checkName('drive_health')}</span>
            <span class="detail">{@render strip('drive', checkName('drive_health'))}</span>
            {@render dot(stateOf('drive_health'))}
          </li>
        </ul>
      </section>

      <section class="box" aria-label={t.monAreaSoftware}>
        {@render head('software', t.monAreaSoftware)}
        <ul class="rows">
          {#each software as row (row.id)}
            <li class="row">
              <span class="name">{checkName(row.id)}</span>
              <span class="detail secondary">
                {row.detail}
                {#if row.id === 'apps'}{@render strip('apps', checkName('apps'))}{/if}
                {#if row.href}<a href={row.href}>{t.monView}</a>{/if}
              </span>
              {@render dot(stateOf(row.id))}
            </li>
          {/each}
        </ul>
      </section>
    </div>
  {/if}
</div>

{#if settingsOpen}
  <Dialog id="mon-settings" title={t.monSettingsTitle} busy={saving} onclose={() => (settingsOpen = false)} wide>
    <p class="secondary">{t.monSettingsIntro}</p>
    <label class="on">
      <input type="checkbox" bind:checked={draftHistory} data-testid="mon-history" />
      {t.monHistorySwitch}
    </label>
    <p class="secondary">{t.monHistoryHelp}</p>
    <ul class="settings-list">
      {#each data?.jobs ?? [] as job (job.id)}
        <li class="setting">
          <label class="on">
            <input
              type="checkbox"
              checked={draft[job.id]?.on ?? job.on}
              onchange={(e) => (draft[job.id] = { ...draft[job.id], on: e.currentTarget.checked, every_min: draft[job.id]?.every_min ?? job.every_min })}
            />
            {msg(`monJob.${job.id}`)}
          </label>
          <label class="every-field">
            <span>{t.monEveryLabel}</span>
            <select
              value={draft[job.id]?.every_min ?? job.every_min}
              onchange={(e) => (draft[job.id] = { on: draft[job.id]?.on ?? job.on, every_min: Number(e.currentTarget.value) })}
            >
              {#each job.choices_min as choice (choice)}
                <option value={choice}>{everyText(choice)}</option>
              {/each}
            </select>
          </label>
        </li>
      {/each}
    </ul>
    {#if saveError}<FormMessage tone="critical">{saveError}</FormMessage>{/if}
    <div class="buttons">
      <button type="button" onclick={() => (settingsOpen = false)} disabled={saving}>{t.monCancel}</button>
      <button type="button" class="primary" onclick={() => void save()} disabled={saving}>{t.monSave}</button>
    </div>
  </Dialog>
{/if}

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
  }
  .top,
  .area-head,
  .tile-head,
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }
  .back {
    margin: 0;
    font-size: var(--text-sm);
  }
  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
  .pill {
    border: 1px solid var(--color-border);
    border-radius: 999px;
    padding: var(--space-1) var(--space-3);
    font-size: var(--text-sm);
  }
  .range button[aria-pressed='true'] {
    background: var(--color-accent);
    color: var(--color-accent-fg);
  }
  .box {
    background: var(--color-surface);
    border-radius: 0.75rem;
    padding: var(--space-3);
    min-width: 0;
  }
  h2 {
    margin: 0;
    font-size: 1.05rem;
  }
  .run {
    margin-inline-start: auto;
  }
  .tiles,
  .rows,
  .settings-list {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(11rem, 1fr));
    gap: var(--space-2);
    margin-block: var(--space-2);
  }
  .tile {
    border: 1px solid var(--color-border);
    border-radius: 0.5rem;
    padding: var(--space-2);
  }
  .tile.chosen {
    border-color: var(--color-accent);
  }
  .tile-head {
    justify-content: space-between;
  }
  .value {
    font-size: 1.4rem;
    font-weight: var(--weight-semibold);
  }
  .pick {
    display: block;
    width: 100%;
    border: 0;
    padding: 0;
    background: none;
  }
  .lower {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
  }
  @media (min-width: 60rem) {
    .lower {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    }
  }
  .row {
    border-top: 1px solid var(--color-border);
    min-height: 2.1rem;
    flex-wrap: nowrap;
  }
  .name {
    font-weight: var(--weight-semibold);
    flex: 0 0 11rem;
    overflow-wrap: anywhere;
  }
  .detail {
    flex: 1;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    min-width: 0;
  }
  meter {
    width: 10rem;
    max-width: 100%;
  }
  .state {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
    font-size: var(--text-sm);
  }
  .dot {
    width: 0.6rem;
    height: 0.6rem;
    border-radius: 50%;
    background: var(--color-border);
  }
  .state[data-state='ok'] .dot {
    background: var(--color-success-fg);
  }
  .state[data-state='finding'],
  .state[data-state='failed'] {
    color: var(--color-critical-fg);
  }
  .state[data-state='finding'] .dot,
  .state[data-state='failed'] .dot {
    background: var(--color-critical-fg);
    border-radius: 1px;
  }
  .strip {
    display: inline-flex;
    align-items: flex-end;
    gap: 1px;
    height: 1rem;
    width: 100%;
    max-width: 9rem;
    overflow: hidden;
  }
  .strip i {
    flex: 1 1 0;
    min-width: 0;
    height: 60%;
    background: var(--color-success-fg);
    opacity: 0.5;
  }
  .strip i.bad {
    height: 100%;
    background: var(--color-critical-fg);
    opacity: 1;
  }
  .settings-list {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr));
    gap: var(--space-2);
  }
  .setting {
    display: grid;
    gap: var(--space-1);
  }
  .on {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    font-weight: var(--weight-semibold);
  }
  .every-field {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding-inline-start: 1.5rem;
  }
  .buttons {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
    margin-top: var(--space-3);
  }
  @media (max-width: 39.999rem) {
    .row {
      flex-wrap: wrap;
    }
  }
</style>
