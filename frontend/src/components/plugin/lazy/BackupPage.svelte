<script lang="ts">
  import { t } from '../../../lib/i18n';
  import Notice from '../../Notice.svelte';
  import PageHeader from '../../PageHeader.svelte';
  import BackupPanel from './BackupPanel.svelte';
  import RestorePanel from './RestorePanel.svelte';

  // The page Sicherung (ADR 0022): two cards of the same size, and the note of
  // what a backup never holds (ORB-BAK-009), which stays through every step.
  let { title }: { title: string } = $props();
</script>

<PageHeader {title} subtitle={t.backupSubtitle} />
<div class="grid">
  <BackupPanel />
  <RestorePanel />
</div>
<Notice tone="information">{t.backupNoApps}</Notice>

<style>
  .grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--grid-gap);
    margin-bottom: var(--grid-gap);
  }

  @media (min-width: 75rem) {
    .grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }

  /* The content fills the card, so the main button of both sits at the bottom. */
  .grid :global(.card > .body),
  .grid :global(.card > .body > *) {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--space-3);
  }
</style>
