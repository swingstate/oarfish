<script lang="ts">
  import { closeAdmin } from '../lib/admin.svelte';
  import { adminIsOpen, adminMinutesLeft } from '../lib/adminState.svelte';
  import { fmt, t } from '../lib/i18n';

  // The state of the administration mode in the header (ADR 0014 S3): while it
  // is open, the minutes left and the button that ends it. Nothing is shown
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
    <p class="state" data-testid="adm-left">{fmt('adminHeader', { min: adminMinutesLeft() })}</p>
    <button type="button" onclick={() => void end()} disabled={ending} data-testid="adm-end">{t.adminEnd}</button>
  </section>
{/if}

<style>
  .admin {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    margin-bottom: var(--space-4);
    padding: var(--space-3);
    background: var(--color-warning-bg);
    border: 1px solid var(--color-warning-border);
    border-radius: var(--radius-md);
  }

  .state {
    font-size: var(--text-sm);
    font-weight: var(--weight-medium);
    color: var(--color-warning-fg);
  }

  /* The German label is one long word and the sidebar is narrow: wrap inside the frame, at the same type size. */
  button {
    min-width: 0;
    padding-inline: var(--space-2);
    hyphens: auto;
    overflow-wrap: anywhere;
  }

  @media (forced-colors: active) {
    .admin {
      border-color: CanvasText;
    }
  }
</style>
