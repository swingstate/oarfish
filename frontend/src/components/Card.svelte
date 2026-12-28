<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { HTMLAttributes } from 'svelte/elements';
  import type { IconName } from '../lib/icons';
  import { t } from '../lib/i18n';
  import Badge from './Badge.svelte';
  import Icon from './Icon.svelte';

  interface Props extends HTMLAttributes<HTMLElement> {
    /** A second line under the title. */
    sub?: string;
    /** Something small at the right of the head, such as a state badge. */
    aside?: Snippet;
    /** Short id; the heading gets `<id>-heading` and names the section. */
    id: string;
    title: string;
    icon?: IconName;
    /** The values are old (connection lost): they are dimmed and the card says so. */
    stale?: boolean;
    /** Spans every column of the card grid. */
    wide?: boolean;
    /** A metric tile: a quiet heading above a big number. */
    tile?: boolean;
    /** The title is for assistive technology only: the parts inside have their own headings. */
    plain?: boolean;
    children: Snippet;
  }
  let { id, title, icon, stale = false, wide = false, tile = false, plain = false, sub, aside, children, ...rest }: Props = $props();
</script>

<section class="card" class:wide class:tile data-stale={stale} aria-labelledby="{id}-heading" {...rest}>
  <div class="head" class:visually-hidden={plain && !stale}>
    <div class="title">
      {#if icon}<span class="mark"><Icon name={icon} /></span>{/if}
      <div class="names">
        <h2 id="{id}-heading">{title}</h2>
        {#if sub}<p class="sub">{sub}</p>{/if}
      </div>
    </div>
    {#if aside}{@render aside()}{/if}
    {#if stale}<Badge tone="warning" icon="clock">{t.staleBadge}</Badge>{/if}
  </div>
  <div class="body">{@render children()}</div>
</section>

<style>
  /* The shadow and the page colour set the card apart; the transparent border
     becomes visible in forced colours. */
  .card {
    display: flex;
    flex-direction: column;
    min-width: 0;
    padding: 0.875rem 1.125rem;
    background: var(--color-surface);
    border: 1px solid transparent;
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-card);
  }

  .wide {
    grid-column: 1 / -1;
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-3);
    margin-bottom: var(--space-2);
  }

  .title {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-width: 0;
  }

  .mark {
    display: inline-flex;
    flex: none;
    padding: 0.4rem;
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
    border-radius: var(--radius-sm);
  }

  .names {
    min-width: 0;
  }

  h2 {
    font-size: var(--text-md);
    font-weight: var(--weight-bold);
    color: var(--color-text);
  }

  .sub {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .tile {
    position: relative;
  }

  .tile .head {
    margin-bottom: 0;
    padding-inline-end: var(--space-4);
  }

  .tile h2 {
    font-size: var(--text-sm);
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--color-text-secondary);
  }

  /* In a tile the body fills the height, so the bars of a row are level. */
  .tile .body {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: 0;
  }

  .body {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    min-width: 0;
  }

  /* Old values stay readable: the dimming keeps every text above 4.5:1 (tokens.test.ts). */
  .card[data-stale='true'] .body {
    opacity: var(--opacity-stale);
  }

  @media (forced-colors: active) {
    .card {
      border-color: CanvasText;
    }
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    .card {
      padding: 0.75rem 0.875rem;
      box-shadow: none;
    }

    .mark {
      display: none;
    }
  }

  /* Laptop window (base.css). */
  @media (min-width: 60rem) and (max-height: 56rem) {
    .card {
      padding: 0.625rem 1rem;
    }

    .head {
      margin-bottom: var(--space-1);
    }

    .body {
      gap: var(--space-1);
    }
  }
</style>
