<script lang="ts">
  import type { Snippet } from 'svelte';
  import { fmt, t } from '../../../lib/i18n';
  import Icon from '../../Icon.svelte';

  // The one table of the window of an app: folders, ports, variables. One line
  // per entry with the same columns everywhere, a round button at the end where
  // an entry can be taken out. A phone shows the columns below each other, each
  // with its name.
  interface Props {
    /** Name and width (a grid track) of each column. */
    columns: { label: string; width: string }[];
    count: number;
    cell: Snippet<[row: number, column: number]>;
    /** Below the line of an entry, over its full width. */
    below?: Snippet<[row: number]>;
    onremove?: (row: number) => void;
    /** The first entries stay: they have no button. */
    kept?: number;
    /** What an entry is called, for the button that removes it. */
    entry?: (row: number) => string;
    disabled?: boolean;
    label: string;
  }
  let { columns, count, cell, below, onremove, kept = 0, entry, disabled = false, label }: Props = $props();
  const tracks = $derived(columns.map((c) => c.width).join(' ') + (onremove ? ' 2.25rem' : ''));
</script>

<div class="table" role="table" aria-label={label}>
  <div class="line head" role="row" style:grid-template-columns={tracks}>
    {#each columns as c (c.label)}<span role="columnheader">{c.label}</span>{/each}
    {#if onremove}<span role="columnheader"><span class="visually-hidden">{t.appsRemove}</span></span>{/if}
  </div>
  {#each { length: count }, row (row)}
    <div class="entry" role="rowgroup">
      <div class="line" role="row" style:grid-template-columns={tracks} data-testid="apps-table-row">
        {#each columns as c, column (c.label)}
          <div class="cell" role="cell"><span class="name" aria-hidden="true">{c.label}</span>{@render cell(row, column)}</div>
        {/each}
        {#if onremove}
          <div class="end" role="cell">
            {#if row >= kept}<button type="button" class="round" {disabled} title={t.appsRemove} aria-label={fmt('appsRemoveTitle', { name: entry?.(row) || String(row + 1) })} onclick={() => onremove(row)} data-testid="apps-table-remove"><Icon name="trash" /></button>{/if}
          </div>
        {/if}
      </div>
      {@render below?.(row)}
    </div>
  {/each}
</div>

<style>
  .table {
    min-width: 0;
    font-size: var(--text-sm);
  }

  .line {
    display: grid;
    gap: var(--space-3);
    align-items: center;
    min-height: 2.75rem;
    padding-block: var(--space-1);
  }

  .head {
    min-height: 0;
    color: var(--color-text-secondary);
    border-bottom: 1px solid var(--color-border);
  }

  .entry + .entry {
    border-top: 1px solid var(--color-border);
  }

  .cell {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .name {
    display: none;
  }

  .end {
    display: flex;
    justify-content: end;
  }

  .round {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 2.25rem;
    min-height: 2.25rem;
    padding: 0;
    border-radius: var(--radius-full);
  }

  .cell :global(:is(input, select)) {
    width: 100%;
    min-width: 0;
  }

  @media (max-width: 39.999rem) {
    .head {
      display: none;
    }

    .line {
      /* The widths of the columns stand in the element. */
      grid-template-columns: minmax(0, 1fr) auto !important;
      gap: var(--space-2) var(--space-3);
      padding-block: var(--space-3);
    }

    .cell {
      grid-column: 1;
    }

    .name {
      display: block;
      color: var(--color-text-secondary);
    }

    .end {
      grid-row: 1;
      grid-column: 2;
      align-self: start;
    }

    .round {
      width: var(--target-touch);
      min-height: var(--target-touch);
    }
  }
</style>
