<script lang="ts">
  import { ensureAdmin } from '../../../lib/admin.svelte';
  import { backupErrorText, fileToBase64, inspectBackup, MAX_RESTORE_BYTES, restoreBackup, type BackupPreview, type RestoreReport } from '../../../lib/backup';
  import { formatDateTime } from '../../../lib/format';
  import { fmt, has, msg, t } from '../../../lib/i18n';
  import Card from '../../Card.svelte';
  import FormField from '../../FormField.svelte';
  import FormMessage from '../../FormMessage.svelte';

  // The restore (ADR 0022, B-6): file and password, what is in it, what to
  // take, and the report. The passwords are dropped after the restore.
  let files = $state<FileList | undefined>();
  let password = $state('');
  let file = '';
  let preview = $state<BackupPreview | null>(null);
  let report = $state<RestoreReport | null>(null);
  let takeAccount = $state(true);
  let takeSettings = $state(true);
  let takeShares = $state(true);
  let loginPassword = $state('');
  let currentPassword = $state('');
  let busy = $state(false);
  let error = $state<string | null>(null);

  function forget(): void {
    preview = null;
    report = null;
    error = null;
    file = '';
  }

  async function check(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    forget();
    const chosen = files?.[0];
    if (!chosen || !password) return;
    if (chosen.size > MAX_RESTORE_BYTES) {
      error = backupErrorText('not_a_backup');
      return;
    }
    if (!(await ensureAdmin())) return;
    busy = true;
    file = await fileToBase64(chosen);
    const r = await inspectBackup(password, file);
    busy = false;
    if (!r.ok) {
      error = backupErrorText(r.code);
      return;
    }
    preview = r.value;
    takeAccount = !!r.value.account;
    takeSettings = !!r.value.settings;
    takeShares = r.value.shares.length > 0;
  }

  async function restore(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    error = null;
    if (takeAccount && (!loginPassword || !currentPassword)) return;
    if (!(await ensureAdmin())) return;
    busy = true;
    const r = await restoreBackup({
      password,
      file,
      account: takeAccount,
      settings: takeSettings,
      shares: takeShares,
      login_password: takeAccount ? loginPassword : '',
      current_password: takeAccount ? currentPassword : '',
    });
    busy = false;
    if (!r.ok) {
      error = backupErrorText(r.code);
      return;
    }
    preview = null;
    password = loginPassword = currentPassword = file = '';
    report = r.value;
  }

  const part = (result: string) => (result === 'done' ? t.restoreDone : t.restoreFailed);
  function shareResult(code: string): string {
    if (code === 'done') return t.restoreDone;
    if (code === 'exists') return t.restoreShareExists;
    return has(`sharesErr.${code}`) ? msg(`sharesErr.${code}`) : t.restoreFailed;
  }
</script>

<Card id="backup-restore" title={t.restoreHeading}>
  <form onsubmit={check} novalidate>
    <label for="restore-file">{t.restoreFile}</label>
    <input id="restore-file" type="file" accept=".oarfish-backup" disabled={busy} bind:files onchange={forget} />
    <FormField id="restore-password" label={t.restorePassword} type="password" autocomplete="off" disabled={busy} bind:value={password} />
    <button type="submit" disabled={busy || !files?.length || !password}>{t.restoreCheck}</button>
  </form>

  {#if preview}
    <form onsubmit={restore} novalidate>
      <p>{fmt('restoreFrom', { hardware: preview.hardware, date: formatDateTime(preview.created) ?? '', release: preview.release })}</p>
      {#if preview.account}
        <label><input type="checkbox" bind:checked={takeAccount} disabled={busy} /> {fmt('restoreAccount', { name: preview.account.username })}</label>
        {#if takeAccount}
          <FormField id="restore-login" label={t.restoreLoginPassword} type="password" autocomplete="off" disabled={busy} bind:value={loginPassword} />
          <FormField id="restore-current" label={t.restoreCurrentPassword} type="password" autocomplete="current-password" disabled={busy} bind:value={currentPassword} />
        {/if}
      {/if}
      {#if preview.settings}
        <label><input type="checkbox" bind:checked={takeSettings} disabled={busy} /> {t.restoreSettings}</label>
        {#if preview.settings.lan || preview.settings.tailnet}<p>{t.restoreNetworkHint}</p>{/if}
      {/if}
      {#if preview.shares.length > 0}
        <label><input type="checkbox" bind:checked={takeShares} disabled={busy} /> {t.restoreShares}</label>
        <ul>
          {#each preview.shares as s (s.name)}
            <li>{s.name} ({s.host}, {s.share}){#if s.exists}: {t.restoreShareExists}{/if}</li>
          {/each}
        </ul>
      {/if}
      <p>{t.backupNoApps}</p>
      <button type="submit" disabled={busy || !(takeAccount || takeSettings || takeShares) || (takeAccount && (!loginPassword || !currentPassword))}>
        {busy ? t.restoreBusy : t.restoreStart}
      </button>
    </form>
  {/if}

  {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}

  {#if report}
    <ul data-testid="restore-report">
      {#if report.settings !== 'skipped'}<li>{t.restoreSettings}: {part(report.settings)}</li>{/if}
      {#if report.account !== 'skipped'}<li>{t.restoreAccountName}: {part(report.account)}</li>{/if}
      {#each report.shares as s (s.name)}
        <li>{s.name}: {shareResult(s.result)}</li>
      {/each}
    </ul>
    <p>{t.backupNoApps}</p>
    {#if report.sign_in_again}
      <FormMessage tone="success">{t.restoreSignIn}</FormMessage>
      <button type="button" onclick={() => location.reload()}>{t.restoreSignInButton}</button>
    {/if}
  {/if}
</Card>

<style>
  form {
    display: grid;
    grid-template-columns: minmax(0, 24rem);
    gap: var(--space-3);
    justify-items: start;
  }
</style>
