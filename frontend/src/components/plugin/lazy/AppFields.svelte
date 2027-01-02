<script lang="ts">
  import type { AppDraft } from '../../../lib/appSettings';
  import { fmt, t } from '../../../lib/i18n';
  import { maxPorts, memoryChoices } from '../../../lib/ownContainer';
  import type { AppSettingsView } from '../../../lib/plugins.svelte';
  import Switch from '../../Switch.svelte';
  import AppTable from './AppTable.svelte';

  // The tab "Einstellungen" of the window of an app: how it is reached on the
  // left, what it may take on the right. The same fields for an app of the list
  // and for an own container, which also has its own list of ports.
  interface Props {
    draft: AppDraft;
    /** Set for an app of the list; an own container has none. */
    view?: AppSettingsView;
    name: string;
    /** Ports of the list that cannot be changed. */
    fixedPorts?: readonly number[];
    wrong: { ports: boolean; host: boolean };
    disabled: boolean;
  }
  let { draft = $bindable(), view, name, fixedPorts = [], wrong, disabled }: Props = $props();

  const mib = (n: number): string => n >= 1024 && n % 1024 === 0 ? fmt('appsGiB', { n: String(n / 1024) }) : fmt('appsMiB', { n: String(n) });
  const memories = $derived(
    view
      ? [1, 2, 4].map((times) => ({ mb: view.memory_mb * times, off: times > 1 && view.memory_mb * times > view.hardware_mb, first: times === 1 }))
      : [...new Set([...memoryChoices, draft.memory_mb])].sort((a, b) => a - b).map((mb) => ({ mb, off: false, first: false })),
  );
</script>

<div class="columns">
  <section>
    <h3 class="overline">{t.appsReach}</h3>
    {#if view}
      {#if draft.host !== null}
        <label class="row">
          <span><span class="title">{t.appsSettingsHost}</span><span class="help">{fmt('appsSettingsHostHint', { name })}</span></span>
          <input type="text" bind:value={draft.host} {disabled} spellcheck="false" autocapitalize="off" aria-invalid={wrong.host ? 'true' : undefined} data-testid="apps-set-host" />
        </label>
      {/if}
      <label class="row">
        <span><span class="title">{t.appsPort}</span><span class="help">{t.appsSettingsPortHint}</span></span>
        <input type="number" min="8080" max="8099" bind:value={draft.ports[0]!.host} {disabled} aria-invalid={wrong.ports ? 'true' : undefined} data-testid="apps-set-port" />
      </label>
      {#if fixedPorts.length}
        <div class="row"><span class="title">{t.appsMorePorts}</span><span class="num">{fixedPorts.join(', ')}</span></div>
      {/if}
    {:else}
      {#if draft.ports.length}
        <AppTable
          label={t.ownPorts}
          count={draft.ports.length}
          columns={[
            { label: t.ownPortHost, width: 'minmax(0, 1fr)' },
            { label: t.ownPortInside, width: 'minmax(0, 1fr)' },
            { label: t.ownPortKind, width: '6rem' },
          ]}
          {disabled}
          entry={(i) => `${t.appsPort} ${draft.ports[i]?.host ?? ''}`}
          onremove={(i) => draft.ports.splice(i, 1)}
        >
          {#snippet cell(i, column)}
            {@const p = draft.ports[i]!}
            {#if column === 0}
              <input type="number" min="1024" max="65535" bind:value={p.host} {disabled} aria-label={t.ownPortHost} data-testid="apps-port-host" />
            {:else if column === 1}
              <input type="number" min="1" max="65535" bind:value={p.inside} {disabled} aria-label={t.ownPortInside} data-testid="apps-port-inside" />
            {:else}
              <select bind:value={p.proto} {disabled} aria-label={t.ownPortKind}><option value="tcp">TCP</option><option value="udp">UDP</option></select>
            {/if}
          {/snippet}
        </AppTable>
      {:else}
        <p class="help empty">{t.appsPortsNone}</p>
      {/if}
      {#if wrong.ports}<p class="error" role="alert">{t.ownPortsWrong}</p>{/if}
      {#if draft.ports.length < maxPorts}
        <button type="button" class="add" {disabled} onclick={() => draft.ports.push({ host: null, inside: null, proto: 'tcp' })} data-testid="apps-port-add">{t.ownPortAdd}</button>
      {/if}
    {/if}
  </section>
  <section>
    <h3 class="overline">{t.appsOperation}</h3>
    <label class="row">
      <span><span class="title">{t.appsSettingsMemory}</span><span class="help">{t.appsSettingsMemoryHint}</span></span>
      <select bind:value={draft.memory_mb} {disabled} data-testid="apps-set-memory">
        {#each memories as m (m.mb)}<option value={m.mb} disabled={m.off}>{mib(m.mb)}{m.first ? ` (${t.appsSettingsDefault})` : ''}</option>{/each}
      </select>
    </label>
    <label class="row">
      <span><span class="title">{t.appsLog}</span><span class="help">{t.appsSettingsLogHint}</span></span>
      <select bind:value={draft.log_mb} {disabled} data-testid="apps-set-log">
        {#each [1, 5, 10, 50] as v (v)}<option value={v}>{mib(v)}</option>{/each}
      </select>
    </label>
    {#if !view}
      <div class="row">
        <span><span class="title">{t.appsBoot}</span><span class="help">{t.appsBootHint}</span></span>
        <Switch bare label={t.appsBoot} checked={draft.boot} {disabled} onchange={(on) => (draft.boot = on)} testid="apps-set-boot" />
      </div>
    {/if}
  </section>
</div>

<style>
  .columns {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-4) var(--space-6);
    align-items: start;
  }

  @media (min-width: 48rem) {
    .columns {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    }
  }

  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
  }

  .overline {
    padding-bottom: var(--space-1);
    border-bottom: 1px solid var(--color-border);
  }

  .row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-4);
    min-height: 3.5rem;
    padding: var(--space-2) 0;
  }

  .row + .row {
    border-top: 1px solid var(--color-border);
  }

  .row > span:first-child {
    display: grid;
    min-width: 0;
  }

  .row > :is(input, select) {
    flex: none;
    width: 12.5rem;
  }

  .title {
    font-weight: var(--weight-semibold);
  }

  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .empty {
    padding-block: var(--space-3);
  }

  .add {
    justify-self: start;
    margin-top: var(--space-2);
  }

  [aria-invalid='true'] {
    border: 2px solid var(--color-critical-border);
  }

  .error {
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
  }

  @media (max-width: 39.999rem) {
    .row > :is(input, select) {
      width: 9.5rem;
    }
  }
</style>
