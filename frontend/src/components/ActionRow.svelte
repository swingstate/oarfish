<script lang="ts">
  import type { Snippet } from 'svelte';

  // One line of a list of settings or actions: what it is and one short sentence
  // on the left, the control on the right. The lines of a list stand directly
  // below each other; the page around them sets no gap.
  interface Props {
    title: string;
    text?: string;
    /** The result of the last action of this line, in place of the sentence. */
    status?: string | null;
    children: Snippet;
  }
  let { title, text, status = null, children }: Props = $props();
</script>

<div class="action-row">
  <div class="what">
    <p class="title">{title}</p>
    {#if status}<p class="text" role="status">{status}</p>{:else if text}<p class="text">{text}</p>{/if}
  </div>
  <div class="control">{@render children()}</div>
</div>

<style>
  .action-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-4);
    padding: var(--space-2) 0;
    border-top: 1px solid var(--color-border);
  }

  .what {
    flex: 1 1 auto;
    min-width: 0;
  }

  .title {
    margin: 0;
    font-weight: var(--weight-semibold);
  }

  .text {
    margin: 0;
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }

  .control {
    display: flex;
    flex: 0 0 auto;
    align-items: center;
    gap: var(--space-2);
    max-width: 60%;
  }
</style>
