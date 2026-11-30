<script lang="ts">
  import { tick } from 'svelte';
  import { adminAnswered, adminAsked, openAdmin } from '../lib/admin.svelte';
  import { adminErrorText } from '../lib/adminErrors';
  import { t } from '../lib/i18n';

  // The password dialog of the administration mode (ADR 0014 S3; docs/UI.md,
  // "Administration mode"). An action that needs the mode asks for it through
  // ensureAdmin(); this dialog opens once, takes the password, and the action
  // goes on when the mode is open. A native modal dialog: the browser keeps the
  // focus inside; the focus goes to the title on opening and back to where it
  // was on closing; Escape and "Abbrechen" close it while no request runs.
  // The password is only in the input element and in the one request: the code
  // reads it from the element when the form is sent and clears the element on
  // close, on error and on success. No variable, store, log or URL holds it.

  let dialog: HTMLDialogElement | undefined = $state();
  let titleEl: HTMLElement | undefined = $state();
  let input: HTMLInputElement | undefined = $state();
  let hasPassword = $state(false);
  let sending = $state(false);
  let error = $state<{ text: string; seq: number } | null>(null);
  let seq = 0;
  let shown = false;
  let before: Element | null = null;

  const asked = $derived(adminAsked());

  function clearPassword(): void {
    if (input) input.value = '';
    hasPassword = false;
  }

  async function show(): Promise<void> {
    shown = true;
    before = document.activeElement;
    error = null;
    clearPassword();
    await tick();
    if (dialog && typeof dialog.showModal === 'function') dialog.showModal();
    else dialog?.setAttribute('open', '');
    titleEl?.focus();
  }

  async function hide(opened: boolean): Promise<void> {
    shown = false;
    clearPassword();
    error = null;
    if (dialog && typeof dialog.close === 'function') dialog.close();
    else dialog?.removeAttribute('open');
    if (before instanceof HTMLElement) before.focus();
    before = null;
    adminAnswered(opened);
  }

  $effect(() => {
    if (asked && !shown) void show();
  });

  function cancel(): void {
    if (!sending) void hide(false);
  }

  function onKey(event: KeyboardEvent): void {
    if (event.key === 'Escape') {
      event.preventDefault();
      cancel();
    }
  }

  function onCancel(event: Event): void {
    // The browser's own Escape: closed the same way, or refused while a request runs.
    event.preventDefault();
    cancel();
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

  const describedBy = $derived(['adm-help', error ? 'adm-error' : null].filter(Boolean).join(' '));
</script>

<dialog bind:this={dialog} aria-labelledby="adm-title" onkeydown={onKey} oncancel={onCancel} data-testid="adm-dialog">
  {#if asked}
    <div class="content">
      <h2 id="adm-title" tabindex="-1" bind:this={titleEl}>{t.adminDialogTitle}</h2>
      <p>{t.adminDialogBody}</p>
      <form novalidate onsubmit={(e) => void submit(e)}>
        <div class="field">
          <label for="adm-password">{t.adminPasswordLabel}</label>
          <p class="help" id="adm-help">{t.adminPasswordHelp}</p>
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
    </div>
  {/if}
</dialog>

<style>
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-3);
  }

  dialog {
    width: min(32rem, calc(100vw - 2 * var(--space-4)));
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

  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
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
    dialog,
    input {
      border-color: CanvasText;
    }
  }
</style>
