<script lang="ts">
  import { ensureAdmin } from '../../lib/admin.svelte';
  import { t } from '../../lib/i18n';
  import { changeShare, installShareTool, shareErrorText, type ShareKind } from '../../lib/shares';
  import Dialog from '../Dialog.svelte';
  import FormMessage from '../FormMessage.svelte';

  // The form that connects a share of another machine (ADR 0020). The password
  // is sent once and not kept here.
  interface Props {
    onclose: () => void;
    /** A share was connected. */
    onadded: () => void;
  }
  let { onclose, onadded }: Props = $props();

  let busy = $state(false);
  let error = $state<string | null>(null);
  let toolMissing = $state<ShareKind | null>(null);
  let kind = $state<ShareKind>('smb');
  let name = $state('');
  let host = $state('');
  let share = $state('');
  let user = $state('');
  let password = $state('');

  async function add(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    error = null;
    toolMissing = null;
    if (busy || !(await ensureAdmin())) return;
    busy = true;
    const guest = kind !== 'smb' || user.trim() === '';
    const r = await changeShare({ action: 'add', name: name.trim(), kind, host: host.trim(), share: share.trim(), user: guest ? '' : user.trim(), password: guest ? '' : password });
    busy = false;
    if (r.ok) return onadded();
    error = shareErrorText(r.code, r.retryAfter);
    if (r.code === 'share_tool_missing') toolMissing = kind;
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

<Dialog id="files-share" title={t.sharesAdd} {busy} {onclose}>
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
    {#if busy}<p role="status">{t.sharesWorking}</p>{/if}
    {#if error}<FormMessage tone="critical"><p>{error}</p></FormMessage>{/if}
    <div class="actions">
      {#if toolMissing}<button type="button" disabled={busy} onclick={() => void install()}>{t.sharesInstall}</button>{/if}
      <button type="button" disabled={busy} onclick={onclose}>{t.filesDlgCancel}</button>
      <button type="submit" class="primary" disabled={busy}>{t.sharesConnect}</button>
    </div>
  </form>
</Dialog>

<style>
  form,
  label {
    display: grid;
    gap: var(--space-1);
  }

  form {
    gap: var(--space-3);
  }

  label {
    font-size: var(--text-sm);
  }

  input[type='password'] {
    min-height: 2.25rem;
    padding: var(--space-1) var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  p {
    margin: 0;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  /* Phone: 44 CSS px and 1rem text, so that iOS does not zoom the page on focus. */
  @media (max-width: 39.999rem) {
    input[type='password'] {
      min-height: var(--target-touch);
      font-size: 1rem;
    }
  }
</style>
