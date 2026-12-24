<script lang="ts">
  import { onMount, tick } from 'svelte';
  import ConfirmDialog from '../components/ConfirmDialog.svelte';
  import { t } from '../lib/i18n';
  import { overLoopback } from '../lib/reach';
  import { withAdmin } from '../lib/admin.svelte';
  import { fetchPower, powerAccepted, requestPower, type PowerAction, type PowerFailure, type WaitingItem } from '../lib/power';
  import { powerErrorText, waitingText } from '../lib/powerErrors';

  // ADR 0011 B4, B6; ADR 0014 S3, S8; docs/UI.md, "Restart and shutdown". The
  // two buttons stand in the user menu. The component reads GET /api/v1/power once on opening (for the broker's socket) and
  // once each time the dialog opens (for the waiting actions). The dialog is the
  // shared ConfirmDialog: the focus goes back to the button that opened it;
  // Escape and "Abbrechen" close it while no request runs. The click on the
  // confirm button is the one click of the action; it needs the administration
  // mode, and when that is not open the password dialog of the mode opens once
  // and the action goes on (lib/admin.svelte.ts). The page never sees a password.

  /** In the user menu the two buttons are menu entries, one below the other. */
  let { menu = false }: { menu?: boolean } = $props();

  let brokerAvailable = $state<boolean | null>(null);

  let dialog: ReturnType<typeof ConfirmDialog> | undefined = $state();
  const openers: Partial<Record<PowerAction, HTMLButtonElement>> = $state({});

  let action = $state<PowerAction | null>(null);
  let waiting = $state<{ state: 'loading' } | { state: 'error' } | { state: 'ready'; items: WaitingItem[] }>({ state: 'loading' });
  let sending = $state(false);
  let error = $state<{ text: string; seq: number } | null>(null);
  let seq = 0;
  let alive = true;
  let openSeq = 0;

  const title = $derived(action === 'poweroff' ? t.pwrPoweroffTitle : t.pwrRebootTitle);
  const body = $derived(action === 'poweroff' ? t.pwrPoweroffBody : t.pwrRebootBody);
  const confirmLabel = $derived(action === 'poweroff' ? t.pwrPoweroff : t.pwrReboot);

  async function readWaiting(n: number): Promise<void> {
    waiting = { state: 'loading' };
    const r = await fetchPower();
    if (!alive || n !== openSeq) return;
    if (!r.ok) {
      waiting = { state: 'error' };
      return;
    }
    brokerAvailable = r.state.broker_available;
    waiting = { state: 'ready', items: r.state.waiting };
  }

  function openDialog(a: PowerAction): void {
    if (action !== null || brokerAvailable === false) return;
    action = a;
    error = null;
    void readWaiting(++openSeq);
  }

  function closeDialog(): void {
    if (action === null || sending) return;
    error = null;
    action = null;
    openSeq++;
  }

  async function submit(): Promise<void> {
    if (action === null || sending) return;
    const a = action;
    sending = true;
    error = null;
    const r = await withAdmin(
      () => requestPower(a),
      (x) => !x.ok && x.kind === 'error' && x.code === 'admin_required',
    );
    sending = false;
    if (r === null || !alive || (!r.ok && r.kind === 'session')) return; // cancelled in the dialog of the mode
    if (r.ok) {
      action = null;
      powerAccepted(a);
      return;
    }
    const e = powerErrorText(r as PowerFailure);
    error = { text: e.text, seq: ++seq };
    if (r.kind === 'error' && r.code === 'unavailable') brokerAvailable = false;
    await tick();
    dialog?.focusTitle();
  }

  onMount(() => {
    void fetchPower().then((r) => {
      if (alive && r.ok) brokerAvailable = r.state.broker_available;
    });
    return () => {
      alive = false;
      openSeq++;
    };
  });

</script>

<section class="bar" class:menu id={menu ? 'power-menu' : 'power'} aria-labelledby={menu ? 'power-menu-heading' : 'power-heading'} data-testid="pwr-card">
  <h2 class="visually-hidden" id={menu ? 'power-menu-heading' : 'power-heading'}>{t.pwrHeading}</h2>
  {#if brokerAvailable === false}
    <p class="hint" data-testid="pwr-broker-missing">{t['pwrErr.unavailable']}</p>
  {/if}
  <button type="button" bind:this={openers.reboot} disabled={brokerAvailable === false || action !== null} onclick={() => openDialog('reboot')} data-testid="pwr-open-reboot"
    >{t.pwrReboot}</button
  >
  <button type="button" class="danger" bind:this={openers.poweroff} disabled={brokerAvailable === false || action !== null} onclick={() => openDialog('poweroff')} data-testid="pwr-open-poweroff"
    >{t.pwrPoweroff}</button
  >
</section>

<ConfirmDialog
  bind:this={dialog}
  id={menu ? 'pwr-menu' : 'pwr'}
  open={action !== null}
  {title}
  target={t.pwrTarget}
  effect={body}
  permission={t.pwrPermission}
  fallback={overLoopback() ? t.pwrTunnel : t.pwrReconnect}
  {confirmLabel}
  busyLabel={t.pwrWorking}
  danger={action === 'poweroff'}
  busy={sending}
  {error}
  onconfirm={() => void submit()}
  onclose={closeDialog}
  returnFocus={action === null ? undefined : openers[action]}
>
  <section aria-labelledby="pwr-waiting-heading" data-testid="pwr-waiting">
    <h3 id="pwr-waiting-heading">{t.pwrWaitingHeading}</h3>
    {#if waiting.state === 'loading'}
      <p class="secondary" data-state="loading">{t.pwrWaitingLoading}</p>
    {:else if waiting.state === 'error'}
      <p data-state="error">{t.pwrWaitingError}</p>
    {:else if waiting.items.length === 0}
      <p data-state="none">{t.pwrWaitingNone}</p>
    {:else}
      <ul data-state="list">
        {#each waiting.items as item, i (i)}<li data-kind={item.kind}>{waitingText(item)}</li>{/each}
      </ul>
    {/if}
  </section>
</ConfirmDialog>

<style>
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }

  .menu {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-items: stretch;
    margin: 0;
  }

  .menu button {
    display: flex;
    align-items: center;
    justify-content: flex-start;
    width: 100%;
    min-height: var(--target-min);
    padding: 0 var(--space-3);
    font-size: var(--text-sm);
    background: transparent;
    border: 0;
    text-align: start;
  }

  .menu button:hover:not(:disabled) {
    background: var(--color-surface-muted);
  }

  .menu .danger {
    color: var(--color-critical-fg);
  }

  h3 {
    font-size: var(--text-md);
  }

  ul {
    margin: 0;
    padding-left: var(--space-5);
  }

  .secondary {
    color: var(--color-text-secondary);
  }
</style>
