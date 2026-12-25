<script lang="ts">
  import { closeAdmin } from '../lib/admin.svelte';
  import { adminForSession, adminIsOpen, adminMinutesLeft } from '../lib/adminState.svelte';
  import { fmt, t } from '../lib/i18n';

  // The state of the administration mode in the header (ADR 0014 S3): while it
  // is open, one quiet line with the minutes left (none for the whole sign-in) and a short way to end it. Nothing is shown
  // while it is closed: an action that needs it asks for the password.
  let ending = $state(false);

  async function end(): Promise<void> {
    ending = true;
    await closeAdmin();
    ending = false;
  }
</script>

{#if adminIsOpen()}
  <section class="admin" aria-label={t.adminBarLabel} data-testid="adm-bar">
    <p class="state" data-testid="adm-left">{adminForSession() ? t.adminHeaderSession : fmt('adminHeader', { min: adminMinutesLeft() })}</p>
    <button type="button" onclick={() => void end()} disabled={ending} aria-label={t.adminEnd} title={t.adminEnd} data-testid="adm-end">{t.adminEndShort}</button>
  </section>
{/if}

<style>
  .admin {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
    padding-inline: var(--space-3) var(--space-1);
    background: var(--color-warning-bg);
    border-radius: var(--radius-sm);
    white-space: nowrap;
  }

  .state {
    font-size: var(--text-xs);
    font-weight: var(--weight-medium);
    color: var(--color-warning-fg);
  }

  button {
    min-width: 0;
    padding-inline: var(--space-2);
    font-size: var(--text-xs);
    color: var(--color-warning-fg);
    background: transparent;
    border-color: transparent;
    text-decoration: underline;
  }

  @media (forced-colors: active) {
    .admin {
      border: 1px solid CanvasText;
    }
  }
</style>
