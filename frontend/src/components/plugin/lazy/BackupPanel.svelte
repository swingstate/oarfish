<script lang="ts">
  import { ensureAdmin } from '../../../lib/admin.svelte';
  import { backupErrorText, backupFileName, createBackup, MIN_BACKUP_PASSWORD } from '../../../lib/backup';
  import { t } from '../../../lib/i18n';
  import Card from '../../Card.svelte';
  import FormField from '../../FormField.svelte';
  import FormMessage from '../../FormMessage.svelte';
  import RestorePanel from './RestorePanel.svelte';

  // The core's own part beside the plugin's page: the password, twice, and the
  // download (ADR 0022). The password is dropped after the request.
  let password = $state('');
  let again = $state('');
  let busy = $state(false);
  let error = $state<string | null>(null);
  let done = $state(false);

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
    const r = await createBackup(password);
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

<div class="pair">
  <Card id="backup-create" title={t.backupHeading}>
    <p>{t.backupLater}</p>
    <form onsubmit={create} novalidate>
      <FormField id="backup-password" label={t.backupPassword} help={t.backupPasswordHelp} type="password" autocomplete="new-password" disabled={busy} bind:value={password} />
      <FormField id="backup-again" label={t.backupPasswordAgain} type="password" autocomplete="new-password" disabled={busy} bind:value={again} />
      {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}
      {#if done}<FormMessage tone="success">{t.backupDone}</FormMessage>{/if}
      <button type="submit" disabled={busy}>{busy ? t.backupBusy : t.backupCreate}</button>
    </form>
  </Card>
  <RestorePanel />
</div>

<style>
  /* The two cards share the row in equal parts and are equally high, also one below the other. */
  .pair {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr));
    grid-auto-rows: 1fr;
    gap: var(--grid-gap);
  }

  form {
    display: grid;
    grid-template-columns: minmax(0, 24rem);
    gap: var(--space-3);
    justify-items: start;
  }
</style>
