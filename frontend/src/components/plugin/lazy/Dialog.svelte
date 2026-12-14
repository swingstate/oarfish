<script lang="ts">
  import { tick, type Snippet } from 'svelte';

  // A dialog of the core for the plugin system: the install and remove
  // dialogs, the confirmation of an action, "Sie verlassen Oarfish" and the
  // view of an object action. A native modal dialog: the browser keeps the
  // focus inside; the focus goes to the title on opening and back on closing;
  // Escape closes it while nothing runs. A plugin cannot open, word or style
  // it: the title and the buttons are the core's.
  interface Props {
    id: string;
    title: string;
    /** While true, Escape does not close it (a request runs). */
    busy?: boolean;
    onclose: () => void;
    children: Snippet;
  }
  let { id, title, busy = false, onclose, children }: Props = $props();

  let dialog: HTMLDialogElement | undefined = $state();
  let titleEl: HTMLElement | undefined = $state();
  let before: Element | null = null;

  $effect(() => {
    before = document.activeElement;
    void tick().then(() => {
      if (dialog && typeof dialog.showModal === 'function') dialog.showModal();
      else dialog?.setAttribute('open', '');
      titleEl?.focus();
    });
    return () => {
      if (before instanceof HTMLElement) before.focus();
    };
  });

  function close(): void {
    if (busy) return;
    if (dialog && typeof dialog.close === 'function') dialog.close();
    else dialog?.removeAttribute('open');
    onclose();
  }

  function onCancel(event: Event): void {
    event.preventDefault();
    close();
  }
</script>

<dialog bind:this={dialog} aria-labelledby="{id}-title" oncancel={onCancel} data-testid="{id}-dialog">
  <div class="content">
    <h2 id="{id}-title" tabindex="-1" bind:this={titleEl}>{title}</h2>
    {@render children()}
  </div>
</dialog>

<style>
  dialog {
    width: min(36rem, calc(100vw - 2 * var(--space-4)));
    max-height: calc(100vh - 2 * var(--space-4));
    padding: 0;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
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
