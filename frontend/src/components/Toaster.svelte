<script lang="ts">
  import { t } from '../lib/i18n';
  import { dismissToast, toasts } from '../lib/toast.svelte';
  import FormMessage from './FormMessage.svelte';
  import Icon from './Icon.svelte';

  /** How long a message stays; it waits while the pointer or the focus is on it. */
  const STAYS_MS = 8000;

  function leaves(node: HTMLElement, id: number) {
    let timer: ReturnType<typeof setTimeout>;
    const stop = (): void => clearTimeout(timer);
    const start = (): void => {
      stop();
      timer = setTimeout(() => dismissToast(id), STAYS_MS);
    };
    const events = [
      ['pointerenter', stop],
      ['focusin', stop],
      ['pointerleave', start],
      ['focusout', start],
    ] as const;
    for (const [name, fn] of events) node.addEventListener(name, fn);
    start();
    return {
      destroy(): void {
        stop();
        for (const [name, fn] of events) node.removeEventListener(name, fn);
      },
    };
  }
</script>

{#if toasts().length > 0}
  <div class="toaster">
    {#each toasts() as toast (toast.id)}
      <div class="toast" use:leaves={toast.id}>
        <FormMessage tone="success" testid={toast.testid ?? 'toast'}>{toast.text}</FormMessage>
        <button type="button" aria-label={t.toastClose} onclick={() => dismissToast(toast.id)}><Icon name="close" /></button>
      </div>
    {/each}
  </div>
{/if}

<style>
  .toaster {
    position: fixed;
    inset-inline-end: max(var(--space-4), env(safe-area-inset-right));
    inset-block-end: max(var(--space-4), env(safe-area-inset-bottom));
    z-index: 30;
    display: grid;
    gap: var(--space-2);
    width: min(26rem, calc(100vw - 2 * var(--space-4)));
  }

  .toast {
    position: relative;
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-raised);
  }

  /* Room for the button at the right. */
  .toast > :global(.message) {
    padding-inline-end: 3rem;
  }

  button {
    position: absolute;
    inset-block-start: var(--space-2);
    inset-inline-end: var(--space-2);
    display: grid;
    place-items: center;
    min-width: var(--target-min);
    min-height: var(--target-min);
    padding: var(--space-1);
    color: var(--color-success-fg);
    background: transparent;
    border: 0;
  }

  /* Phone: above the tab bar. */
  @media (max-width: 39.999rem) {
    .toaster {
      inset-block-end: calc(4.5rem + env(safe-area-inset-bottom));
    }
  }
</style>
