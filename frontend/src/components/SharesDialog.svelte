<script lang="ts">
  import { onMount } from 'svelte';
  import { ensureAdmin } from '../lib/admin.svelte';
  import { fmt, t } from '../lib/i18n';
  import { changeShare, fetchShares, installShareTool, shareErrorText, type Share, type ShareChange, type ShareKind } from '../lib/shares';
  import Dialog from './Dialog.svelte';
  import FormMessage from './FormMessage.svelte';

  // Network shares (ADR 0020): connected shares of other machines, and the
  // form that connects one. The password is sent once and not kept here.
  interface Props {
    onclose: () => void;
    /** Shows a share in the active pane. */
    onopen: (name: string) => void;
  }
  let { onclose, onopen }: Props = $props();

  let list = $state<Share[] | null>(null);
  let loaded = $state(false);
  let busy = $state(false);
  let error = $state<string | null>(null);
  let toolMissing = $state<ShareKind | null>(null);
  let removing = $state<string | null>(null);
  let adding = $state(false);
  let kind = $state<ShareKind>('smb');
  let name = $state('');
  let host = $state('');
  let share = $state('');
  let user = $state('');
  let password = $state('');

  async function load(): Promise<void> {
    list = await fetchShares();
    loaded = true;
  }
  onMount(load);

  const stateText = (s: Share) => (!s.mounted ? t.sharesOff : s.reachable ? t.sharesOn : t.sharesSilent);

  async function run(c: ShareChange): Promise<boolean> {
    error = null;
    toolMissing = null;
    if (!(await ensureAdmin())) return false;
    busy = true;
    const r = await changeShare(c);
    busy = false;
    removing = null;
    if (!r.ok) {
      error = shareErrorText(r.code, r.retryAfter);
      if (r.code === 'share_tool_missing' && c.action === 'add') toolMissing = c.kind;
    }
    await load();
    return r.ok;
  }

  async function add(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    const ok = await run({ action: 'add', name: name.trim(), kind, host: host.trim(), share: share.trim(), user: kind === 'smb' ? user.trim() : '', password: kind === 'smb' && user.trim() !== '' ? password : '' });
    if (!ok) return;
    name = host = share = user = password = '';
    adding = false;
  }

  async function install(): Promise<void> {
    const wanted = toolMissing;
    if (!wanted || !(await ensureAdmin())) return;
    busy = true;
    error = null;
    const ok = await installShareTool(wanted);
    busy = false;
    if (ok) toolMissing = null;
    else error = t.sharesInstallFailed;
  }
</script>

<Dialog id="files-shares" title={t.sharesTitle} {busy} {onclose} wide>
  {#if loaded && list === null}
    <p data-testid="shares-unavailable">{t['sharesErr.shares_unavailable']}</p>
  {:else if list}
    {#if list.length === 0}<p class="secondary">{t.sharesNone}</p>{/if}
    <ul data-testid="shares-list">
      {#each list as s (s.id)}
        <li>
          <div class="what">
            <strong>{s.name}</strong>
            <span class="secondary">{s.kind === 'smb' ? `//${s.host}/${s.share}` : `${s.host}:${s.share}`}</span>
            <span role="status">{stateText(s)}</span>
          </div>
          <div class="actions">
            {#if removing === s.id}
              <span>{fmt('sharesRemoveAsk', { name: s.name })}</span>
              <button type="button" disabled={busy} onclick={() => void run({ action: 'remove', id: s.id })}>{t.sharesRemove}</button>
              <button type="button" onclick={() => (removing = null)}>{t.filesDlgCancel}</button>
            {:else}
              {#if s.mounted && s.reachable}<button type="button" onclick={() => onopen(s.name)}>{t.sharesOpen}</button>{/if}
              {#if s.mounted}
                <button type="button" disabled={busy} onclick={() => void run({ action: 'unmount', id: s.id })}>{t.sharesDisconnect}</button>
              {:else}
                <button type="button" disabled={busy} onclick={() => void run({ action: 'mount', id: s.id })}>{t.sharesConnect}</button>
              {/if}
              <button type="button" disabled={busy} onclick={() => (removing = s.id)}>{t.sharesRemove}</button>
            {/if}
          </div>
        </li>
      {/each}
    </ul>

    {#if adding}
      <form onsubmit={add} autocomplete="off">
        <label>
          <span>{t.sharesKind}</span>
          <select bind:value={kind} data-testid="share-kind">
            <option value="smb">{t.sharesKindSmb}</option>
            <option value="nfs">{t.sharesKindNfs}</option>
          </select>
        </label>
        <label><span>{t.sharesName}</span><input type="text" bind:value={name} maxlength="31" required pattern="[a-z][a-z0-9\-]*" spellcheck="false" autocapitalize="off" data-testid="share-name" /></label>
        <label><span>{t.sharesHost}</span><input type="text" bind:value={host} maxlength="253" required spellcheck="false" autocapitalize="off" data-testid="share-host" /></label>
        <label><span>{kind === 'smb' ? t.sharesShare : t.sharesPath}</span><input type="text" bind:value={share} maxlength="1024" required spellcheck="false" autocapitalize="off" data-testid="share-share" /></label>
        {#if kind === 'smb'}
          <label><span>{t.sharesUser}</span><input type="text" bind:value={user} maxlength="64" spellcheck="false" autocapitalize="off" autocomplete="off" data-testid="share-user" /></label>
          <label><span>{t.sharesPassword}</span><input type="password" bind:value={password} maxlength="128" autocomplete="new-password" required={user.trim() !== ''} data-testid="share-password" /></label>
        {/if}
        <div class="actions">
          <button type="button" onclick={() => { adding = false; password = ''; }}>{t.filesDlgCancel}</button>
          <button type="submit" disabled={busy}>{t.sharesConnect}</button>
        </div>
      </form>
    {:else}
      <div class="actions"><button type="button" data-testid="share-new" onclick={() => (adding = true)}>{t.sharesAdd}</button></div>
    {/if}
  {/if}
  {#if busy}<p role="status">{t.sharesWorking}</p>{/if}
  {#if error}<FormMessage tone="critical"><p>{error}</p></FormMessage>{/if}
  {#if toolMissing}<div class="actions"><button type="button" disabled={busy} onclick={() => void install()}>{t.sharesInstall}</button></div>{/if}
  <div class="actions"><button type="button" onclick={onclose}>{t.actClose}</button></div>
</Dialog>

<style>
  ul {
    list-style: none;
    padding: 0;
    margin: 0;
  }
  li {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: var(--space-2);
    padding: var(--space-2) 0;
    border-bottom: 1px solid var(--color-border);
  }
  .what {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  form,
  label {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }
  form {
    gap: var(--space-2);
    margin-top: var(--space-2);
  }
  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    align-items: center;
    gap: var(--space-2);
    margin-top: var(--space-2);
  }
</style>
