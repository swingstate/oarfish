<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Card from '../components/Card.svelte';
  import Dialog from '../components/Dialog.svelte';
  import FormField from '../components/FormField.svelte';
  import FormMessage from '../components/FormMessage.svelte';
  import HardwareUserCard from '../components/HardwareUserCard.svelte';
  import MfaCard from '../components/MfaCard.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { errorText, type ErrorField } from '../lib/authErrors';
  import { fmt, has, msg, t } from '../lib/i18n';
  import { endSessions, fetchAccount, saveProfile, type Account, type AccountActivity } from '../lib/account';
  import { closeAdmin, ensureAdmin } from '../lib/admin.svelte';
  import { adminForSession, adminIsOpen, adminMinutesLeft } from '../lib/adminState.svelte';
  import { rootLabel } from '../lib/files.svelte';
  import { loadUserLink, userLink } from '../lib/hardwareUser.svelte';
  import { NETWORK_SETTINGS_HASH } from '../lib/networkArea';
  import { formatDateTime } from '../lib/format';
  import { filesAvailable } from '../lib/files.svelte';
  import { startFolder } from '../lib/profile.svelte';
  import { changePassword, passwordProblem, sessionUser } from '../lib/session';

  const user = sessionUser() ?? '';
  let account = $state<Account | null>(null);
  let renaming = $state(false);
  let name = $state('');
  let saveFailed = $state(false);
  let working = $state(false);
  const title = $derived(account?.display_name || user);
  const linked = $derived(userLink()?.reason === '' ? userLink()!.name : '');
  const folders = $derived(['', ...(linked ? ['own'] : []), 'home', 'media', 'mnt', 'srv']);
  const folderName = (f: string) => (f === '' ? t.accStartNone : f === 'own' ? t.accStartOwn : rootLabel(f));

  const load = () => void fetchAccount().then((a) => (account = a));
  onMount(() => {
    load();
    void loadUserLink();
  });
  // A new link changes the start folder and the activity.
  let seen: string | null = null;
  $effect(() => {
    const now = `${linked} ${startFolder()}`;
    if (seen !== null && seen !== now) load();
    seen = now;
  });

  /** Runs a change and takes over the answer; a failure is said once. */
  async function apply(change: Promise<Account | null>): Promise<boolean> {
    working = true;
    const next = await change;
    working = false;
    saveFailed = next === null;
    if (next) account = next;
    return next !== null;
  }

  function startRename(): void {
    name = account?.display_name ?? '';
    renaming = true;
  }

  async function rename(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (await apply(saveProfile({ display_name: name }))) renaming = false;
  }

  function activityText(a: AccountActivity): string {
    let text = has(`accAct.${a.action}`) ? msg(`accAct.${a.action}`) : a.action;
    if (a.count > 1) text += ` · ${fmt('accTimes', { count: a.count })}`;
    if (a.result !== 'success' && !a.action.endsWith('_failed')) text += ` (${t.accFailedMark})`;
    return text;
  }
  let changing = $state(false);
  let allActivity = $state(false);
  const activityShown = 5;

  function openPassword(): void {
    done = false;
    error = null;
    changing = true;
  }

  function closePassword(): void {
    if (busy) return;
    clear();
    changing = false;
  }

  let current = $state('');
  let next = $state('');
  let repeat = $state('');
  let busy = $state(false);
  let done = $state(false);
  let error = $state<{ text: string; field: ErrorField } | null>(null);
  let errorSeq = $state(0);
  let currentInput: HTMLInputElement | undefined = $state();
  let nextInput: HTMLInputElement | undefined = $state();

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy) return;
    done = false;
    let problem: { text: string; field: ErrorField } | null = null;
    if (current === '') problem = { text: t.errorRequired, field: 'current' };
    else if (passwordProblem(next)) problem = errorText(passwordProblem(next)!);
    else if (next !== repeat) problem = errorText('password_mismatch');
    if (problem) {
      clear();
      await fail(problem);
      return;
    }
    busy = true;
    const result = await changePassword(current, next);
    clear();
    busy = false;
    if (result.ok) {
      error = null;
      done = true;
      changing = false;
      return;
    }
    await fail(errorText(result.code, result.retryAfter));
  }

  function clear(): void {
    current = '';
    next = '';
    repeat = '';
  }

  async function fail(e: { text: string; field: ErrorField }): Promise<void> {
    error = e;
    errorSeq++;
    await tick();
    (e.field === 'password' ? nextInput : currentInput)?.focus();
  }
</script>

{#snippet startRow()}
  {#if account && filesAvailable()}
    <div class="acc-row">
      <label class="acc-key" for="account-start">{t.accStartFolder}</label>
      <span class="acc-value">{t.accStartFolderHelp}</span>
      <span class="acc-actions">
        <select id="account-start" value={folders.includes(account.start_folder) ? account.start_folder : ''} disabled={working} onchange={(e) => void apply(saveProfile({ start_folder: e.currentTarget.value }))}>
          {#each folders as f (f)}<option value={f}>{folderName(f)}</option>{/each}
        </select>
      </span>
    </div>
  {/if}
{/snippet}

<div data-testid="account">
  <PageHeader title={t.accountTitle} />
  <div class="grid">
    <section class="profile" data-testid="account-profile">
      <span class="avatar" aria-hidden="true">{title.slice(0, 1).toUpperCase()}</span>
      {#if renaming}
        <form class="rename" novalidate onsubmit={rename}>
          <FormField id="account-name" label={t.accNameLabel} help={t.accNameHelp} autocomplete="off" bind:value={name} disabled={working} />
          <div class="buttons">
            <button type="submit" class="primary" disabled={working}>{t.accSave}</button>
            <button type="button" onclick={() => (renaming = false)}>{t.accCancel}</button>
          </div>
        </form>
      {:else}
        <div class="who">
          <h2>{title}</h2>
          <p class="secondary">{account ? fmt('accProfileSince', { user, date: formatDateTime(account.created_at) ?? '' }) : fmt('accountSignedInAs', { user })}</p>
        </div>
        {#if account}<button type="button" onclick={startRename}>{t.accRename}</button>{/if}
      {/if}
    </section>
    {#if saveFailed}<div class="wide"><FormMessage tone="critical">{t.accSaveFailed}</FormMessage></div>{/if}

    <Card id="signin" title={t.accSignIn} icon="lock" wide={!account}>
      {#if done}<FormMessage tone="success" testid="account-done">{t.accountChanged}</FormMessage>{/if}
      <div class="acc-row">
        <span class="acc-key">{t.accPassword}</span>
        <span class="acc-value"></span>
        <span class="acc-actions"><button type="button" onclick={openPassword}>{t.accountPasswordHeading}</button></span>
      </div>
      <MfaCard onchange={load} />
      <div class="acc-row">
        <span class="acc-key">{t.accAdmin}</span>
        <span class="acc-value">{adminForSession() ? t.accAdminOnSession : adminIsOpen() ? fmt('accAdminOn', { min: adminMinutesLeft() }) : t.accAdminOff}</span>
        <span class="acc-actions"><button type="button" onclick={() => void (adminIsOpen() ? closeAdmin() : ensureAdmin())}>{adminIsOpen() ? t.adminMenuOff : t.adminMenuOn}</button></span>
      </div>
    </Card>

    {#if account}
      <Card id="browsers" title={t.accBrowsers} icon="network">
        <ul class="list" data-testid="account-sessions">
          {#each account.sessions as s (s.id)}
            <li class="acc-row">
              <span class="acc-key">{s.current ? t.accThisBrowser : s.client || t.accBrowser}</span>
              <span class="acc-value">{[s.current ? s.client : '', s.via ? msg(`accVia.${s.via}`) : '', fmt('accLastSeen', { time: formatDateTime(s.last_seen_at) ?? '' })].filter(Boolean).join(' · ')}</span>
              {#if !s.current}<span class="acc-actions"><button type="button" disabled={working} onclick={() => void apply(endSessions({ id: s.id }))}>{t.accEnd}</button></span>{/if}
            </li>
          {/each}
        </ul>
        {#if account.sessions.length > 1}
          <div class="end"><button type="button" disabled={working} onclick={() => void apply(endSessions({ others: true }))}>{t.accEndOthers}</button></div>
        {/if}
      </Card>

      {#if userLink()?.reason === ''}
        <HardwareUserCard>
          {@render startRow()}
          {#if linked}
            <div class="acc-row">
              <span class="acc-key">{t.skTitle}</span>
              <span class="acc-value">{t.sshKeysMoved}</span>
              <span class="acc-actions"><a href={NETWORK_SETTINGS_HASH}>{t.sshKeysOpen}</a></span>
            </div>
          {/if}
        </HardwareUserCard>
      {:else if filesAvailable()}
        <Card id="files" title={t.accFiles} icon="folder" wide>{@render startRow()}</Card>
      {/if}

      <Card id="activity" title={t.accActivity} icon="clock" wide={userLink()?.reason !== ''}>
        <ul class="list" data-testid="account-activity">
          {#each allActivity ? account.activity : account.activity.slice(0, activityShown) as a, i (i)}
            <li class="acc-row"><span class="acc-key">{formatDateTime(a.time)}</span><span class="acc-value">{activityText(a)}</span></li>
          {:else}
            <li class="secondary">{t.accActivityNone}</li>
          {/each}
        </ul>
        {#if account.activity.length > activityShown}
          <div class="end"><button type="button" aria-expanded={allActivity} onclick={() => (allActivity = !allActivity)}>{allActivity ? t.accActivityLess : t.accActivityMore}</button></div>
        {/if}
      </Card>
    {/if}
  </div>
</div>

{#if changing}
  <Dialog id="password-change" title={t.accountPasswordHeading} {busy} onclose={closePassword}>
        {#key errorSeq}
          {#if error}<FormMessage tone="critical" testid="form-error">{error.text}</FormMessage>{/if}
        {/key}
        <form class="form" novalidate onsubmit={submit}>
          <FormField
            id="account-current"
            type="password"
            label={t.currentPasswordLabel}
            autocomplete="current-password"
            bind:value={current}
            bind:input={currentInput}
            error={error?.field === 'current' ? error.text : null}
            disabled={busy}
          />
          <FormField
            id="account-new"
            type="password"
            label={t.newPasswordLabel}
            autocomplete="new-password"
            help={t.newPasswordHelp}
            bind:value={next}
            bind:input={nextInput}
            error={error?.field === 'password' ? error.text : null}
            disabled={busy}
          />
          <FormField id="account-repeat" type="password" label={t.newPasswordRepeatLabel} autocomplete="new-password" bind:value={repeat} disabled={busy} />
          <div class="end">
            <button type="button" disabled={busy} onclick={closePassword}>{t.accCancel}</button>
            <button type="submit" class="primary" disabled={busy}>{busy ? t.accountWorking : t.accountSubmit}</button>
          </div>
        </form>
  </Dialog>
{/if}

<style>
  /* Two equal columns; the cards of a row are equally high. */
  .grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-3);
  }

  .profile,
  .wide {
    grid-column: 1 / -1;
  }

  .profile {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    background: var(--color-surface);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-card);
  }

  .avatar {
    display: grid;
    flex: none;
    place-items: center;
    width: 3rem;
    height: 3rem;
    font-weight: var(--weight-bold);
    color: var(--color-page);
    background: var(--color-logo-ink);
    border-radius: var(--radius-full);
  }

  .who,
  .rename {
    flex: 1 1 12rem;
    min-width: 0;
  }

  .profile > button {
    margin-inline-start: auto;
  }

  .rename {
    display: grid;
    gap: var(--space-2);
    max-width: 28rem;
  }

  .buttons {
    display: flex;
    gap: var(--space-2);
  }

  .secondary {
    color: var(--color-text-secondary);
  }

  .list {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  /* One row of every card: name, value, actions. Also used by the parts of
     the cards that are components of their own. */
  .grid :global(.acc-row) {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1) var(--space-3);
    min-height: var(--target-min);
    padding: var(--space-1) 0;
    font-size: var(--text-sm);
    border-top: 1px solid var(--color-border);
  }

  .grid :global(.acc-key) {
    flex: 0 0 7.5rem;
    font-weight: var(--weight-medium);
  }

  .grid :global(.acc-value) {
    flex: 1 1 5rem;
    min-width: 0;
    overflow-wrap: anywhere;
    color: var(--color-text-secondary);
  }

  .grid :global(.acc-actions) {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-inline-start: auto;
  }

  .grid :global(.acc-actions button) {
    white-space: nowrap;
  }

  select {
    min-height: 2rem;
    padding: 0 var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-full);
  }

  .end {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
    padding-top: var(--space-2);
  }

  @media (max-width: 59.999rem) {
    .grid {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  /* Phone: 44 CSS px and 1rem text, so that iOS does not zoom the page on focus. */
  @media (max-width: 39.999rem) {
    select {
      min-height: var(--target-touch);
      font-size: 1rem;
    }
  }
</style>
