<script lang="ts">
  import { tick } from 'svelte';
  import { openAdmin } from '../lib/admin.svelte';
  import { adminIsOpen } from '../lib/adminState.svelte';
  import { adminErrorText } from '../lib/adminErrors';
  import { t } from '../lib/i18n';

  // The password inside a dialog that confirms a change (docs/UI.md,
  // "Administration mode"): one dialog asks and confirms, no second one follows.
  // It shows nothing while the mode is open. The dialog's button awaits
  // confirm() and goes on only on true.
  // As in AdminDialog, the password is only in the input element and in the one
  // request; it is cleared after every try.

  let input: HTMLInputElement | undefined = $state();
  let sending = $state(false);
  let error = $state<{ text: string; seq: number } | null>(null);
  let seq = 0;

  async function fail(text: string): Promise<false> {
    error = { text, seq: ++seq };
    await tick();
    input?.focus();
    return false;
  }

  /** True when the mode is open, with the typed password if it was not. */
  export async function confirm(): Promise<boolean> {
    if (adminIsOpen()) return true;
    if (sending || !input) return false;
    if (input.value === '') return fail(t.adminPasswordNeeded);
    sending = true;
    error = null;
    const r = await openAdmin(input.value);
    if (input) input.value = '';
    sending = false;
    if (r.ok) return true;
    // A lost session is shown by the app itself.
    if (r.kind === 'session') return false;
    return fail(adminErrorText(r).text);
  }

  // Enter in the field is the dialog's own button; in a form it submits anyway.
  function enter(event: KeyboardEvent): void {
    if (event.key !== 'Enter' || input?.form) return;
    event.preventDefault();
    input?.closest('dialog')?.querySelector<HTMLButtonElement>('button.primary')?.click();
  }
</script>

{#if !adminIsOpen()}
  <div class="field" data-testid="admin-field">
    <label for="adm-inline">{t.adminConfirmLabel}</label>
    <input
      id="adm-inline"
      type="password"
      autocomplete="current-password"
      autocapitalize="off"
      spellcheck="false"
      bind:this={input}
      onkeydown={enter}
      disabled={sending}
      aria-invalid={error ? 'true' : undefined}
      aria-describedby={error ? 'adm-inline-error' : undefined}
      data-testid="adm-inline-password"
    />
    {#if error}
      {#key error.seq}<p class="error" id="adm-inline-error" role="alert">{error.text}</p>{/key}
    {/if}
  </div>
{/if}

<style>
  .field {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-1);
  }

  label {
    font-weight: var(--weight-medium);
  }

  input {
    min-height: 2.5rem;
    padding: var(--space-2) var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  input[aria-invalid='true'] {
    border-color: var(--color-critical-border);
    border-width: 2px;
  }

  .error {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
    font-weight: var(--weight-medium);
  }

  @media (forced-colors: active) {
    input {
      border-color: CanvasText;
    }
  }

  /* Phone: 44 CSS px and 1rem text, so that iOS does not zoom the page on focus. */
  @media (max-width: 39.999rem) {
    input {
      min-height: var(--target-touch);
      font-size: 1rem;
    }
  }
</style>
