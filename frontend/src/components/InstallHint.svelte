<script lang="ts">
  import { t } from '../lib/i18n';
  import { dismissInstall, installDismissed, installWay, isInstalled, runInstallPrompt } from '../lib/install.svelte';

  const way = $derived(installWay());
</script>

<!-- A card above the tab bar, not a dialog: the page stays usable. -->
{#if !installDismissed() && !isInstalled()}
  <aside class="install" aria-label={t.installTitle} data-testid="install-hint">
    <p class="title">{t.installTitle}</p>
    <p>{way === 'prompt' ? t.installText : way === 'ios' ? t.installIos : t.installMenu}</p>
    <div class="buttons">
      <button type="button" onclick={dismissInstall}>{t.installLater}</button>
      {#if way === 'prompt'}
        <button type="button" class="primary" onclick={() => void runInstallPrompt()}>{t.installNow}</button>
      {/if}
    </div>
  </aside>
{/if}

<style>
  .install {
    position: fixed;
    inset-inline: var(--space-3);
    inset-block-end: calc(4rem + env(safe-area-inset-bottom));
    z-index: 14;
    display: grid;
    gap: var(--space-2);
    padding: var(--space-3) var(--space-4);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-raised);
  }

  .title {
    font-weight: var(--weight-semibold);
  }

  .buttons {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
  }
</style>
