<script lang="ts">
  import { ensureAdmin } from '../../../lib/admin.svelte';
  import { BACKUP_PARTS, backupErrorText, backupFileName, createBackup, MIN_BACKUP_PASSWORD } from '../../../lib/backup';
  import { t } from '../../../lib/i18n';
  import Card from '../../Card.svelte';
  import FormField from '../../FormField.svelte';
  import FormMessage from '../../FormMessage.svelte';
  import PartList, { type Part } from './PartList.svelte';

  // What to back up, the password twice and the download (ADR 0022). The
  // password is dropped after the request.
  let chosen = $state<Record<string, boolean>>({ account: true, settings: true, shares: true });
  let password = $state('');
  let again = $state('');
  let busy = $state(false);
  let error = $state<string | null>(null);
  let done = $state(false);

  const sections = $derived(BACKUP_PARTS.filter((p) => chosen[p]));
  const parts = $derived<Part[]>([
    { id: 'account', icon: 'user', title: t.backupPartAccount, text: t.backupPartAccountText },
    { id: 'settings', icon: 'settings', title: t.restoreSettings, text: t.backupPartSettingsText },
    { id: 'shares', icon: 'network', title: t.restoreShares, text: t.backupPartSharesText },
    { id: 'apps', icon: 'apps', title: t.backupPartApps, text: t.backupPartAppsText, later: true },
    { id: 'appdata', icon: 'drive', title: t.backupPartAppData, text: t.backupPartAppDataText, later: true },
  ]);

  function save(file: Blob): void {
    const url = URL.createObjectURL(file);
    const a = document.createElement('a');
    a.href = url;
    a.download = backupFileName();
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  async function create(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    done = false;
    error = null;
    if ([...password].length < MIN_BACKUP_PASSWORD) error = t['backupErr.weak_password'];
    else if (password !== again) error = t.backupMismatch;
    if (error || !(await ensureAdmin())) return;
    busy = true;
    const r = await createBackup(password, sections);
    busy = false;
    if (!r.ok) {
      error = backupErrorText(r.code);
      return;
    }
    password = again = '';
    done = true;
    save(r.file);
  }
</script>

<Card id="backup-make" title={t.backupHeading} sub={t.backupMakeSub} icon="download">
  <form onsubmit={create} novalidate>
    <PartList label={t.backupWhat} {parts} bind:chosen disabled={busy} />
    <div class="two">
      <FormField id="backup-password" label={t.backupPassword} type="password" autocomplete="new-password" disabled={busy} bind:value={password} />
      <FormField id="backup-again" label={t.backupPasswordAgain} type="password" autocomplete="new-password" disabled={busy} bind:value={again} />
    </div>
    <p class="hint">{t.backupPasswordHelp}</p>
    {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}
    {#if done}<FormMessage tone="success">{t.backupDone}</FormMessage>{/if}
    <div class="actions">
      <button type="submit" class="primary" disabled={busy || sections.length === 0}>{busy ? t.backupBusy : t.backupCreate}</button>
    </div>
  </form>
</Card>

<style>
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr));
    gap: var(--space-2);
  }

  .hint {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .actions {
    display: flex;
    justify-content: flex-end;
    margin-top: auto;
  }
</style>
