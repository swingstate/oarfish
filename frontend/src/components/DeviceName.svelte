<script lang="ts">
  import { tick } from 'svelte';
  import { withAdmin } from '../lib/admin.svelte';
  import { hostnameTyped, hostnameValid, localUrl, openedUnderAnotherName } from '../lib/hostname';
  import { fmt, t } from '../lib/i18n';
  import { showToast } from '../lib/toast.svelte';
  import { confirmChange, lanUrl, setHostname, type HostnameView, type SettingsView } from '../lib/settings';
  import { settingsErrorText } from '../lib/settingsErrors';
  import type { Tone } from '../lib/ui';
  import Dialog from './Dialog.svelte';
  import FormField from './FormField.svelte';
  import FormMessage from './FormMessage.svelte';

  // The device name and its change (ONB2, ADR 0012 A7), on the first start and
  // on Netzwerk. The service keeps the 3 minutes; this only counts them
  // down and asks for the state when they are over.
  interface Props {
    view: SettingsView & { hostname: HostnameView };
    /** A new state after a change. */
    onview: (v: SettingsView) => void;
    /** The state must be read again. */
    onreload: () => void;
  }
  let { view, onview, onreload }: Props = $props();

  const name = $derived(view.hostname.name);
  const pending = $derived(view.pending?.kind === 'hostname' ? view.pending : null);
  // The old name is refused from now on, so nothing can be confirmed here.
  const moved = $derived(pending !== null && openedUnderAnotherName(name));
  const urls = $derived([...(view.hostname.local && view.lan === 'on' ? [localUrl(name)] : []), ...view.addresses.map(lanUrl)]);

  let open = $state(false);
  let typed = $state('');
  let fieldError = $state<string | null>(null);
  let busy = $state(false);
  let error = $state<{ text: string; seq: number } | null>(null);
  let message = $state<{ text: string; tone: Tone; seq: number } | null>(null);
  let seq = 0;
  let input: HTMLInputElement | undefined = $state();
  let heading: HTMLElement | undefined = $state();
  let opener: HTMLButtonElement | undefined = $state();

  const wanted = $derived(hostnameTyped(typed));

  let seconds = $state(0);
  // The time is over. The certificate changes with the name, so the open page
  // may not reach the service again before the browser has accepted it.
  let over = $state(false);
  $effect(() => {
    if (!pending) return;
    const deadline = Date.now() + pending.remaining_seconds * 1000;
    const count = () => {
      // Not read back from the state: the effect would then start over each second.
      const left = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
      seconds = left;
      over = left === 0;
      return left;
    };
    count();
    const ticker = setInterval(() => {
      if (count() > 0) return;
      clearInterval(ticker);
      onreload();
    }, 1000);
    return () => clearInterval(ticker);
  });

  function ask(): void {
    typed = '';
    fieldError = null;
    error = null;
    message = null;
    open = true;
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy) return;
    fieldError = !hostnameValid(wanted) ? t.hnInvalid : wanted === name ? t.hnSame : null;
    if (fieldError) {
      input?.focus();
      return;
    }
    busy = true;
    error = null;
    const r = await withAdmin(() => setHostname(wanted), (x) => !x.ok && x.code === 'admin_required');
    busy = false;
    if (r === null) return;
    if (!r.ok) {
      error = { text: r.code === 'already_in_state' ? t.hnSame : settingsErrorText(r.code), seq: ++seq };
      return;
    }
    open = false;
    onview(r.view);
    await tick();
    heading?.focus();
  }

  async function keep(): Promise<void> {
    if (busy) return;
    busy = true;
    message = null;
    const r = await withAdmin(() => confirmChange(), (x) => !x.ok && x.code === 'admin_required');
    busy = false;
    if (r === null) return;
    if (r.ok) {
      showToast(t.hnConfirmed, 'device-name-message');
      onview(r.view);
      await tick();
      opener?.focus();
      return;
    }
    message = { text: settingsErrorText(r.code), tone: 'critical', seq: ++seq };
    if (r.code !== 'network') onreload();
  }
</script>

<div class="device-name" data-testid="device-name">
  <div class="row">
    <span class="key">{t.hnLabel}</span>
    <span class="value" data-testid="device-name-value">{name || t.unknownValue}</span>
    {#if view.hostname.reason === '' && !pending}
      <button type="button" bind:this={opener} aria-label={t.hnDialogTitle} disabled={view.pending !== null} onclick={ask}>{t.hnChange}</button>
    {/if}
  </div>
  {#if view.hostname.reason !== '' && !pending}
    <p class="hint" data-testid="device-name-reason">{t[`hnReason_${view.hostname.reason}`]}</p>
  {/if}

  {#if pending}
    <div class="waiting" data-testid="device-name-pending">
      <h3 tabindex="-1" bind:this={heading}>{over ? t.hnOverHeading : fmt('hnPendingHeading', { name })}</h3>
      {#if over}
        <p role="status" data-testid="device-name-over">{t.hnOver}</p>
        <div><button type="button" class="primary" onclick={() => window.location.reload()}>{t.hnReload}</button></div>
      {:else}
        <p data-testid="device-name-countdown">{fmt('hnPendingSeconds', { seconds })}</p>
        {#if moved}
          <p>{t.hnConfirmElsewhere}</p>
          <ul data-testid="device-name-links">
            {#each urls as url (url)}<li><a href="{url}/#/network/settings">{url}</a></li>{/each}
          </ul>
        {:else}
          <div><button type="button" class="primary" disabled={busy} onclick={() => void keep()}>{t.hnConfirm}</button></div>
        {/if}
      {/if}
    </div>
  {/if}

  {#if message}
    {#key message.seq}<FormMessage tone={message.tone} testid="device-name-message"><p>{message.text}</p></FormMessage>{/key}
  {/if}
</div>

<Dialog id="device-name" title={t.hnDialogTitle} {open} {busy} onclose={() => (open = false)} returnFocus={opener}>
  <form novalidate onsubmit={(e) => void submit(e)}>
    <FormField id="device-name-input" label={t.hnField} help={t.hnRule} autocomplete="off" bind:value={typed} bind:input error={fieldError} disabled={busy} />
    <ul class="facts" data-testid="device-name-facts">
      {#if view.lan === 'on'}
        {#if view.hostname.local && hostnameValid(wanted)}<li>{fmt('hnNewAddress', { url: localUrl(wanted) })}</li>{/if}
        {#if view.addresses.length > 0}<li>{fmt('hnAddressesStay', { addresses: view.addresses.map(lanUrl).join(', ') })}</li>{/if}
        <li>{t.hnCertificate}</li>
      {/if}
      {#if view.hostname.tailscale}<li>{t.hnTailscale}</li>{/if}
      <li>{t.hnConfirmHint}</li>
    </ul>
    {#if error}
      {#key error.seq}<p class="error" role="alert" data-testid="device-name-error">{error.text}</p>{/key}
    {/if}
    <div class="buttons">
      <button type="button" disabled={busy} onclick={() => (open = false)}>{t.setCancel}</button>
      <button type="submit" class="primary" disabled={busy}>{busy ? t.hnWorking : t.hnSubmit}</button>
    </div>
  </form>
</Dialog>

<style>
  .device-name,
  .waiting,
  form {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1) var(--space-4);
    padding-bottom: var(--space-2);
    font-size: var(--text-sm);
    border-bottom: 1px solid var(--color-border);
  }

  .key {
    flex: 0 0 8.75rem;
    color: var(--color-text-secondary);
  }

  .value {
    flex: 1 1 8rem;
    min-width: 0;
    font-weight: var(--weight-medium);
    overflow-wrap: anywhere;
  }

  .waiting {
    padding: var(--space-3) var(--space-4);
    font-size: var(--text-sm);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  h3 {
    font-size: var(--text-md);
    overflow-wrap: anywhere;
  }

  form {
    gap: var(--space-3);
  }

  .facts {
    display: grid;
    gap: var(--space-1);
    margin: 0;
    padding-inline-start: var(--space-5);
    list-style: disc;
    font-size: var(--text-sm);
  }

  li {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .hint {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .buttons button {
    flex: 1 1 9rem;
  }

  .error {
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
    font-weight: var(--weight-medium);
  }
</style>
