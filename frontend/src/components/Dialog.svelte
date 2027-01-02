<script lang="ts">
  import { tick, untrack, type Snippet } from 'svelte';

  // The modal frame of the core: the confirmations, the password dialog of the
  // administration mode and the dialogs of the plugin system. A native modal
  // dialog: the browser keeps the focus inside and makes the page inert; the
  // focus goes to the title on opening and back to the opener on closing;
  // Escape closes it while nothing runs; a click on the backdrop does not. A
  // plugin cannot open, word or style it: the title and the buttons are the
  // core's.
  interface Props {
    id: string;
    title: string;
    /** False keeps the element in the page, closed and empty. */
    open?: boolean;
    /** While true, Escape does not close it (a request runs). */
    busy?: boolean;
    onclose: () => void;
    /** Where the focus goes on closing; without it, to where it was on opening. */
    returnFocus?: HTMLElement;
    /** Wider, for a text that is read (the view of a file). */
    wide?: boolean;
    /** Between the two, for a dialog of several steps. */
    medium?: boolean;
    /** Stands in the line of the title, before and after it. */
    mark?: Snippet;
    aside?: Snippet;
    children: Snippet;
  }
  let { id, title, open = true, busy = false, onclose, returnFocus, wide = false, medium = false, mark, aside, children }: Props = $props();

  let dialog: HTMLDialogElement | undefined = $state();
  let titleEl: HTMLElement | undefined = $state();

  export function focusTitle(): void {
    titleEl?.focus();
  }

  $effect(() => {
    if (!open) return;
    const element = dialog!;
    const opener = untrack(() => returnFocus) ?? (document.activeElement instanceof HTMLElement ? document.activeElement : undefined);
    let closed = false;
    void tick().then(() => {
      if (closed) return;
      if (typeof element.showModal === 'function') element.showModal();
      else element.setAttribute('open', '');
      titleEl?.focus();
    });
    return () => {
      closed = true;
      // Closed first: while a modal dialog is open the opener is inert.
      if (typeof element.close === 'function') element.close();
      else element.removeAttribute('open');
      if (opener) giveBack(opener);
    };
  });

  // A disabled opener cannot take the focus. It can be disabled until a request
  // has ended (the button behind the password dialog), so the focus waits for
  // it, as long as nobody has put the focus somewhere else meanwhile.
  function giveBack(opener: HTMLElement): void {
    opener.focus();
    if (document.activeElement === opener) return;
    void tick().then(() => {
      opener.focus();
      if (document.activeElement === opener || !opener.matches(':disabled')) return;
      const observer = new MutationObserver(() => {
        if (opener.matches(':disabled')) return;
        observer.disconnect();
        const at = document.activeElement;
        if (!at || at === document.body || at instanceof HTMLDialogElement) opener.focus();
      });
      observer.observe(opener, { attributes: true, attributeFilter: ['disabled'] });
    });
  }

  function close(): void {
    if (!busy) onclose();
  }

  function onKey(event: KeyboardEvent): void {
    if (event.key === 'Escape') {
      event.preventDefault();
      close();
    }
  }

  function onCancel(event: Event): void {
    // The browser's own Escape: closed the same way, or refused while a request runs.
    event.preventDefault();
    close();
  }
</script>

<dialog bind:this={dialog} class:wide class:medium aria-labelledby="{id}-title" onkeydown={onKey} oncancel={onCancel} data-testid="{id}-dialog">
  {#if open}
    <div class="content">
      <div class="head">
        {@render mark?.()}
        <h2 id="{id}-title" tabindex="-1" bind:this={titleEl}>{title}</h2>
        {@render aside?.()}
      </div>
      {@render children()}
    </div>
  {/if}
</dialog>

<style>
  dialog {
    /* env() is 0 except on a notched display in standalone mode, so the dialog
       stays clear of the notch and the home indicator there (safe-area insets). */
    width: min(36rem, calc(100vw - 2 * var(--space-4) - env(safe-area-inset-left) - env(safe-area-inset-right)));
    max-height: calc(100vh - 2 * var(--space-4) - env(safe-area-inset-top) - env(safe-area-inset-bottom));
    padding: 0;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-raised);
  }

  .wide {
    width: min(64rem, calc(100vw - 2 * var(--space-4) - env(safe-area-inset-left) - env(safe-area-inset-right)));
  }

  .medium {
    width: min(46rem, calc(100vw - 2 * var(--space-4) - env(safe-area-inset-left) - env(safe-area-inset-right)));
  }

  dialog::backdrop {
    background: var(--color-backdrop);
    backdrop-filter: blur(6px);
  }

  .content {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
    padding: var(--space-5);
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
    min-width: 0;
  }

  h2 {
    min-width: 0;
    font-size: var(--text-lg);
  }

  @media (forced-colors: active) {
    dialog {
      border-color: CanvasText;
    }
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    /* A dialog is a sheet from the bottom edge. */
    dialog,
    .wide,
    .medium {
      width: 100%;
      max-width: 100%;
      max-height: calc(100dvh - env(safe-area-inset-top) - 2rem);
      margin: auto 0 0;
      padding-bottom: env(safe-area-inset-bottom);
      border-radius: 18px 18px 0 0;
    }

    dialog :global(.actions),
    dialog :global(.buttons) {
      display: flex;
      flex-direction: column-reverse;
      align-items: stretch;
    }

    dialog :global(.actions > button),
    dialog :global(.buttons > button) {
      flex: none;
      width: 100%;
    }
  }
</style>
