<script lang="ts">
  import { onDestroy, type Snippet, untrack } from 'svelte';
  import Badge from '../../Badge.svelte';
  import Card from '../../Card.svelte';
  import Notice from '../../Notice.svelte';
  import Dialog from '../../Dialog.svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { fmt, has, t } from '../../../lib/i18n';
  import {
    fetchContainers,
    pluginErrorKey,
    sendContainerStep,
    useDocker,
    type Container,
    type ContainerList,
    type ContainerStep,
    type PluginEntry,
  } from '../../../lib/plugins.svelte';

  // The page Apps: the core's own list of the engines' containers, and behind
  // the second tab the plugin's view with the engine (ADR 0019 C5). The list is
  // read when the page is opened and after a step, never in the background.
  interface Props {
    plugin: PluginEntry;
    /** Counts changes of the engine's software; each one reads the list again. */
    generation?: number;
    settings?: Snippet;
  }
  let { plugin, generation = 0, settings }: Props = $props();
  let tab = $state<'apps' | 'settings'>('apps');
  let only = $state('');
  let filter = $state('');

  let list = $state<ContainerList | null>(null);
  let asked = $state<{ engine: string; row: Container; step: ContainerStep } | null>(null);
  // The confirmation to use a Docker that was there before: the id of what was seen.
  let using = $state<string | null>(null);
  let busy = $state(false);
  let error = $state<string | null>(null);
  let alive = true;
  onDestroy(() => (alive = false));

  const engineName = (engine: string): string => (engine === 'docker' ? 'Docker' : 'Podman');
  const errorText = (code: string, engine = 'podman'): string => (has('hostErr.' + code) ? fmt('hostErr.' + code, { object: engineName(engine) }) : t[pluginErrorKey(code)]);
  const stateText = (state: string): string => (state === 'running' ? t.cntRunning : state === 'exited' || state === 'stopped' || state === 'created' ? t.cntStopped : t.cntOther);
  const stepKeys = { start: 'cntStart', stop: 'cntStop', restart: 'cntRestart' } as const;
  const confirmKeys = { start: 'cntConfirmStart', stop: 'cntConfirmStop', restart: 'cntConfirmRestart' } as const;

  const stepsFor = (state: string): ContainerStep[] => (state === 'running' ? ['stop', 'restart'] : ['start']);

  async function load(): Promise<void> {
    const r = await fetchContainers(plugin.id);
    if (!alive) return;
    if (r.ok) {
      list = r.value;
      return;
    }
    list = null;
    error = errorText(r.code);
  }

  $effect(() => {
    void generation;
    untrack(() => void load());
  });

  const engines = $derived(list?.engines ?? []);
  const rows = $derived(engines.flatMap((e) => e.rows.map((row) => ({ engine: e.engine, row }))));
  const running = $derived(rows.filter((r) => r.row.state === 'running').length);
  const stopped = $derived(rows.filter((r) => stateText(r.row.state) === t.cntStopped).length);
  const shown = $derived(
    rows.filter((r) => (only === '' || r.engine === only) && `${r.row.name} ${r.row.image}`.toLowerCase().includes(filter.trim().toLowerCase())),
  );

  async function run(): Promise<void> {
    if (!asked) return;
    const { engine, row, step } = asked;
    busy = true;
    error = null;
    const r = await withAdmin(
      () => sendContainerStep(plugin.id, engine, row.id, step),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    asked = null;
    if (r === null || !alive) return;
    if (!r.ok) error = errorText(r.code, engine);
    await load();
  }

  async function confirmUse(): Promise<void> {
    if (using === null) return;
    const preflight = using;
    busy = true;
    error = null;
    const r = await withAdmin(
      () => useDocker(plugin.id, preflight),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    using = null;
    if (r === null || !alive) return;
    if (!r.ok) error = errorText(r.code, 'docker');
    await load();
  }
</script>

{#if engines.length > 0}
  <div class="tiles">
    {#each [{ id: 'total', title: t.appsTotal, value: rows.length }, { id: 'running', title: t.appsRunning, value: running }, { id: 'stopped', title: t.appsStopped, value: stopped }] as tile (tile.id)}
      <Card id="apps-{tile.id}" title={tile.title} tile>
        <p class="tile-value">{tile.value}</p>
      </Card>
    {/each}
  </div>
  <div class="bar">
    <div class="tabs">
      <button type="button" aria-pressed={tab === 'apps'} onclick={() => (tab = 'apps')}>{t.appsTotal}</button>
      <button type="button" aria-pressed={tab === 'settings'} onclick={() => (tab = 'settings')} data-testid="apps-settings">{t.appsSettings}</button>
    </div>
    {#if tab === 'apps'}
      <div class="tools">
        {#if engines.length > 1}
          <div class="tabs">
            {#each ['', ...engines.map((e) => e.engine)] as name (name)}
              <button type="button" aria-pressed={only === name} onclick={() => (only = name)}>{name === '' ? t.appsAll : engineName(name)}</button>
            {/each}
          </div>
        {/if}
        <input type="search" bind:value={filter} placeholder={t.appsFilter} aria-label={t.appsFilter} />
      </div>
    {/if}
  </div>
  {#if tab === 'apps'}
    <Card id="apps-list" title={t.appsTotal} plain>
      {#each engines as e (e.engine)}
        {#if !e.usable}
          <div class="note">
            <p>{t.cntDockerFound}</p>
            {#if list?.control}
              <button type="button" disabled={busy} onclick={() => (using = e.preflight ?? '')} data-testid="cnt-use">{t.cntUseButton}</button>
            {/if}
          </div>
        {:else if e.code}
          <Notice tone="warning"><p>{errorText(e.code, e.engine)}</p></Notice>
        {/if}
      {/each}
      {#if shown.length === 0}
        <p class="secondary">{rows.length === 0 ? t.cntNone : t.appsNoMatch}</p>
      {:else}
        <ul>
          {#each shown as { engine, row } (engine + row.id)}
            <li data-testid="cnt-row">
              <span class="avatar" aria-hidden="true">{(row.name || row.id).slice(0, 1).toUpperCase()}</span>
              <span class="what">
                <span class="name">{row.name || row.id.slice(0, 12)}</span>
                <span class="secondary image">{row.image}</span>
              </span>
              <Badge tone="information">{engineName(engine)}</Badge>
              <Badge tone={row.state === 'running' ? 'success' : 'warning'}>{stateText(row.state)}</Badge>
              {#if list?.control}
                <span class="buttons">
                  {#each stepsFor(row.state) as step (step)}
                    <button type="button" disabled={busy} onclick={() => (asked = { engine, row, step })} data-testid="cnt-{step}">{t[stepKeys[step]]}</button>
                  {/each}
                </span>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
      {#if engines.some((e) => e.more)}
        <p class="secondary">{t.cntMore}</p>
      {/if}
    </Card>
  {/if}
{/if}
<!-- Always in the same place, so that a running installation keeps its state. -->
<div class="settings" hidden={engines.length > 0 && tab !== 'settings'}>
  {@render settings?.()}
</div>
{#if error}
  <Notice tone="critical" role="alert"><p>{error}</p></Notice>
{/if}

{#if using !== null}
  <Dialog id="cnt-use-{plugin.id}" title={t.cntUseButton} {busy} onclose={() => (using = null)}>
    <p>{t.cntUseText}</p>
    <p class="secondary">{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={() => void confirmUse()} data-testid="cnt-use-confirm">{t.cntUseConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (using = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if asked}
  <Dialog id="cnt-confirm-{plugin.id}" title={t[stepKeys[asked.step]]} {busy} onclose={() => (asked = null)}>
    <p>{fmt(confirmKeys[asked.step], { name: asked.row.name || asked.row.id.slice(0, 12) })}</p>
    <p class="secondary">{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={() => void run()} data-testid="cnt-confirm">{t[stepKeys[asked.step]]}</button>
      <button type="button" disabled={busy} onclick={() => (asked = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .tiles {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--grid-gap);
  }

  @media (max-width: 30rem) {
    .tiles {
      gap: var(--space-2);
    }

    .tiles :global(.card) {
      padding: var(--space-2);
    }

    .tiles :global(h2) {
      letter-spacing: 0;
    }
  }

  .tile-value {
    font-size: var(--text-2xl);
    font-weight: var(--weight-bold);
  }

  .bar,
  .tools,
  .tabs,
  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .bar {
    justify-content: space-between;
  }

  .tabs button[aria-pressed='true'] {
    font-weight: var(--weight-semibold);
    border-color: currentColor;
  }

  .settings {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-4);
  }

  .settings[hidden] {
    display: none;
  }

  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  li,
  .note {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
    padding: var(--space-2) 0;
  }

  li + li {
    border-top: 1px solid var(--color-border);
  }

  .avatar {
    display: inline-grid;
    place-items: center;
    width: 2.25rem;
    height: 2.25rem;
    border-radius: var(--radius-sm);
    background: var(--color-information-bg);
    color: var(--color-information-fg);
    font-weight: var(--weight-bold);
  }

  .what {
    display: grid;
    flex: 1 1 12rem;
    min-width: 0;
  }

  .name {
    font-weight: var(--weight-semibold);
  }

  .image {
    overflow-wrap: anywhere;
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
