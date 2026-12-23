<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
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

  // The core's own list of the engine's containers beside the page of the
  // plugin (ADR 0019 C5). It is read when the page is opened and after a step,
  // never in the background.
  let { plugin }: { plugin: PluginEntry } = $props();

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

  onMount(() => void load());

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

{#if list}
  {#each list.engines as e (e.engine)}
    <section class="containers" aria-labelledby="cnt-{plugin.id}-{e.engine}">
      <h2 id="cnt-{plugin.id}-{e.engine}">{fmt('cntTitle', { engine: engineName(e.engine) })}</h2>
      {#if !e.usable}
        <p>{t.cntDockerFound}</p>
        {#if list.control}
          <button type="button" disabled={busy} onclick={() => (using = e.preflight ?? '')} data-testid="cnt-use">{t.cntUseButton}</button>
        {/if}
      {:else if e.code}
        <Notice tone="warning"><p>{errorText(e.code, e.engine)}</p></Notice>
      {:else if e.rows.length === 0}
        <p class="secondary">{t.cntNone}</p>
      {:else}
        <ul>
          {#each e.rows as row (row.id)}
            <li data-testid="cnt-row">
              <span class="name">{row.name || row.id.slice(0, 12)}</span>
              <span class="secondary image">{row.image}</span>
              <span class="state">{stateText(row.state)}</span>
              {#if list.control}
                <span class="buttons">
                  {#each stepsFor(row.state) as step (step)}
                    <button type="button" disabled={busy} onclick={() => (asked = { engine: e.engine, row, step })} data-testid="cnt-{step}">{t[stepKeys[step]]}</button>
                  {/each}
                </span>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
      {#if e.more}
        <p class="secondary">{t.cntMore}</p>
      {/if}
    </section>
  {/each}
{/if}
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
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1) var(--space-3);
    padding: var(--space-2) 0;
    border-bottom: 1px solid var(--color-border);
  }

  .name {
    font-weight: 600;
  }

  .image {
    flex: 1 1 10rem;
    overflow-wrap: anywhere;
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
