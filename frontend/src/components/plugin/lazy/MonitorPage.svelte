<script lang="ts">
  import { onMount } from 'svelte';
  import PageHeader from '../../PageHeader.svelte';
  import Dialog from '../../Dialog.svelte';
  import FormMessage from '../../FormMessage.svelte';
  import { t, fmt, msg } from '../../../lib/i18n';
  import { formatDateTime } from '../../../lib/format';
  import { pluginName, type PluginEntry } from '../../../lib/plugins.svelte';
  import { waitText } from '../../../lib/authErrors';
  import { withAdmin } from '../../../lib/admin.svelte';
  import {
    checkName,
    everyText,
    loadMonitor,
    monitorPage,
    runMonitorCheck,
    saveMonitorSettings,
    stateText,
    type MonitorJob,
  } from '../../../lib/monitor.svelte';

  // The page of the plugin Überwachung, #/x/monitor/overview (ADR 0031 M5,
  // ORB-MON-008): a compiled core page under Erweiterungen, no menu entry of
  // its own. One compact row per check with state, last run, interval and
  // "Jetzt prüfen"; the settings stand in a dialog. The data comes from the
  // routes of the core; no plugin process runs for this page.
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

  const data = $derived(monitorPage());
  const lockLeft = (job: string): number => Math.max(0, Math.ceil(((lockUntil[job] ?? 0) - now) / 1000));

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
  }

  async function runNow(job: MonitorJob): Promise<void> {
    if (running !== null || lockLeft(job.id) > 0) return;
    running = job.id;
    runError = '';
    const result = await runMonitorCheck(job.id);
    running = null;
    if (result.ok) {
      // The service rate limits a manual run per job to one a minute.
      lockUntil = { ...lockUntil, [job.id]: Date.now() + 60_000 };
      await reload();
      return;
    }
    if (result.code === 'rate_limited' && result.retryAfter) {
      lockUntil = { ...lockUntil, [job.id]: Date.now() + result.retryAfter * 1000 };
    }
    runError = result.retryAfter ? waitText(result.retryAfter) : t.monRunError;
  }

  function openSettings(): void {
    const jobs = data?.jobs ?? [];
    draft = Object.fromEntries(jobs.map((j) => [j.id, { on: j.on, every_min: j.every_min }]));
    saveError = '';
    settingsOpen = true;
  }

  async function save(): Promise<void> {
    const jobs = (data?.jobs ?? []).map((j) => ({ id: j.id, on: draft[j.id]?.on ?? j.on, every_min: draft[j.id]?.every_min ?? j.every_min }));
    saving = true;
    saveError = '';
    const result = await withAdmin(
      () => saveMonitorSettings(jobs),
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

  const lastRun = (job: MonitorJob, at?: string): string => {
    const stamp = at ?? job.last_run;
    const formatted = stamp ? formatDateTime(stamp) : null;
    return formatted ? fmt('monLastRun', { at: formatted }) : t.monNever;
  };
</script>

<div class="page">
  <PageHeader title={pluginName(plugin)} />
  <p class="back"><a href="#/plugins">{t.plgBackToList}</a></p>
  <p class="intro">{t.monIntro}</p>

  {#if loading && !data}
    <p role="status" class="secondary">{t.plgPartLoading}</p>
  {:else if loadError && !data}
    <FormMessage tone="critical">{t.monLoadError}</FormMessage>
  {:else if data}
    <div class="toolbar">
      <button type="button" class="settings-button" onclick={openSettings}>{t.monSettings}</button>
    </div>
    {#if runError}<FormMessage tone="critical">{runError}</FormMessage>{/if}
    <ul class="checks">
      {#each data.jobs as job (job.id)}
        {#each job.checks as check (check.id)}
          <li class="check" data-state={check.state}>
            <span class="name">{checkName(check.id)}</span>
            <span class="state">{stateText(job.on ? check.state : 'off')}</span>
            <span class="last secondary">{lastRun(job, check.at)}</span>
            <span class="every secondary">{everyText(job.every_min)}</span>
            <button
              type="button"
              class="run"
              disabled={running !== null || !job.on || lockLeft(job.id) > 0}
              onclick={() => void runNow(job)}
            >
              {running === job.id ? t.monRunning : lockLeft(job.id) > 0 ? waitText(lockLeft(job.id)) : t.monRunNow}
            </button>
          </li>
        {/each}
      {/each}
    </ul>
  {/if}
</div>

{#if settingsOpen}
  <Dialog id="mon-settings" title={t.monSettingsTitle} busy={saving} onclose={() => (settingsOpen = false)}>
    <p class="secondary">{t.monSettingsIntro}</p>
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
    gap: var(--space-3);
  }
  .back {
    margin: 0;
  }
  .intro,
  .secondary {
    color: var(--color-text-secondary);
  }
  .intro {
    margin: 0;
  }
  .toolbar {
    display: flex;
    justify-content: flex-end;
  }
  .checks {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--space-1);
  }
  .check {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-2) var(--space-3);
    padding-block: var(--space-2);
    border-top: 1px solid var(--color-border);
  }
  .name {
    font-weight: var(--weight-semibold);
    min-width: 11rem;
  }
  .state {
    min-width: 8rem;
  }
  .check[data-state='finding'] .state,
  .check[data-state='failed'] .state {
    color: var(--color-critical-fg);
  }
  .last,
  .every {
    font-size: var(--text-sm);
  }
  .run {
    margin-inline-start: auto;
  }
  .settings-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--space-3);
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
  /* Laptop window: the rows stay compact, so the page fits without scrolling. */
  @media (min-width: 60rem) and (max-height: 56rem) {
    .check {
      padding-block: var(--space-1);
    }
  }
  @media (max-width: 39.999rem) {
    .run {
      margin-inline-start: 0;
    }
  }
</style>
