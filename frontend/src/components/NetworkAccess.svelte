<script lang="ts">
  import { onMount } from 'svelte';
  import { withAdmin } from '../lib/admin.svelte';
  import { formatDateTime } from '../lib/format';
  import { fmt, t } from '../lib/i18n';
  import { showToast } from '../lib/toast.svelte';
  import {
    colonHex,
    confirmChange,
    dismissNotice,
    fetchSettings,
    lanUrl,
    newCertificate,
    setLan,
    setTailnet,
    type ChangeKind,
    type ChangeResult,
    type SettingsView,
  } from '../lib/settings';
  import { settingsErrorText } from '../lib/settingsErrors';
  import type { Tone } from '../lib/ui';
  import Badge from './Badge.svelte';
  import Card from './Card.svelte';
  import DeviceName from './DeviceName.svelte';
  import EmptyState from './EmptyState.svelte';
  import FormMessage from './FormMessage.svelte';
  import Notice from './Notice.svelte';
  import OwnCertificateCard from './OwnCertificateCard.svelte';

  // The settings of the network side, on the page Netzwerk (D-C171; SET1,
  // ADR 0012 N8, D-C119; docs/UI.md, "Network settings"). A change of the
  // network side runs in the administration mode and waits for its
  // confirmation; the service keeps the timer. The page only counts the seconds
  // down and reads the state again when they are over. No polling otherwise.
  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let view = $state<SettingsView | null>(null);

  let busy = $state(false);
  let confirmCert = $state(false);
  let confirmTailnet = $state(false);
  let message = $state<{ text: string; tone: Tone; seq: number } | null>(null);
  // The card whose action the message answers.
  let messageCard = $state<'lan' | 'tailnet'>('lan');
  let seq = 0;

  let deadline = 0;
  let now = $state(Date.now());
  let ticker: ReturnType<typeof setInterval> | undefined;
  let alive = true;

  const pending = $derived(view?.pending ?? null);
  const secondsLeft = $derived(pending ? Math.max(0, Math.ceil((deadline - now) / 1000)) : 0);
  // A LAN off cannot be confirmed from the local network (ADR 0012 A5).
  const canConfirm = $derived(pending !== null && !(pending.kind === 'lan_off' && view?.from_lan));

  function stopTicker(): void {
    if (ticker !== undefined) clearInterval(ticker);
    ticker = undefined;
  }

  function adopt(v: SettingsView): void {
    view = v;
    stopTicker();
    // A waiting device name counts down in its own part.
    if (!v.pending || v.pending.kind === 'hostname') return;
    now = Date.now();
    deadline = now + v.pending.remaining_seconds * 1000;
    ticker = setInterval(() => {
      now = Date.now();
      if (now < deadline) return;
      stopTicker();
      void load();
    }, 1000);
  }

  async function load(): Promise<void> {
    if (view === null) phase = 'loading';
    const r = await fetchSettings();
    if (!alive || (!r.ok && r.kind === 'session')) return;
    if (!r.ok) {
      // After a change the device may be briefly out of reach: what is shown stays.
      if (view === null) phase = 'error';
      // A waiting device name says itself what to do.
      else if (view.pending?.kind !== 'hostname') say(t.setReadFailed, 'warning');
      return;
    }
    adopt(r.value);
    phase = 'ready';
  }

  function say(text: string, tone: Tone): void {
    if (tone === 'success') return showToast(text, 'lan-message');
    message = { text, tone, seq: ++seq };
  }

  /** Runs a change in the administration mode and shows what came of it. */
  async function run(action: () => Promise<ChangeResult>, kind: ChangeKind | 'confirm'): Promise<void> {
    if (busy) return;
    busy = true;
    message = null;
    messageCard = kind === 'tailnet_on' || (kind === 'confirm' && pending?.kind === 'tailnet_on') ? 'tailnet' : 'lan';
    const r = await withAdmin(action, (x) => !x.ok && x.code === 'admin_required');
    if (!alive) return;
    busy = false;
    if (r === null) return;
    confirmCert = false;
    confirmTailnet = false;
    if (r.ok) {
      adopt(r.view);
      if (kind === 'confirm') say(t.setConfirmed, 'success');
      return;
    }
    // A new certificate and LAN off end the connections of the local network, and
    // with them possibly the answer to this very request.
    if (r.code === 'network' && view?.from_lan && kind === 'certificate') {
      say(t.setCertConnectionEnded, 'warning');
      return;
    }
    say(settingsErrorText(r.code), 'critical');
    if (r.code !== 'network') await load();
  }

  async function dismiss(): Promise<void> {
    const r = await dismissNotice();
    if (!alive) return;
    if (r.ok) adopt(r.view);
    else say(settingsErrorText(r.code), 'critical');
  }

  function noticeText(n: NonNullable<SettingsView['notice']>): string {
    const time = formatDateTime(n.at) ?? n.at;
    if (n.kind === 'hostname_kept') return fmt('hnKept', { time });
    if (n.kind === 'hostname') return fmt('hnRolledBack', { time });
    return fmt('setRolledBack', { change: kindText(n.kind), time });
  }

  const kindText = (k: ChangeKind): string =>
    k === 'lan_on' ? t.setKindLanOn : k === 'lan_off' ? t.setKindLanOff : k === 'tailnet_on' ? t.setKindTailnetOn : k === 'hostname' ? t.setKindHostname : t.setKindCertificate;

  const certificate = $derived(view !== null && view.lan === 'on' && !!view.own_ca);

  // Access through the tailnet (ADR 0012 A6): why it cannot be switched on.
  const tailnet = $derived(view?.tailnet ?? null);
  const tailnetBlocked = $derived(
    tailnet === null || tailnet.state === 'on'
      ? ''
      : view?.lan !== 'on'
        ? t.setTailnetReasonLan
        : tailnet.reason
          ? t[`setTailnetReason_${tailnet.reason}`]
          : '',
  );

  onMount(() => {
    void load();
    return () => {
      alive = false;
      stopTicker();
    };
  });
</script>

<!-- A line may break after a colon, never inside a pair; the text stays one string. -->
{#snippet fingerprint(hex: string)}{#each colonHex(hex).split(':') as pair, i}{#if i > 0}:<wbr />{/if}{pair}{/each}{/snippet}

{#snippet pendingBlock(p: NonNullable<SettingsView['pending']>)}
  <div class="block pending" data-testid="pending">
    <h3>{fmt('setPendingHeading', { change: kindText(p.kind) })}</h3>
    <p data-testid="countdown">{fmt('setPendingSeconds', { seconds: secondsLeft })}</p>
    {#if p.kind === 'certificate'}<p>{t.setCertCompare}</p>{/if}
    {#if canConfirm}
      <div><button type="button" class="primary" disabled={busy} onclick={() => void run(() => confirmChange(), 'confirm')}>{t.setConfirm}</button></div>
    {:else}
      <p data-testid="confirm-path">{t.setConfirmElsewhere}</p>
    {/if}
  </div>
{/snippet}

{#snippet tailnetCard()}
  {#if view && tailnet}
    <Card id="tailnet" title={t.setTailnetHeading} icon="network" data-testid="tailnet-card">
      <div class="setting">
        <span class="key">{t.setTailnetState}</span>
        {#if tailnet.state === 'on'}
          <ul class="value" data-testid="tailnet-addresses">
            {#each tailnet.addresses as address (address)}
              <li class="num">{lanUrl(address)}</li>
            {:else}
              <li>{t.setTailnetNoAddress}</li>
            {/each}
          </ul>
        {:else}
          <span class="value"></span>
        {/if}
        <Badge tone={tailnet.state === 'on' ? 'success' : 'neutral'}>{tailnet.state === 'on' ? t.setOn : t.setOff}</Badge>
      </div>
      {#if pending?.kind === 'tailnet_on'}
        {@render pendingBlock(pending)}
      {:else if tailnet.state === 'on'}
        {#if tailnet.off_available}
          <div><button type="button" disabled={busy || pending !== null} onclick={() => void run(() => setTailnet(false), 'tailnet_on')}>{t.setTailnetSwitchOff}</button></div>
        {:else}
          <p class="hint" data-testid="tailnet-off-path">{t.setTailnetOffPath}</p>
        {/if}
      {:else if tailnetBlocked}
        <p class="hint" data-testid="tailnet-reason">{tailnetBlocked}</p>
      {:else if confirmTailnet}
        <div class="block pending" data-testid="tailnet-confirm">
          <p>{t.setTailnetHint}</p>
          <p>{t.setTailnetWarning}</p>
          <p>{t.setTailnetCert}</p>
          <p>{t.setTailnetFirewall}</p>
          <p>{t.setTailnetConfirmHint}</p>
          <div class="actions">
            <button type="button" class="primary" disabled={busy} onclick={() => void run(() => setTailnet(true), 'tailnet_on')}>{t.setTailnetSwitchOn}</button>
            <button type="button" disabled={busy} onclick={() => (confirmTailnet = false)}>{t.setCancel}</button>
          </div>
        </div>
      {:else}
        <div><button type="button" disabled={busy || pending !== null} onclick={() => (confirmTailnet = true)}>{t.setTailnetSwitchOn}</button></div>
      {/if}
      {#if message && messageCard === 'tailnet'}
        {#key message.seq}<FormMessage tone={message.tone} testid="tailnet-message"><p>{message.text}</p></FormMessage>{/key}
      {/if}
    </Card>
  {/if}
{/snippet}

<div data-testid="network-settings" class="stack">
  {#if view?.notice}
    <Notice tone="warning" data-testid="rollback-notice">
      <p>{noticeText(view.notice)}</p>
      <div><button type="button" onclick={() => void dismiss()}>{t.setDismiss}</button></div>
    </Notice>
  {/if}

  <div class="settings-grid">
    <div class="column">
    <Card id="lan" title={t.setLanHeading} icon="lock" data-testid="lan-card">
      {#if view === null}
        {#if phase === 'error'}
          <EmptyState compact icon="warning" tone="warning" title={t.setLoadError} role="alert">
            <button type="button" onclick={() => void load()}>{t.dashboardRetry}</button>
          </EmptyState>
        {:else}
          <EmptyState compact icon="clock" title={t.setLoading} role="status" />
        {/if}
      {:else}
        <div class="setting">
          <span class="key">{t.setLanState}</span>
          {#if view.lan === 'on'}
            <ul class="value" data-testid="lan-addresses">
              {#each view.addresses as address (address)}
                <li class="num">{lanUrl(address)}</li>
              {:else}
                <li>{t.setNoAddress}</li>
              {/each}
            </ul>
          {:else}
            <span class="value"></span>
          {/if}
          <Badge tone={view.lan === 'on' ? 'success' : 'neutral'}>{view.lan === 'on' ? t.setOn : t.setOff}</Badge>
        </div>
        {#if view.lan === 'on' && view.cert_sha256 && (view.own_ca !== 'on' || pending?.kind === 'certificate')}
          <!-- Open while a new certificate waits: its fingerprints are to be compared then. -->
          <details class="setting" open={pending?.kind === 'certificate'}>
            <summary>{t.setFingerprints}</summary>
            <dl>
              <dt>{t.setCertFingerprint}</dt>
              <dd class="num" data-testid="cert-fingerprint">{@render fingerprint(view.cert_sha256)}</dd>
              <dt>{t.setKeyFingerprint}</dt>
              <dd class="num" data-testid="key-fingerprint">{@render fingerprint(view.key_sha256)}</dd>
            </dl>
          </details>
        {/if}

        {#if view.hostname}
          <DeviceName view={{ ...view, hostname: view.hostname }} onview={adopt} onreload={() => void load()} />
        {/if}

        {#if pending && pending.kind !== 'tailnet_on' && pending.kind !== 'hostname'}
          {@render pendingBlock(pending)}
        {:else if view.lan === 'off'}
          <p class="hint">{t.setLanOffHint}</p>
          <div><button type="button" disabled={busy || pending !== null} onclick={() => void run(() => setLan(true), 'lan_on')}>{t.setLanSwitchOn}</button></div>
        {:else if confirmCert}
          <div class="block pending" data-testid="cert-confirm">
            <p>{t.setCertWarning}</p>
            {#if view.from_lan}<p>{t.setCertFromLan}</p>{/if}
            <div class="actions">
              <button type="button" class="primary" disabled={busy} onclick={() => void run(() => newCertificate(), 'certificate')}>{t.setCertMake}</button>
              <button type="button" disabled={busy} onclick={() => (confirmCert = false)}>{t.setCancel}</button>
            </div>
          </div>
        {:else if !pending}
          <div class="actions">
            {#if view.lan_off_available}
              <button type="button" disabled={busy} onclick={() => void run(() => setLan(false), 'lan_off')}>{t.setLanSwitchOff}</button>
            {/if}
            {#if view.own_ca !== 'on'}
              <button type="button" disabled={busy} onclick={() => (confirmCert = true)}>{t.setCertNew}</button>
            {/if}
          </div>
          {#if !view.lan_off_available}<p class="hint" data-testid="lan-off-path">{t.setLanOffPath}</p>{/if}
        {/if}

        {#if message && messageCard === 'lan'}
          {#key message.seq}<FormMessage tone={message.tone} testid="lan-message"><p>{message.text}</p></FormMessage>{/key}
        {/if}
      {/if}
    </Card>

      {#if certificate}{@render tailnetCard()}{/if}
    </div>

    {#if certificate}
      <div class="column"><OwnCertificateCard view={view!} onview={adopt} /></div>
    {:else if tailnet}
      <div class="column">{@render tailnetCard()}</div>
    {/if}
  </div>
</div>

<style>
  /* Cards beside each other begin and end on one line: the columns are as
     tall as each other and the last card of each one grows. */
  .settings-grid {
    display: grid;
    gap: var(--grid-gap);
    grid-template-columns: minmax(0, 1fr);
  }

  .column {
    display: flex;
    flex-direction: column;
    gap: var(--grid-gap);
    min-width: 0;
  }

  @media (min-width: 70rem) {
    .settings-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .column > :global(:last-child) {
      flex: 1 0 auto;
    }

    .column:only-child {
      grid-column: 1 / -1;
    }
  }

  /* The card's own edge closes its last row. */
  .settings-grid .setting:last-child {
    padding-bottom: 0;
    border-bottom: 0;
  }

  /* One setting: its name, its value, its state or control. */
  .setting {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1) var(--space-4);
    padding-bottom: var(--space-2);
    font-size: var(--text-sm);
    border-bottom: 1px solid var(--color-border);
  }

  details.setting {
    display: block;
  }

  .key {
    flex: 0 0 8.75rem;
    color: var(--color-text-secondary);
  }

  .value {
    flex: 1 1 12rem;
    font-weight: var(--weight-medium);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
    margin: 0;
  }

  .block {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    min-width: 0;
  }

  h3 {
    font-size: var(--text-md);
  }

  dt {
    color: var(--color-text-secondary);
  }

  /* A fingerprint has no spaces: it breaks between any two characters. */
  dd,
  li {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .pending {
    font-size: var(--text-sm);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }
</style>
