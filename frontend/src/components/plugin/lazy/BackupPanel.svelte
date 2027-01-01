<script lang="ts">
  import { ensureAdmin } from '../../../lib/admin.svelte';
  import { BACKUP_PARTS, backupErrorText, backupFileName, backupTargetName, createBackup, markSaved, MIN_BACKUP_PASSWORD } from '../../../lib/backup';
  import { ensureFolder, homeFolder, validFolderName, writeToPlace } from '../../../lib/backupPlace';
  import { loadBackupState } from '../../../lib/backupState.svelte';
  import { filesAvailable, filesErrorText, joinPath, placeText } from '../../../lib/files.svelte';
  import { fmt, t } from '../../../lib/i18n';
  import Card from '../../Card.svelte';
  import FormField from '../../FormField.svelte';
  import FormMessage from '../../FormMessage.svelte';
  import BackupTarget from './BackupTarget.svelte';
  import PartList, { type Part } from './PartList.svelte';

  // What to back up, where to, and the password twice (ADR 0022). The password
  // is dropped after the request.
  let chosen = $state<Record<string, boolean>>({ account: true, settings: true, shares: true });
  let password = $state('');
  let again = $state('');
  let busy = $state(false);
  let error = $state<string | null>(null);
  let done = $state<string | null>(null);
  let target = $state<'download' | 'place'>('download');
  // Where the folder of the backups lies, and its name. A null path is the own
  // folder on the system drive, which is looked up when it is needed.
  let root = $state('');
  let path = $state<string | null>(null);
  let folder = $state('');
  const toPlace = $derived(target === 'place' && filesAvailable());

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
    done = null;
    error = null;
    if ([...password].length < MIN_BACKUP_PASSWORD) error = t['backupErr.weak_password'];
    else if (password !== again) error = t.backupMismatch;
    else if (toPlace && root === '') error = t.backupNoPlace;
    else if (toPlace && !validFolderName(folder.trim())) error = t.backupBadFolder;
    if (error || !(await ensureAdmin())) return;
    busy = true;
    // The folder first: nothing is made up for a place that cannot be written.
    let dir = '';
    if (toPlace) {
      const parent = path ?? (await homeFolder());
      const made = parent === null ? null : await ensureFolder(root, parent, folder.trim());
      if (!made?.ok) {
        busy = false;
        error = made ? filesErrorText(made.code, made.retryAfter) : t.backupNoHome;
        return;
      }
      dir = joinPath(parent!, folder.trim());
    }
    const r = await createBackup(password, sections);
    if (!r.ok) {
      busy = false;
      error = backupErrorText(r.code);
      return;
    }
    if (toPlace) {
      const name = backupTargetName();
      const written = await writeToPlace(root, dir, name, r.file);
      if (!written.ok) {
        busy = false;
        error = filesErrorText(written.code, written.retryAfter);
        return;
      }
      done = fmt('backupStored', { place: placeText(root, dir), name });
    } else {
      save(r.file);
      done = t.backupDone;
    }
    password = again = '';
    // Only now the notice may go.
    await markSaved(r.id);
    busy = false;
    void loadBackupState();
  }
</script>

<Card id="backup-make" title={t.backupHeading} sub={t.backupMakeSub} icon="download">
  <form onsubmit={create} novalidate>
    <PartList label={t.backupWhat} {parts} bind:chosen disabled={busy} />
    <fieldset class="target">
      <legend>{t.backupWhere}</legend>
      <label><input type="radio" value="download" bind:group={target} disabled={busy} />{t.backupWhereDownload}</label>
      <label><input type="radio" value="place" bind:group={target} disabled={busy || !filesAvailable()} />{t.backupWherePlace}</label>
    </fieldset>
    {#if !filesAvailable()}<p class="hint">{t.backupPlaceNeedsFiles} <a href="#/plugins">{t.plgToPluginsPage}</a></p>{/if}
    {#if toPlace}<BackupTarget {busy} bind:folder onpick={(r, p) => ((root = r), (path = p), (error = null))} />{/if}
    <div class="two">
      <FormField id="backup-password" label={t.backupPassword} type="password" autocomplete="new-password" disabled={busy} bind:value={password} />
      <FormField id="backup-again" label={t.backupPasswordAgain} type="password" autocomplete="new-password" disabled={busy} bind:value={again} />
    </div>
    <p class="hint">{t.backupPasswordHelp}</p>
    {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}
    {#if done}<FormMessage tone="success">{done}</FormMessage>{/if}
    <div class="actions">
      <button type="submit" class="primary" disabled={busy || sections.length === 0}>{busy ? t.backupBusy : toPlace ? t.backupStore : t.backupCreate}</button>
    </div>
  </form>
</Card>

<style>
  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr));
    gap: var(--space-2);
  }

  .target {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-4);
    margin: 0;
    padding: 0;
    border: 0;
    font-size: var(--text-sm);
  }

  legend {
    margin-bottom: var(--space-2);
    padding: 0;
    font-size: var(--text-xs);
    font-weight: var(--weight-bold);
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--color-text-secondary);
  }

  .target label {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: var(--target-min);
  }

  .target input {
    width: 1.05rem;
    height: 1.05rem;
    margin: 0;
    accent-color: var(--color-accent);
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
