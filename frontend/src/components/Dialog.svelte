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
    children: Snippet;
  }
  let { id, title, open = true, busy = false, onclose, returnFocus, children }: Props = $props();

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
      opener?.focus();
      // An opener that was disabled while the dialog was open can take the focus after the next update.
      if (opener && document.activeElement !== opener) void tick().then(() => opener.focus());
    };
  });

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

<dialog bind:this={dialog} aria-labelledby="{id}-title" onkeydown={onKey} oncancel={onCancel} data-testid="{id}-dialog">
  {#if open}
    <div class="content">
      <h2 id="{id}-title" tabindex="-1" bind:this={titleEl}>{title}</h2>
      {@render children()}
    </div>
  {/if}
</dialog>

<style>
  dialog {
    width: min(36rem, calc(100vw - 2 * var(--space-4)));
    max-height: calc(100vh - 2 * var(--space-4));
    padding: 0;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-raised);
  }

  dialog::backdrop {
    background: var(--color-backdrop);
  }

  .content {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
    padding: var(--space-5);
  }

  h2 {
    font-size: var(--text-lg);
  }

  @media (forced-colors: active) {
    dialog {
      border-color: CanvasText;
    }
  }
</style>
