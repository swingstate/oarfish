<script lang="ts">
  import { onMount } from 'svelte';
  import { withAdmin } from '../lib/admin.svelte';
  import { adminIsOpen } from '../lib/adminState.svelte';
  import { t } from '../lib/i18n';
  import { ssh, sshErrorText, sshReason, type SshChange, type SshState } from '../lib/ssh';
  import Badge from './Badge.svelte';
  import Card from './Card.svelte';
  import Dialog from './Dialog.svelte';
  import FormMessage from './FormMessage.svelte';

  // SSH access (ORB-NET-010, -011; ADR 0028 W7): on and off, and sign-in with a
  // password. Everything runs in the administration mode. What opens a door asks
  // for the password again; it is only in its input element and in the one
  // request. While the server is being installed the state is asked again.
  interface Props {
    /** Called after the state was read or changed. */
    onchange?: () => void;
  }
  let { onchange }: Props = $props();

  type Ask = 'on' | 'off' | 'passwordOn' | 'passwordOff';

  let reason = $state<string | null>(null);
  let info = $state<SshState | null>(null);
  let busy = $state(false);
  let error = $state<string | null>(null);
  let asking = $state<Ask | null>(null);
  let allowPassword = $state(false);
  let hasPassword = $state(false);
  let password: HTMLInputElement | undefined = $state();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let alive = true;

  const on = $derived(!!info && (info.running || info.boot));
  // What opens a door needs the password of the administrator again.
  const needsPassword = $derived(asking === 'on' || asking === 'passwordOn');

  async function run(c: SshChange): Promise<string | null> {
    busy = true;
    const r = await withAdmin(() => ssh(c), (x) => !x.ok && x.code === 'admin_required');
    busy = false;
    if (!alive || r === null) return '';
    if (!r.ok) return sshErrorText(r.code, r.retryAfter);
    const failed = r.value.failed || (info?.failed ?? '');
    info = { ...r.value, failed: c.action === 'state' ? failed : '' };
    wait();
    if (!info.installing) onchange?.();
    return null;
  }

  function wait(): void {
    clearTimeout(timer);
    // Only while the mode is open: the question must not open a dialog by itself.
    if (info?.installing) timer = setTimeout(() => adminIsOpen() && void show(), 5000);
  }

  async function show(): Promise<void> {
    error = await run({ action: 'state' });
  }

  onMount(() => {
    void sshReason().then((r) => {
      if (alive) reason = r;
    });
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  });

  // Read without a click while the mode is open anyway.
  let asked = false;
  $effect(() => {
    if (asked || reason !== '' || !adminIsOpen()) return;
    asked = true;
    void show();
  });

  function ask(what: Ask): void {
    error = null;
    allowPassword = false;
    hasPassword = false;
    asking = what;
  }

  function close(): void {
    if (!busy) asking = null;
  }

  function change(secret: string): SshChange {
    if (asking === 'off') return { action: 'disable' };
    if (asking === 'passwordOn') return { action: 'password_login', password_login: 'on', password: secret };
    if (asking === 'passwordOff') return { action: 'password_login', password_login: 'off', password: '' };
    if (info?.installed) return { action: 'enable', password: secret };
    return { action: 'install', password_login: allowPassword ? 'on' : 'off', password: secret };
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || !asking || (needsPassword && !hasPassword)) return;
    const c = change(password?.value ?? '');
    if (password) password.value = '';
    hasPassword = false;
    const failed = await run(c);
    asking = null;
    error = failed || null;
  }

  const title = $derived(
    asking === 'off' ? t.sshOffTitle : asking === 'passwordOn' ? t.sshPasswordOnTitle : asking === 'passwordOff' ? t.sshPasswordOffTitle : t.sshOnTitle,
  );
</script>

<Card id="ssh-access" title={t.sshTitle} icon="lock" data-testid="ssh-card">
  {#if reason === null}
    <p class="secondary">{t.setLoading}</p>
  {:else if reason !== ''}
    <p class="secondary" data-testid="ssh-unavailable">{reason === 'needs_component_set' ? t.sshNeedsUpdate : t.sshUnavailable}</p>
  {:else if !info}
    <div class="line">
      <span class="secondary">{t.sshIntro}</span>
      <button type="button" disabled={busy} onclick={() => void show()}>{t.sshShow}</button>
    </div>
  {:else if info.installing}
    <p role="status" data-testid="ssh-installing">{t.sshInstalling}</p>
    <div><button type="button" disabled={busy} onclick={() => void show()}>{t.sshAgain}</button></div>
  {:else}
    <div class="line row">
      <span class="key">{t.sshState}</span>
      <Badge tone={on ? 'success' : 'neutral'}>{on ? t.setOn : t.setOff}</Badge>
      <button type="button" disabled={busy} onclick={() => ask(on ? 'off' : 'on')}>{on ? t.sshSwitchOff : t.sshSwitchOn}</button>
    </div>
    {#if info.installed}
      <div class="line row">
        <span class="key">{t.sshPasswordLogin}</span>
        {#if info.password === 'unknown'}
          <Badge tone="warning">{t.sshUnknown}</Badge>
        {:else}
          <Badge tone={info.password === 'on' ? 'warning' : 'neutral'}>{info.password === 'on' ? t.sshAllowed : t.sshNotAllowed}</Badge>
          {#if info.password === 'on'}
            <button type="button" disabled={busy || !info.key} onclick={() => ask('passwordOff')}>{t.sshForbid}</button>
          {:else}
            <button type="button" disabled={busy} onclick={() => ask('passwordOn')}>{t.sshAllow}</button>
          {/if}
        {/if}
      </div>
      {#if info.password === 'on' && !info.key}<p class="secondary" data-testid="ssh-needs-key">{t.sshNeedsKey}</p>{/if}
      {#if on && info.password === 'off' && !info.key}<FormMessage tone="warning" testid="ssh-nobody">{t.sshNobody}</FormMessage>{/if}
    {/if}
    {#if info.failed}<FormMessage tone="critical" testid="ssh-failed">{sshErrorText(info.failed)}</FormMessage>{/if}
  {/if}
  {#if error}<FormMessage tone="critical" testid="ssh-error">{error}</FormMessage>{/if}
</Card>

{#if asking && info}
  <Dialog id="ssh-change" {title} {busy} onclose={close}>
    <form novalidate onsubmit={submit} autocomplete="off">
      {#if asking === 'off'}
        <p>{t.sshOffText}</p>
      {:else if asking === 'passwordOff'}
        <p>{t.sshPasswordOffText}</p>
      {:else if asking === 'passwordOn'}
        <p>{t.sshPasswordWarning}</p>
      {:else}
        <p>{info.installed ? t.sshOnText : t.sshInstallText}</p>
        {#if !info.installed}
          <label class="check"><input type="checkbox" bind:checked={allowPassword} disabled={busy} />{t.sshAllowPassword}</label>
          {#if allowPassword}<p>{t.sshPasswordWarning}</p>{:else if !info.key}<p>{t.sshAddKeyNext}</p>{/if}
        {/if}
      {/if}
      {#if needsPassword}
        <label for="ssh-admin-password">{t.adminPasswordLabel}</label>
        <input id="ssh-admin-password" type="password" autocomplete="current-password" bind:this={password} oninput={() => (hasPassword = !!password?.value)} disabled={busy} />
      {/if}
      <div class="end">
        <button type="button" onclick={close} disabled={busy}>{t.accCancel}</button>
        <button type="submit" class="primary" disabled={busy || (needsPassword && !hasPassword)}>{busy ? t.huWorking : asking === 'off' ? t.sshSwitchOff : asking === 'on' ? t.sshSwitchOn : asking === 'passwordOn' ? t.sshAllow : t.sshForbid}</button>
      </div>
    </form>
  </Dialog>
{/if}

<style>
  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .row {
    padding: var(--space-2) 0;
    font-size: var(--text-sm);
    border-bottom: 1px solid var(--color-border);
  }

  .key {
    flex: 1;
  }

  .secondary {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  form {
    display: grid;
    gap: var(--space-2);
  }

  .check {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  label {
    font-weight: var(--weight-medium);
  }

  input[type='password'] {
    width: 100%;
    padding: var(--space-2) var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  .end {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
    padding-top: var(--space-2);
  }

  button {
    flex: none;
    white-space: nowrap;
  }
</style>
