<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { adminAnswered, adminAsked, openAdmin } from '../lib/admin.svelte';
  import { adminErrorText } from '../lib/adminErrors';
  import { t } from '../lib/i18n';
  import Dialog from './Dialog.svelte';

  // The password dialog of the administration mode (ADR 0014 S3; docs/UI.md,
  // "Administration mode"). An action that needs the mode asks for it through
  // ensureAdmin(); this dialog opens once, takes the password, and the action
  // goes on when the mode is open. The frame is the shared Dialog: the focus
  // goes back to where it was on closing; Escape and "Abbrechen" close it while
  // no request runs.
  // The password is only in the input element and in the one request: the code
  // reads it from the element when the form is sent and clears the element on
  // close, on error and on success. No variable, store, log or URL holds it.

  let input: HTMLInputElement | undefined = $state();
  let hasPassword = $state(false);
  let sending = $state(false);
  let error = $state<{ text: string; seq: number } | null>(null);
  let seq = 0;
  let open = $state(false);

  const asked = $derived(adminAsked());

  function clearPassword(): void {
    if (input) input.value = '';
    hasPassword = false;
  }

  function show(): void {
    error = null;
    clearPassword();
    open = true;
  }

  async function hide(opened: boolean): Promise<void> {
    open = false;
    clearPassword();
    error = null;
    await tick(); // the dialog closes and gives the focus back before the action goes on
    adminAnswered(opened);
  }

  $effect(() => {
    if (asked && !untrack(() => open)) show();
  });

  function cancel(): void {
    if (!sending) void hide(false);
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (sending || !input || input.value === '') return;
    sending = true;
    error = null;
    const r = await openAdmin(input.value);
    clearPassword();
    sending = false;
    if (r.ok) {
      await hide(true);
      return;
    }
    if (r.kind === 'session') {
      await hide(false);
      return;
    }
    error = { text: adminErrorText(r).text, seq: ++seq };
    await tick();
    input?.focus();
  }

  const describedBy = $derived(error ? 'adm-error' : undefined);
</script>

<Dialog id="adm" title={t.adminDialogTitle} open={open && !!asked} busy={sending} onclose={cancel}>
  <p>{t.adminDialogBody}</p>
  <form novalidate onsubmit={(e) => void submit(e)}>
    <div class="field">
      <label for="adm-password">{t.adminPasswordLabel}</label>
      <input
        id="adm-password"
        name="adm-password"
        type="password"
        autocomplete="current-password"
        autocapitalize="off"
        spellcheck="false"
        required
        bind:this={input}
        oninput={() => (hasPassword = !!input && input.value !== '')}
        disabled={sending}
        aria-invalid={error ? 'true' : undefined}
        aria-describedby={describedBy}
        data-testid="adm-password"
      />
      {#if error}
        {#key error.seq}<p class="error" id="adm-error" role="alert" data-testid="adm-error">{error.text}</p>{/key}
      {/if}
    </div>
    <div class="buttons">
      <button type="button" onclick={cancel} disabled={sending} data-testid="adm-cancel">{t.updCancel}</button>
      <button type="submit" class="primary" disabled={!hasPassword || sending} data-testid="adm-submit">{sending ? t.adminWorking : t.adminOpen}</button>
    </div>
  </form>
</Dialog>

<style>
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-3);
  }

  form {
    display: grid;
    gap: var(--space-3);
  }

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

  input:disabled {
    color: var(--color-text-disabled);
    background: var(--color-surface-muted);
    cursor: not-allowed;
  }

  .error {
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
