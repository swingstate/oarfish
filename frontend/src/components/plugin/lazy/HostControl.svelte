<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import ActionRow from '../../ActionRow.svelte';
  import Badge from '../../Badge.svelte';
  import Notice from '../../Notice.svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { fmt, has, t } from '../../../lib/i18n';
  import {
    fetchControl,
    fetchHostObject,
    pluginErrorKey,
    pluginName,
    sendControl,
    type ControlAction,
    type ControlState,
    type PluginEntry,
  } from '../../../lib/plugins.svelte';

  // The core's own sign-in and control beside a plugin's section (ADR 0016 T2,
  // T3). The core offers the buttons, asks in its own dialog and shows the
  // sign-in address; the plugin takes no part and never gets the address. The
  // address stays in this view: it is asked for while the view is open and
  // dropped with it.
  interface Props {
    plugin: PluginEntry;
    onchanged: () => void;
    /** The time between two questions while a sign-in is open, and their number. */
    pollMs?: number;
    maxPolls?: number;
    /** Lines without the explaining sentence: the dialog of each action says what it does. */
    compact?: boolean;
  }
  let { plugin, onchanged, pollMs = 5000, maxPolls = 60, compact = false }: Props = $props();

  let control = $state<ControlState | null>(null);
  let asking = $state<ControlAction | null>(null);
  let version = $state<string | null>(null);
  let busy = $state(false);
  let login = $state<'open' | 'expired' | null>(null);
  let leaving = $state(false);
  let copied = $state(false);
  let error = $state<string | null>(null);
  // What the last action did, and the line it belongs to.
  let done = $state<{ row: string; text: string } | null>(null);
  const name = $derived(pluginName(plugin));
  const address = $derived(login === 'open' ? (control?.login_url ?? null) : null);

  let timer: ReturnType<typeof setTimeout> | undefined;
  let alive = true;
  let polls = 0;
  onDestroy(() => {
    alive = false;
    clearTimeout(timer);
  });

  const buttonKeys: Record<ControlAction, string> = { login_start: 'ctlLogin', up: 'ctlUp', down: 'ctlDown', logout: 'ctlLogout' };
  // The line of the list each button stands in.
  const rowKeys: Record<ControlAction, [string, string]> = {
    login_start: ['ctlAccount', 'ctlLoginHint'],
    up: ['ctlLink', 'ctlUpHint'],
    down: ['ctlLink', 'ctlDownHint'],
    logout: ['ctlAccount', 'ctlLogoutHint'],
  };
  const titleKeys: Record<ControlAction, string> = {
    login_start: 'ctlLoginTitle',
    up: 'ctlUpTitle',
    down: 'ctlDownTitle',
    logout: 'ctlLogoutTitle',
  };
  // What each dialog says. The fixed settings are named only where Oarfish sets
  // them: not for a Tailscale it did not set up.
  const texts = $derived.by((): string[] => {
    const managed = control?.object_state === 'managed';
    switch (asking) {
      case 'login_start':
        return ['ctlLoginJoin', 'ctlSettings'];
      case 'up':
        return ['ctlUpText', managed ? 'ctlSettings' : 'ctlUpKeeps'];
      case 'down':
        return ['ctlDownText'];
      case 'logout':
        return ['ctlLogoutText', 'ctlListed'];
      default:
        return [];
    }
  });

  const errorText = (code: string): string => (has('hostErr.' + code) ? fmt('hostErr.' + code, { object: name }) : t[pluginErrorKey(code)]);

  async function load(): Promise<void> {
    const r = await fetchControl(plugin.id);
    if (alive) control = r.ok ? r.value : null;
  }

  onMount(() => void load());

  async function open(action: ControlAction): Promise<void> {
    error = null;
    done = null;
    version = null;
    asking = action;
    if (action !== 'login_start') return;
    const r = await fetchHostObject(plugin.id);
    if (alive && r.ok) version = r.value.version ?? null;
  }

  function cancelLogin(): void {
    clearTimeout(timer);
    login = null;
    leaving = false;
  }

  function schedule(): void {
    clearTimeout(timer);
    timer = setTimeout(() => void poll(), pollMs);
  }

  // One question about the open sign-in. Nothing is asked while the tab is
  // hidden; the person signs in in another one.
  async function poll(): Promise<void> {
    if (document.visibilityState === 'hidden') return schedule();
    polls += 1;
    const r = await fetchControl(plugin.id);
    if (!alive || login !== 'open') return;
    if (r.ok && r.value.code === 'success') {
      // An answer without the address keeps the one already shown.
      const url = r.value.login_url ?? (r.value.state === 'NeedsLogin' ? control?.login_url : undefined);
      control = { ...r.value, login_url: url };
      if (r.value.connected) return finishLogin({ row: 'ctlLink', text: t.ctlConnected });
      if (r.value.state === 'NeedsMachineAuth') return finishLogin(null);
    }
    if (polls >= maxPolls) {
      login = 'expired';
      leaving = false;
      return;
    }
    schedule();
  }

  function finishLogin(message: { row: string; text: string } | null): void {
    cancelLogin();
    done = message;
    onchanged();
  }

  async function run(action: ControlAction): Promise<void> {
    busy = true;
    error = null;
    const r = await withAdmin(
      () => sendControl(plugin.id, action),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    asking = null;
    if (r === null || !alive) return; // the person cancelled the password dialog: nothing was sent
    cancelLogin();
    if (!r.ok) {
      error = errorText(r.code);
      return load();
    }
    if (action === 'login_start') {
      login = 'open';
      polls = 0;
      await load();
      if (alive && login === 'open') schedule();
      return;
    }
    await load();
    const text = action === 'up' ? (control?.connected ? t.ctlConnected : t.ctlConnecting) : action === 'down' ? t.ctlDisconnected : t.ctlLoggedOut;
    done = { row: rowKeys[action][0], text };
    onchanged();
  }

  async function copy(value: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(value);
      copied = true;
    } catch {
      copied = false;
    }
  }
  let auth = $state<ReturnType<typeof AdminField>>();
</script>

{#if login === 'open'}
  <div class="login">
    <div role="status"><Badge tone="information">{t.ctlLoginOpen}</Badge></div>
    {#if address}
      <p>{t.ctlLoginText}</p>
      <code class="num">{address}</code>
      <div class="buttons">
        <!-- Opens through the dialog "Sie verlassen Oarfish" (contract 4.4, ADR 0016 T3). -->
        <button type="button" class="primary" onclick={() => (leaving = true)} data-testid="ctl-link">{t.ctlLoginOpenPage}</button>
        <button type="button" onclick={() => void copy(address)} aria-label="{t.plgCopy}: {t.ctlLoginLink}">{copied ? t.plgCopied : t.plgCopy}</button>
        <button type="button" onclick={cancelLogin} data-testid="ctl-cancel">{t.plgCancel}</button>
      </div>
      <p class="secondary">{fmt('ctlLoginHost', { host: new URL(address).host })}</p>
    {:else}
      <p>{t.ctlLoginWaiting}</p>
      <div class="buttons">
        <button type="button" onclick={cancelLogin} data-testid="ctl-cancel">{t.plgCancel}</button>
      </div>
    {/if}
  </div>
{:else}
  {#if login === 'expired'}
    <p role="status">{t.ctlExpired}</p>
  {/if}
  {#if control?.actions.length}
    {#each control.actions as action (action)}
      <ActionRow title={fmt(rowKeys[action][0])} text={compact ? undefined : fmt(rowKeys[action][1])} status={done?.row === rowKeys[action][0] ? done.text : null}>
        <button type="button" class:primary={action === 'login_start' || action === 'up'} disabled={busy} onclick={() => void open(action)} data-testid="ctl-{action}">{fmt(buttonKeys[action])}</button>
      </ActionRow>
    {/each}
  {/if}
{/if}
{#if error}
  <Notice tone="critical" role="alert"><p>{error}</p></Notice>
{/if}
<!-- No line carries it (the actions changed): on its own, so it is not lost. -->
{#if done && (login === 'open' || !control?.actions.some((a) => rowKeys[a][0] === done?.row))}
  <p role="status">{done.text}</p>
{/if}

{#if asking}
  {@const action = asking}
  <Dialog id="ctl-{plugin.id}" title={fmt(titleKeys[action], { object: name })} {busy} onclose={() => (asking = null)}>
    {#each texts as key (key)}
      <p>{fmt(key, { object: name })}</p>
    {/each}
    {#if version}
      <p class="secondary">{fmt('ctlInstalled', { object: name, version })}</p>
    {/if}
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void run(action)} data-testid="ctl-confirm">{fmt(buttonKeys[action] + 'Confirm')}</button>
      <button type="button" disabled={busy} onclick={() => (asking = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if leaving && address}
  <Dialog id="ctl-leave-{plugin.id}" title={t.plgLeaveTitle} onclose={() => (leaving = false)}>
    <p>{fmt('ctlLeaveText', { object: name })}</p>
    <p><code class="address">{address}</code></p>
    <p class="secondary">{t.plgLeaveHint}</p>
    <div class="buttons">
      <a class="button primary" href={address} target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer" onclick={() => (leaving = false)}>{t.plgLeaveOpen}</a>
      <button type="button" onclick={() => (leaving = false)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
  }

  .login {
    display: grid;
    gap: var(--space-2);
    justify-items: start;
  }

  code {
    overflow-wrap: anywhere;
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
