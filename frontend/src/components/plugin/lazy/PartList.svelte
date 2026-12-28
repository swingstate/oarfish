<script lang="ts">
  import { t } from '../../../lib/i18n';
  import type { IconName } from '../../../lib/icons';
  import Badge from '../../Badge.svelte';
  import Icon from '../../Icon.svelte';

  // The parts of a backup as rows with a tick each. A part without an id is
  // not there yet and says so.
  export interface Part {
    id: string;
    icon: IconName;
    title: string;
    text: string;
    later?: boolean;
  }
  interface Props {
    label: string;
    parts: Part[];
    chosen: Record<string, boolean>;
    disabled?: boolean;
  }
  let { label, parts, chosen = $bindable(), disabled = false }: Props = $props();
</script>

<fieldset>
  <legend>{label}</legend>
  <div class="rows">
    {#each parts as part (part.id)}
      <label class:later={part.later}>
        {#if part.later}
          <input type="checkbox" disabled />
        {:else}
          <input type="checkbox" bind:checked={chosen[part.id]} {disabled} />
        {/if}
        <Icon name={part.icon} />
        <span class="names"><span class="title">{part.title}</span><span class="text">{part.text}</span></span>
        {#if part.later}<Badge tone="neutral">{t.backupLater}</Badge>{/if}
      </label>
    {/each}
  </div>
</fieldset>

<style>
  fieldset {
    min-width: 0;
    margin: 0;
    padding: 0;
    border: 0;
  }

  legend {
    margin-bottom: var(--space-2);
    padding: 0;
    font-size: var(--text-xs);
    font-weight: var(--weight-bold);
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--color-text-secondary);
  }

  .rows {
    overflow: hidden;
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  label {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-height: 2.75rem;
    padding: var(--space-1) var(--space-3);
  }

  label + label {
    border-top: 1px solid var(--color-border);
  }

  input {
    flex: none;
    width: 1.05rem;
    height: 1.05rem;
    margin: 0;
    accent-color: var(--color-accent);
  }

  .names {
    display: grid;
    flex: 1;
    min-width: 0;
    line-height: 1.3;
  }

  .title {
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
  }

  .text {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .later {
    color: var(--color-text-disabled);
    background: var(--color-surface-soft);
  }

  .later .text {
    color: var(--color-text-disabled);
  }
</style>
