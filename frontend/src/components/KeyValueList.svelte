<script lang="ts">
  import { t } from '../lib/i18n';

  import type { KeyValueItem } from '../lib/ui';
  import Badge from './Badge.svelte';

  /** `lined`: one line between neighbouring rows. `aligned`: the values start on one line, for sentences. */
  let { items, lined = false, aligned = false }: { items: KeyValueItem[]; lined?: boolean; aligned?: boolean } = $props();
</script>

<!--
  Label and value never share a fixed two-column grid. They sit in one wrapping
  row: side by side when they fit, the value below the label when they do not.
  So a narrow card or a long German word cannot squeeze either into a thin column.
-->
<dl class="kv" class:lined class:aligned>
  {#each items as item}
    <div class="row" class:warn={item.warn}>
      <dt>{item.label}</dt>
      <dd class:num={item.mono} class:cut={item.truncate && item.value !== null} data-testid={item.truncate && item.value !== null ? undefined : item.testid} title={item.title}>
        {#if item.badge}
          <Badge tone={item.badge.tone} data-testid={item.badge.testid}>{item.badge.text}</Badge>
        {:else if item.value === null}
          <span class="placeholder">{item.placeholder ?? t.unavailableValue}</span>
        {:else if item.truncate}
          <span class="value truncate" title={item.value} data-testid={item.testid}>{item.value}</span>
        {:else}
          <span class="value">{item.value}</span>
        {/if}
        {#if item.note}{' '}<span class="note">({item.note})</span>{/if}
        {#if item.link}<a href={item.link.href}>{item.link.text}</a>{/if}
      </dd>
    </div>
  {/each}
</dl>

<style>
  .kv {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-1);
    min-width: 0;
    font-size: var(--text-sm);
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    column-gap: var(--space-4);
    row-gap: 0;
    min-width: 0;
  }

  dt {
    max-width: 100%;
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }

  dd {
    max-width: 100%;
    min-width: 0;
    text-align: end;
    overflow-wrap: anywhere;
  }

  /* A cut value takes the line below its label and ends in an ellipsis. */
  .cut {
    display: flex;
    flex: 1 1 8rem;
    justify-content: flex-end;
  }

  dd a {
    display: inline-flex;
    align-items: center;
    min-height: var(--target-min);
    margin-inline-start: var(--space-2);
    font-size: var(--text-sm);
  }

  .lined {
    gap: 0;
  }

  .lined .row {
    padding-block: 0.3125rem;
    line-height: var(--leading-snug);
  }

  .lined .row + .row {
    border-top: 1px solid var(--color-border);
  }

  .lined dd {
    font-weight: var(--weight-medium);
  }

  .aligned .row {
    display: grid;
    grid-template-columns: minmax(0, 8.75rem) minmax(0, 1fr);
  }

  .aligned dd {
    text-align: start;
  }

  .kv .row.warn {
    padding-inline: var(--space-2);
    background: var(--color-warning-bg);
    border-radius: var(--radius-sm);
  }

  .warn dt,
  .warn dd,
  .warn .note {
    color: var(--color-warning-fg);
  }

  .note,
  .placeholder {
    color: var(--color-text-secondary);
  }

  /* Laptop window (base.css). */
  @media (min-width: 60rem) and (max-height: 56rem) {
    .lined .row {
      padding-block: 0.1875rem;
    }
  }
</style>
