<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import Card from '../components/Card.svelte';
  import DeviceName from '../components/DeviceName.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import FormMessage from '../components/FormMessage.svelte';
  import KeyValueList from '../components/KeyValueList.svelte';
  import LanguageSwitch from '../components/LanguageSwitch.svelte';
  import Notice from '../components/Notice.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PluginParts from '../components/plugin/PluginParts.svelte';
  import OwnCertificateCard from '../components/OwnCertificateCard.svelte';
  import AdminTimeCard from '../components/AdminTimeCard.svelte';
  import TrashCard from '../components/TrashCard.svelte';
  import ThemeChoice from '../components/ThemeChoice.svelte';
  import Switch from '../components/Switch.svelte';
  import Update from './Update.svelte';
  import { withAdmin } from '../lib/admin.svelte';
  import { formatDateTime } from '../lib/format';
  import { fmt, t } from '../lib/i18n';
  import {
    colonHex,
    confirmChange,
    dismissNotice,
    fetchAbout,
    fetchSettings,
    lanUrl,
    newCertificate,
    setLan,
    setTailnet,
    setUpdateNotice,
    type About,
    type ChangeKind,
    type ChangeResult,
    type SettingsView,
  } from '../lib/settings';
  import { settingsErrorText } from '../lib/settingsErrors';
  import type { KeyValueItem, Tone } from '../lib/ui';
  import { SETTINGS_GENERAL_HASH, SETTINGS_UPDATE_HASH, settingsArea } from '../lib/settingsArea';
  import { askUpdateNotice, clearUpdateNotice } from '../lib/updateNotice.svelte';

  // SET1 (ADR 0012 N8, D-C119; docs/UI.md, "Settings page"). A change of the
  // network side runs in the administration mode and waits for its
  // confirmation; the service keeps the timer. The page only counts the seconds
  // down and reads the state again when they are over. No polling otherwise.
  // The area follows the address (D-C135); a click on an area link changes only the fragment.
  let hash = $state(location.hash);
  const area = $derived(settingsArea(hash));
  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let view = $state<SettingsView | null>(null);
  let about = $state<About | null>(null);
  let aboutFailed = $state(false);

  let busy = $state(false);
  let confirmCert = $state(false);
  let confirmTailnet = $state(false);
  let message = $state<{ text: string; tone: Tone; seq: number } | null>(null);
  // The card whose action the message answers.
  let messageCard = $state<'lan' | 'tailnet'>('lan');
  let noticeMessage = $state<{ text: string; seq: number } | null>(null);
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

  async function loadAbout(): Promise<void> {
    const r = await fetchAbout();
    if (!alive) return;
    if (r.ok) about = r.value;
    else aboutFailed = true;
  }

  function say(text: string, tone: Tone): void {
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

  async function switchNotice(on: boolean): Promise<void> {
    noticeMessage = null;
    const r = await setUpdateNotice(on);
    if (!alive) return;
    if (!r.ok) {
      noticeMessage = { text: settingsErrorText(r.code), seq: ++seq };
      return;
    }
    adopt(r.view);
    if (on) void askUpdateNotice();
    else clearUpdateNotice();
  }

  function noticeText(n: NonNullable<SettingsView['notice']>): string {
    const time = formatDateTime(n.at) ?? n.at;
    if (n.kind === 'hostname_kept') return fmt('hnKept', { time });
    if (n.kind === 'hostname') return fmt('hnRolledBack', { time });
    return fmt('setRolledBack', { change: kindText(n.kind), time });
  }

  const kindText = (k: ChangeKind): string =>
    k === 'lan_on' ? t.setKindLanOn : k === 'lan_off' ? t.setKindLanOff : k === 'tailnet_on' ? t.setKindTailnetOn : k === 'hostname' ? t.setKindHostname : t.setKindCertificate;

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

  const aboutItems = $derived<KeyValueItem[]>(
    about
      ? [
          { label: t.setAboutVersion, value: about.version, mono: true },
          { label: t.setAboutBuilt, value: formatDateTime(about.build_date) },
          { label: t.setAboutProfile, value: about.board_profile || null, mono: true },
        ]
      : [],
  );
  const buildItems = $derived<KeyValueItem[]>(
    about
      ? [
          { label: t.setAboutArch, value: about.architecture || null, mono: true },
          { label: t.setAboutCommit, value: about.commit, mono: true },
          { label: t.setAboutKeys, value: about.release_keys.join(', ') || null, mono: true, testid: 'about-keys' },
        ]
      : [],
  );

  onMount(() => {
    void load();
    void loadAbout();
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

{#snippet updateHint()}
  {#if view}
    <div id="update-notice">
      <Switch label={t.setNoticeSwitch} checked={view.update_notice === 'on'} onchange={(on) => void switchNotice(on)} />
      <p class="hint">{t.setNoticeHint}</p>
      {#if noticeMessage}
        {#key noticeMessage.seq}<FormMessage tone="critical"><p>{noticeMessage.text}</p></FormMessage>{/key}
      {/if}
    </div>
  {/if}
{/snippet}

<svelte:window onhashchange={() => (hash = location.hash)} />

<PageHeader title={t.settingsTitle} />

<!-- The areas are addresses, so a link to the update area works from anywhere (the update notice). -->
<ul class="areas" aria-label={t.setAreasLabel}>
  <li><a href={SETTINGS_GENERAL_HASH} aria-current={area === 'general' ? 'page' : undefined}>{t.setAreaGeneral}</a></li>
  <li><a href={SETTINGS_UPDATE_HASH} aria-current={area === 'update' ? 'page' : undefined}>{t.setAreaUpdate}</a></li>
</ul>

{#if area === 'update'}
  <Update embedded footer={view ? updateHint : undefined} />
{:else}
<div data-testid="settings-page" class="stack">
  {#if view?.notice}
    <Notice tone="warning" data-testid="rollback-notice">
      <p>{noticeText(view.notice)}</p>
      <div><button type="button" onclick={() => void dismiss()}>{t.setDismiss}</button></div>
    </Notice>
  {/if}

  <div class="settings-grid">
    <div class="column">
    <div class="cell first">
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

    </div>

    {#if view && tailnet}
      <div class="cell first">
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
      </div>
    {/if}

    <Card id="appearance" title={t.themeHeading} icon="settings">
      <div class="setting">
        <span class="key">{t.setThemeMode}</span>
        <div class="seg"><ThemeChoice /></div>
      </div>
      <div class="setting">
        <span class="key">{t.langLabel}</span>
        <div class="seg"><LanguageSwitch /></div>
      </div>
    </Card>

    <AdminTimeCard />
    <TrashCard />

    </div>

    <div class="column">
    {#if view && view.lan === 'on' && view.own_ca}
      <div class="cell certificate"><OwnCertificateCard {view} onview={adopt} /></div>
    {/if}

    <Card id="about" title={t.setAboutHeading} icon="info">
      {#if about}
        <KeyValueList lined items={aboutItems} />
        <details>
          <summary>{t.technicalDetails}</summary>
          <KeyValueList lined items={buildItems} />
        </details>
      {:else}
        <p class="secondary">{aboutFailed ? t.setAboutError : t.setLoading}</p>
      {/if}
    </Card>
    <PluginParts point="settings.section" />
    </div>
  </div>
</div>
{/if}

<style>
  /* Two columns, as in the design. */
  .areas {
    margin-bottom: var(--space-3);
  }

  .settings-grid {
    display: grid;
    gap: var(--grid-gap);
    grid-template-columns: minmax(0, 1fr);
    align-items: start;
  }

  /* One column: the two column boxes dissolve, access and certificate come first. */
  .column {
    display: contents;
  }

  .first {
    order: -2;
  }

  .certificate {
    order: -1;
  }

  /* Two columns that fill up on their own, so that a tall card leaves no gap beside it. */
  @media (min-width: 70rem) {
    .settings-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .settings-grid {
      align-items: stretch;
    }

    /* Both columns end on one line: the last card of the shorter one grows. */
    .column {
      display: flex;
      flex-direction: column;
      gap: var(--grid-gap);
    }

    .column > :global(:last-child) {
      flex: 1 0 auto;
    }

    .cell {
      display: grid;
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

  .seg {
    flex: 1 1 15rem;
  }

  /* One track with the chosen entry raised. The buttons and their state stay as they are. */
  .seg :global([role='group']) {
    display: flex;
    gap: 2px;
    padding: 3px;
    background: var(--color-surface-muted);
    border-radius: var(--radius-full);
  }

  .seg :global(button) {
    /* As wide as its word at least: equal shares cut the longest one. */
    flex: 1 0 auto;
    border-color: transparent;
    background: transparent;
    border-radius: var(--radius-full);
    box-shadow: none;
  }

  .seg :global(button[aria-pressed='true']) {
    color: var(--color-text);
    background: var(--color-surface);
    border-color: var(--color-border-strong);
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

  dt,
  .secondary {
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
