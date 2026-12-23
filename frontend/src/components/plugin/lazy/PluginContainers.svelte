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
  let asked = $state<{ row: Container; step: ContainerStep } | null>(null);
  let busy = $state(false);
  let error = $state<string | null>(null);
  let alive = true;
  onDestroy(() => (alive = false));

  const errorText = (code: string): string => (has('hostErr.' + code) ? fmt('hostErr.' + code, { object: 'Podman' }) : t[pluginErrorKey(code)]);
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
    // No engine that Oarfish set up: there is nothing to list, and nothing to say.
    if (r.code !== 'host_not_managed') error = errorText(r.code);
  }

  onMount(() => void load());

  async function run(): Promise<void> {
    if (!asked) return;
    const { row, step } = asked;
    busy = true;
    error = null;
    const r = await withAdmin(
      () => sendContainerStep(plugin.id, row.id, step),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    asked = null;
    if (r === null || !alive) return;
    if (!r.ok) error = errorText(r.code);
    await load();
  }
</script>

{#if list}
  <section class="containers" aria-labelledby="cnt-{plugin.id}">
    <h2 id="cnt-{plugin.id}">{t.cntTitle}</h2>
    {#if list.rows.length === 0}
      <p class="secondary">{t.cntNone}</p>
    {:else}
      <ul>
        {#each list.rows as row (row.id)}
          <li data-testid="cnt-row">
            <span class="name">{row.name || row.id.slice(0, 12)}</span>
            <span class="secondary image">{row.image}</span>
            <span class="state">{stateText(row.state)}</span>
            {#if list.control}
              <span class="buttons">
                {#each stepsFor(row.state) as step (step)}
                  <button type="button" disabled={busy} onclick={() => (asked = { row, step })} data-testid="cnt-{step}">{t[stepKeys[step]]}</button>
                {/each}
              </span>
            {/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if list.more}
      <p class="secondary">{t.cntMore}</p>
    {/if}
  </section>
{/if}
{#if error}
  <Notice tone="critical" role="alert"><p>{error}</p></Notice>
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
