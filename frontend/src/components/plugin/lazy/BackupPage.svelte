<script lang="ts">
  import { onMount } from 'svelte';
  import { ensureAdmin } from '../../../lib/admin.svelte';
  import { backupErrorText, setBackupNotice } from '../../../lib/backup';
  import { backupState, loadBackupState } from '../../../lib/backupState.svelte';
  import { t } from '../../../lib/i18n';
  import FormMessage from '../../FormMessage.svelte';
  import Switch from '../../Switch.svelte';
  import Notice from '../../Notice.svelte';
  import PageHeader from '../../PageHeader.svelte';
  import BackupPanel from './BackupPanel.svelte';
  import RestorePanel from './RestorePanel.svelte';

  // The page Sicherung (ADR 0022): two cards of the same size, and the note of
  // what a backup never holds (ORB-BAK-009), which stays through every step.
  let { title }: { title: string } = $props();

  let error = $state<string | null>(null);
  const status = $derived(backupState());
  onMount(() => void loadBackupState());

  async function setNotice(on: boolean): Promise<void> {
    error = null;
    if (!(await ensureAdmin())) return;
    const r = await setBackupNotice(on);
    if (!r.ok) error = backupErrorText(r.code);
    await loadBackupState();
  }
</script>

<PageHeader {title} subtitle={t.backupSubtitle} />
<div class="grid">
  <BackupPanel />
  <RestorePanel />
</div>
<Notice tone="information">{t.backupNoApps}</Notice>
{#if status}
  <div class="notice-switch">
    <Switch checked={status.notice} label={t.backupNoticeSwitch} onchange={(on) => void setNotice(on)} testid="backup-notice" />
  </div>
{/if}
{#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}

<style>
  .grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--grid-gap);
    margin-bottom: var(--grid-gap);
  }

  .notice-switch {
    margin-top: var(--space-3);
    padding: var(--space-2) var(--space-4);
    background: var(--color-surface);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-card);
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
