<script lang="ts">
  import type { Snippet } from 'svelte';
  import { t } from '../lib/i18n';
  import Dialog from './Dialog.svelte';

  // One confirmation of an action that changes something (specification 7.1):
  // what it affects, what it does, what it needs and what comes after. The
  // texts are the caller's.
  interface Props {
    /** Prefix of the ids and test ids. */
    id: string;
    open?: boolean;
    title: string;
    /** Not shown when `plain`: the title names it. */
    target?: string;
    effect: string;
    permission: string;
    fallback: string;
    confirmLabel: string;
    /** The same facts as short sentences, without the labelled table. */
    plain?: boolean;
    /** Shown on the confirm button while the request runs. */
    busyLabel: string;
    /** The action cannot be taken back: the confirm button gets the danger frame. */
    danger?: boolean;
    busy?: boolean;
    /** A new seq makes a new node, so the same sentence is announced again. */
    error?: { text: string; seq: number } | null;
    onconfirm: () => void;
    onclose: () => void;
    returnFocus?: HTMLElement;
    /** Extra content between the facts and the buttons: a waiting list, a checkbox. */
    children?: Snippet;
  }
  let {
    id,
    open = true,
    title,
    target = '',
    plain = false,
    effect,
    permission,
    fallback,
    confirmLabel,
    busyLabel,
    danger = false,
    busy = false,
    error = null,
    onconfirm,
    onclose,
    returnFocus,
    children,
  }: Props = $props();

  let dialog: ReturnType<typeof Dialog> | undefined = $state();

  export function focusTitle(): void {
    dialog?.focusTitle();
  }

  function submit(event: SubmitEvent): void {
    event.preventDefault();
    if (!busy) onconfirm();
  }
</script>

<Dialog bind:this={dialog} {id} {title} {open} {busy} {onclose} {returnFocus}>
  {#if plain}
    <div class="plain" data-testid="{id}-facts">
      <p data-testid="{id}-body">{effect}</p>
      <p data-testid="{id}-tunnel">{fallback}</p>
      <p class="permission" data-testid="{id}-permission">{permission}</p>
    </div>
  {:else}
  <dl class="facts" data-testid="{id}-facts">
    <div>
      <dt>{t.confirmTarget}</dt>
      <dd data-testid="{id}-target">{target}</dd>
    </div>
    <div>
      <dt>{t.confirmEffect}</dt>
      <dd data-testid="{id}-body">{effect}</dd>
    </div>
    <div>
      <dt>{t.confirmPermission}</dt>
      <dd data-testid="{id}-permission">{permission}</dd>
    </div>
    <div>
      <dt>{t.confirmFallback}</dt>
      <dd data-testid="{id}-tunnel">{fallback}</dd>
    </div>
  </dl>
  {/if}
  {@render children?.()}
  <form novalidate onsubmit={submit}>
    {#if error}
      {#key error.seq}<p class="error" id="{id}-error" role="alert" data-testid="{id}-error">{error.text}</p>{/key}
    {/if}
    <div class="buttons">
      <button type="button" onclick={onclose} disabled={busy} data-testid="{id}-cancel">{t.updCancel}</button>
      <button type="submit" class={danger ? 'danger' : 'primary'} disabled={busy} data-testid="{id}-confirm">{busy ? busyLabel : confirmLabel}</button>
    </div>
  </form>
</Dialog>

<style>
  .plain {
    display: grid;
    gap: var(--space-2);
    overflow-wrap: anywhere;
  }

  .permission {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .facts {
    padding: var(--space-1) var(--space-3);
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    font-size: var(--text-sm);
  }

  .facts > div {
    display: grid;
    grid-template-columns: 6.5rem minmax(0, 1fr);
    gap: var(--space-3);
    padding-block: var(--space-2);
  }

  .facts > div + div {
    border-top: 1px solid var(--color-border);
  }

  dt {
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }

  dd {
    font-weight: var(--weight-medium);
    min-width: 0;
    overflow-wrap: anywhere;
  }

  form {
    display: grid;
    gap: var(--space-3);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .buttons button {
    flex: 1 1 9rem;
  }

  .error {
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
    font-weight: var(--weight-medium);
  }
</style>
