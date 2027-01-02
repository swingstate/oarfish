<script lang="ts">
  import { ensureAdmin } from '../../../lib/admin.svelte';
  import { backupErrorText, fetchPreviousBackup, fileToBase64, inspectBackup, MAX_RESTORE_BYTES, restoreBackup, type BackupPreview, type RestoreReport } from '../../../lib/backup';
  import { readFromPlace } from '../../../lib/backupPlace';
  import { backupState, loadBackupState } from '../../../lib/backupState.svelte';
  import { filesAvailable, filesErrorText } from '../../../lib/files.svelte';
  import { formatDateTime } from '../../../lib/format';
  import { fmt, has, msg, t } from '../../../lib/i18n';
  import Card from '../../Card.svelte';
  import FormField from '../../FormField.svelte';
  import FormMessage from '../../FormMessage.svelte';
  import Icon from '../../Icon.svelte';
  import BackupPlace from './BackupPlace.svelte';
  import PartList, { type Part } from './PartList.svelte';

  // The restore in three steps (ADR 0022, B-6): file and password, what to
  // take, the report. The passwords are dropped after the restore.
  let chosenFile = $state<File | null>(null);
  let password = $state('');
  let file = '';
  let preview = $state<BackupPreview | null>(null);
  let report = $state<RestoreReport | null>(null);
  let chosen = $state<Record<string, boolean>>({});
  let loginPassword = $state('');
  let currentPassword = $state('');
  let busy = $state(false);
  let over = $state(false);
  let error = $state<string | null>(null);
  let picker = $state<HTMLInputElement>();
  let browsing = $state(false);
  const previous = $derived(backupState()?.previous);

  const step = $derived(report ? 2 : preview ? 1 : 0);
  const steps = $derived([t.restoreStepFile, t.restoreStepChoose, t.restoreStepDone]);
  const sub = $derived(preview ? fmt('restoreSummary', { hardware: preview.hardware, date: formatDateTime(preview.created) ?? '' }) : t.restoreSub);
  const parts = $derived.by<Part[]>(() => {
    if (!preview) return [];
    const list: Part[] = [];
    if (preview.account) list.push({ id: 'account', icon: 'user', title: t.backupPartAccount, text: preview.account.username });
    if (preview.settings) list.push({ id: 'settings', icon: 'settings', title: t.restoreSettings, text: t.backupPartSettingsText });
    if (preview.shares.length > 0) {
      const text = fmt('restoreShareCount', { count: preview.shares.length, there: preview.shares.filter((s) => s.exists).length });
      list.push({ id: 'shares', icon: 'network', title: t.restoreShares, text });
    }
    const apps = preview.apps ?? [];
    if (apps.length > 0) {
      const text = fmt('restoreAppCount', { count: apps.length, there: apps.filter((a) => a.here).length });
      list.push({ id: 'apps', icon: 'apps', title: t.backupPartApps, text });
    }
    return list;
  });
  const takes = (id: string) => parts.some((p) => p.id === id) && chosen[id] === true;
  const ready = $derived(parts.some((p) => chosen[p.id]) && (!takes('account') || (loginPassword !== '' && currentPassword !== '')));

  function start(): void {
    preview = null;
    report = null;
    error = null;
    file = '';
    loginPassword = currentPassword = '';
  }

  function pick(list: FileList | null | undefined): void {
    start();
    chosenFile = list?.[0] ?? null;
  }

  async function fromPlace(root: string, path: string): Promise<void> {
    if (root === '') return;
    start();
    busy = true;
    const r = await readFromPlace(root, path, MAX_RESTORE_BYTES);
    busy = false;
    if (!r.ok) {
      error = r.code === 'not_a_backup' ? backupErrorText(r.code) : filesErrorText(r.code, r.retryAfter, true);
      return;
    }
    chosenFile = r.file;
    browsing = false;
  }

  async function fromPrevious(): Promise<void> {
    start();
    if (!(await ensureAdmin())) return;
    busy = true;
    const r = await fetchPreviousBackup();
    busy = false;
    if (!r.ok) {
      error = backupErrorText(r.code);
      return;
    }
    chosenFile = new File([r.file], t.restorePreviousName);
  }

  function dropped(event: DragEvent): void {
    event.preventDefault();
    over = false;
    if (!busy) pick(event.dataTransfer?.files);
  }

  async function check(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    start();
    if (!chosenFile || !password) return;
    if (chosenFile.size > MAX_RESTORE_BYTES) {
      error = backupErrorText('not_a_backup');
      return;
    }
    if (!(await ensureAdmin())) return;
    busy = true;
    file = await fileToBase64(chosenFile);
    const r = await inspectBackup(password, file);
    busy = false;
    if (!r.ok) {
      error = backupErrorText(r.code);
      return;
    }
    preview = r.value;
    chosen = { account: !!r.value.account, settings: !!r.value.settings, shares: r.value.shares.length > 0, apps: (r.value.apps ?? []).some((a) => a.here) };
  }

  async function restore(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    error = null;
    if (!ready || !(await ensureAdmin())) return;
    busy = true;
    const account = takes('account');
    const r = await restoreBackup({
      password,
      file,
      account,
      settings: takes('settings'),
      shares: takes('shares'),
      apps: takes('apps'),
      login_password: account ? loginPassword : '',
      current_password: account ? currentPassword : '',
    });
    busy = false;
    if (!r.ok) {
      error = backupErrorText(r.code);
      return;
    }
    preview = null;
    password = loginPassword = currentPassword = file = '';
    chosenFile = null;
    report = r.value;
    void loadBackupState();
  }

  const part = (result: string) => (result === 'done' ? t.restoreDone : t.restoreFailed);
  function appResult(code: string): string {
    const key = `restoreApp.${code}`;
    return has(key) ? msg(key) : fmt('restoreAppFailed', { code });
  }
  function shareResult(code: string): string {
    if (code === 'done') return t.restoreDone;
    if (code === 'exists') return t.restoreShareExists;
    return has(`sharesErr.${code}`) ? msg(`sharesErr.${code}`) : t.restoreFailed;
  }
</script>

<Card id="backup-restore" title={t.restoreHeading} {sub} icon="upload">
  <div class="flow">
    <ol class="steps" aria-label={t.restoreSteps}>
      {#each steps as name, i (name)}
        <li aria-current={i === step ? 'step' : undefined}><span class="number">{i + 1}</span>{name}</li>
      {/each}
    </ol>

    {#if report}
      <ul class="report" data-testid="restore-report">
        {#if report.account !== 'skipped'}<li>{t.backupPartAccount}: {part(report.account)}</li>{/if}
        {#if report.settings !== 'skipped'}<li>{t.restoreSettings}: {part(report.settings)}</li>{/if}
        {#if report.monitoring && report.monitoring !== 'skipped'}<li>{t.restoreMonitoring}: {appResult(report.monitoring)}</li>{/if}
        {#each report.shares as s (s.name)}
          <li>{s.name}: {shareResult(s.result)}</li>
        {/each}
        {#each report.apps ?? [] as a (a.name)}
          <li>{a.name}: {appResult(a.result)}</li>
        {/each}
      </ul>
      {#if report.sign_in_again}<FormMessage tone="information">{t.restoreSignIn}</FormMessage>{/if}
      <div class="actions">
        {#if report.sign_in_again}
          <button type="button" class="primary" onclick={() => location.reload()}>{t.restoreSignInButton}</button>
        {:else}
          <button type="button" class="primary" onclick={start}>{t.restoreAgain}</button>
        {/if}
      </div>
    {:else if preview}
      <form onsubmit={restore} novalidate>
        <PartList label={t.restoreWhat} {parts} bind:chosen disabled={busy} />
        {#if takes('account')}
          <div class="two">
            <FormField id="restore-login" label={t.restoreLoginPassword} type="password" autocomplete="off" disabled={busy} bind:value={loginPassword} />
            <FormField id="restore-current" label={t.restoreCurrentPassword} type="password" autocomplete="current-password" disabled={busy} bind:value={currentPassword} />
          </div>
          <p class="hint">{t.restoreThenSignIn}</p>
        {/if}
        {#if takes('settings') && (preview.settings?.lan || preview.settings?.tailnet)}<p class="hint">{t.restoreNetworkHint}</p>{/if}
        {#if takes('apps')}<p class="hint">{t.restoreAppsHint}</p>{/if}
        {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}
        <div class="actions">
          <button type="button" disabled={busy} onclick={start}>{t.restoreCancel}</button>
          <button type="submit" class="primary" disabled={busy || !ready}>{busy ? t.restoreBusy : t.restoreStart}</button>
        </div>
      </form>
    {:else}
      <form onsubmit={check} novalidate>
        <!-- The button is the way in for the keyboard; dropping is in addition. -->
        <div
          class="drop"
          class:over
          role="group"
          aria-label={t.restoreFile}
          ondragover={(e) => {
            e.preventDefault();
            over = true;
          }}
          ondragleave={() => (over = false)}
          ondrop={dropped}
        >
          <Icon name="file" />
          <span>{chosenFile ? chosenFile.name : t.restoreDrop}</span>
          <input type="file" accept=".oarfish-backup" hidden bind:this={picker} onchange={(e) => pick(e.currentTarget.files)} data-testid="restore-file" />
          <div class="ways">
            <button type="button" disabled={busy} onclick={() => picker?.click()}>{t.restoreChoose}</button>
            <button type="button" disabled={busy || !filesAvailable()} aria-expanded={browsing} onclick={() => (browsing = !browsing)}>{t.restoreFromPlace}</button>
          </div>
        </div>
        {#if !filesAvailable()}<p class="hint">{t.backupPlaceNeedsFiles} <a href="#/plugins">{t.plgToPluginsPage}</a></p>{/if}
        {#if browsing}<BackupPlace files onpick={(r, p) => void fromPlace(r, p)} />{/if}
        {#if previous}
          <p class="hint">
            {fmt('restorePreviousAt', { date: formatDateTime(previous) ?? '' })}
            <button type="button" class="link" disabled={busy} onclick={() => void fromPrevious()}>{t.restorePreviousLoad}</button>
          </p>
        {/if}
        <FormField id="restore-password" label={t.restorePassword} type="password" autocomplete="off" disabled={busy} bind:value={password} />
        {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}
        <div class="actions">
          <button type="submit" class="primary" disabled={busy || !chosenFile || !password}>{t.restoreCheck}</button>
        </div>
      </form>
    {/if}
  </div>
</Card>

<style>
  .flow,
  form {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--space-2);
  }

  .steps {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-4);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .steps li {
    display: flex;
    align-items: center;
    gap: var(--space-1);
  }

  .number {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 1.35rem;
    height: 1.35rem;
    font-weight: var(--weight-bold);
    background: var(--color-surface-muted);
    border-radius: var(--radius-full);
  }

  li[aria-current='step'] {
    color: var(--color-text);
    font-weight: var(--weight-bold);
  }

  li[aria-current='step'] .number {
    color: var(--color-accent-fg);
    background: var(--color-accent);
  }

  .drop {
    display: flex;
    flex: 1;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--space-2);
    min-height: 6rem;
    padding: var(--space-3);
    font-size: var(--text-sm);
    text-align: center;
    overflow-wrap: anywhere;
    color: var(--color-text-secondary);
    border: 2px dashed var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  .ways {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: var(--space-2);
  }

  .drop.over {
    background: var(--color-accent-subtle-bg);
  }

  .two {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr));
    gap: var(--space-2);
  }

  .hint {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .link {
    padding: 0;
    color: var(--color-accent);
    text-decoration: underline;
    background: none;
    border: 0;
  }

  .report {
    max-height: 16rem;
    overflow-y: auto;
    display: grid;
    gap: var(--space-2);
    padding: 0;
    list-style: none;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
    margin-top: auto;
  }

  @media (forced-colors: active) {
    li[aria-current='step'] {
      text-decoration: underline;
    }
  }
</style>
