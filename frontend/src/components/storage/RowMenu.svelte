<script lang="ts">
  import { tick } from 'svelte';
  import Icon from '../Icon.svelte';

  export interface MenuItem {
    label: string;
    run: () => void;
    disabled?: boolean;
    testid?: string;
  }
  interface Props {
    /** What the button is for, with the name of the row. */
    label: string;
    items: MenuItem[];
    testid: string;
  }
  let { label, items, testid }: Props = $props();

  // The menu button of a row (WAI-ARIA menu button): arrow keys move, Escape
  // closes and gives the focus back, a click elsewhere closes.
  let open = $state(false);
  let root: HTMLElement | undefined = $state();
  let button: HTMLButtonElement | undefined = $state();

  const entries = () => [...(root?.querySelectorAll<HTMLButtonElement>('[role=menuitem]:not(:disabled)') ?? [])];

  async function show(last = false): Promise<void> {
    open = true;
    await tick();
    entries().at(last ? -1 : 0)?.focus();
  }
  function hide(): void {
    open = false;
    button?.focus();
  }
  function onKey(e: KeyboardEvent): void {
    if (!open) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        void show(e.key === 'ArrowUp');
      }
      return;
    }
    const list = entries();
    const at = list.indexOf(document.activeElement as HTMLButtonElement);
    const to = { ArrowDown: (at + 1) % list.length, ArrowUp: (at - 1 + list.length) % list.length, Home: 0, End: list.length - 1 }[e.key];
    if (e.key === 'Escape') hide();
    else if (to !== undefined) list[to]?.focus();
    else return;
    e.preventDefault();
  }
  function onFocusOut(e: FocusEvent): void {
    if (e.relatedTarget instanceof Node && root?.contains(e.relatedTarget)) return;
    open = false;
  }
</script>

<svelte:window onpointerdown={(e) => open && e.target instanceof Node && !root?.contains(e.target) && (open = false)} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<span class="menu" bind:this={root} onkeydown={onKey} onfocusout={onFocusOut}>
  <button type="button" class="opener" aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open} bind:this={button} onclick={() => (open ? hide() : void show())} data-testid="menu-{testid}">
    <Icon name="more" />
  </button>
  {#if open}
    <span class="list" role="menu" aria-label={label}>
      {#each items as item}
        <button
          type="button"
          role="menuitem"
          tabindex="-1"
          disabled={item.disabled}
          data-testid={item.testid}
          onclick={() => {
            hide();
            item.run();
          }}>{item.label}</button
        >
      {/each}
    </span>
  {/if}
</span>

<style>
  .menu {
    position: relative;
    display: inline-flex;
    flex: none;
  }
  .opener {
    display: inline-grid;
    place-items: center;
    width: 2rem;
    padding: 0;
    color: var(--color-text-secondary);
    background: transparent;
    border-color: transparent;
  }
  .opener :global(.icon) {
    stroke-width: 3;
  }
  .list {
    position: absolute;
    inset-block-start: calc(100% + var(--space-1));
    inset-inline-end: 0;
    z-index: 5;
    display: grid;
    min-width: 12rem;
    padding: var(--space-1);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-raised);
  }
  .list button {
    text-align: start;
    white-space: nowrap;
    background: transparent;
    border-color: transparent;
  }

  /* Phone: the opener is a touch target of at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    .opener {
      width: var(--target-touch);
      min-height: var(--target-touch);
    }
  }
</style>
