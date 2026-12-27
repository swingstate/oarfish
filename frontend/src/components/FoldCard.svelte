<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { HTMLAttributes } from 'svelte/elements';

  interface Props extends HTMLAttributes<HTMLElement> {
    /** Short id; the heading gets `<id>-heading` and names the section. */
    id: string;
    title: string;
    /** Something small at the right of the head: it is seen while the card is closed. */
    aside?: Snippet;
    children: Snippet;
  }
  let { id, title, aside, children, ...rest }: Props = $props();
</script>

<!-- A card that is closed at first: details few people need stand in one line until they are asked for. -->
<section class="card" {id} aria-labelledby="{id}-heading" {...rest}>
  <details>
    <summary><h2 id="{id}-heading">{title}</h2>{#if aside}<span class="aside">{@render aside()}</span>{/if}</summary>
    <div class="body">{@render children()}</div>
  </details>
</section>

<style>
  .card {
    grid-column: 1 / -1;
    min-width: 0;
    padding: var(--space-2) 1.125rem;
    background: var(--color-surface);
    border: 1px solid transparent;
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-card);
  }

  summary {
    flex-wrap: wrap;
    min-height: 2rem;
  }

  h2 {
    font-size: var(--text-md);
    font-weight: var(--weight-bold);
    color: var(--color-text);
  }

  .aside {
    margin-inline-start: auto;
  }

  .body {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    padding-block: var(--space-2);
    min-width: 0;
  }

  @media (forced-colors: active) {
    .card {
      border-color: CanvasText;
    }
  }

  /* Phone: the summary is a touch target of at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    summary {
      min-height: var(--target-touch);
    }
  }
</style>
