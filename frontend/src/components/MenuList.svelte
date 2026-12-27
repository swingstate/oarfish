<script lang="ts">
  import { onMount } from 'svelte';
  import type { MenuEntry } from '../lib/menu';

  // The open list of a menu of the page Dateien (ADR 0017 A3.7): one level, the
  // arrow keys move in it, Escape and a press outside close it.
  interface Props {
    label: string;
    entries: MenuEntry[];
    /** Where it opens, for the menu of a row; without it the list sits below its button. */
    at?: { x: number; y: number };
    /** back: the focus returns to where it came from. */
    onclose: (back: boolean) => void;
  }
  let { label, entries, at, onclose }: Props = $props();
  let list: HTMLElement | undefined = $state();
  const items = (): HTMLElement[] => [...(list?.querySelectorAll<HTMLElement>('button') ?? [])];

  onMount(() => {
    // A list at the edge of the window moves inside it.
    if (at && list) {
      list.style.left = Math.max(8, Math.min(at.x, window.innerWidth - list.offsetWidth - 8)) + 'px';
      list.style.top = Math.max(8, Math.min(at.y, window.innerHeight - list.offsetHeight - 8)) + 'px';
    }
    items()[0]?.focus();
  });

  function onKey(event: KeyboardEvent): void {
    const all = items();
    const now = all.indexOf(document.activeElement as HTMLElement);
    const to: Record<string, number> = { ArrowDown: (now + 1) % all.length, ArrowUp: (now - 1 + all.length) % all.length, Home: 0, End: all.length - 1 };
    if (event.key === 'Escape' || event.key === 'Tab') {
      if (event.key === 'Escape') event.preventDefault();
      event.stopPropagation();
      onclose(true);
      return;
    }
    if (!Object.hasOwn(to, event.key)) return;
    event.preventDefault();
    all[to[event.key]!]?.focus();
  }

  function outside(event: PointerEvent): void {
    const target = event.target as HTMLElement;
    if (!list?.contains(target) && !target.closest?.('[aria-haspopup="menu"]')) onclose(false);
  }
</script>

<svelte:window onpointerdown={outside} />

<!-- svelte-ignore a11y_interactive_supports_focus (its entries are focused) -->
<div class="list" class:free={at} role="menu" aria-label={label} bind:this={list} onkeydown={onKey}>
  {#each entries as e, i (i)}
    {#if 'head' in e}
      <p role="presentation">{e.head}</p>
    {:else}
      <button
        type="button"
        role={e.checked === undefined ? 'menuitem' : 'menuitemcheckbox'}
        aria-checked={e.checked}
        tabindex="-1"
        data-testid="menu-{e.id}"
        onclick={() => {
          onclose(true);
          e.run();
        }}
      >
        <span class="mark" aria-hidden="true">{e.checked ? '✓' : ''}</span>
        <span>{e.label}</span>
        {#if e.key}<kbd aria-hidden="true">{e.key}</kbd>{/if}
      </button>
    {/if}
  {/each}
</div>

<style>
  .list {
    position: absolute;
    top: 100%;
    inset-inline-start: 0;
    z-index: 5;
    display: grid;
    min-width: 14rem;
    max-height: min(28rem, 70vh);
    overflow-y: auto;
    padding: var(--space-1);
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-card);
  }

  .free {
    position: fixed;
    inset-inline-start: auto;
  }

  p {
    margin: 0;
    padding: var(--space-2) var(--space-2) 0;
    font-size: var(--text-xs);
    font-weight: var(--weight-bold);
    color: var(--color-text-secondary);
  }

  button {
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: var(--space-2);
    min-height: 2rem;
    padding: 0 var(--space-2);
    font-size: var(--text-sm);
    font-weight: var(--weight-regular);
    text-align: start;
    background: none;
    border-color: transparent;
  }

  button:hover,
  button:focus-visible {
    background: var(--color-accent-subtle-bg);
  }

  .mark {
    flex: none;
    width: 1rem;
  }

  kbd {
    margin-inline-start: auto;
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }


  /* Phone: every entry is a touch target of at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    button {
      min-height: var(--target-touch);
    }
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    .list {
      position: fixed;
      top: auto !important;
      bottom: 0;
      left: 0 !important;
      right: 0;
      z-index: 30;
      max-height: 75vh;
      padding: var(--space-2) var(--space-2) calc(var(--space-3) + env(safe-area-inset-bottom));
      border-radius: 18px 18px 0 0;
      box-shadow: var(--shadow-raised);
    }

    kbd {
      display: none;
    }
  }
</style>
