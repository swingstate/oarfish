<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import Card from '../components/Card.svelte';
  import NetworkAccess from '../components/NetworkAccess.svelte';
  import SshSettings from '../components/SshSettings.svelte';
  import NetworkConfig from '../components/NetworkConfig.svelte';
  import ConnectionIndicator from '../components/ConnectionIndicator.svelte';
  import CopyButton from '../components/CopyButton.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import KeyValueList from '../components/KeyValueList.svelte';
  import Notice from '../components/Notice.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import Lazy from '../components/plugin/Lazy.svelte';
  import PluginObjectActions from '../components/plugin/PluginObjectActions.svelte';
  import { fetchConnectivity, remoteAddress, remoteStateKey, remoteTone, sectionHref, type RemoteProvider } from '../lib/connectivity';
  import * as f from '../lib/format';
  import { fmt, msg, t } from '../lib/i18n';
  import { LiveSnapshot } from '../lib/live.svelte';
  import { NETWORK_HASH, NETWORK_SETTINGS_HASH } from '../lib/networkArea';
  import type { NetworkInterface } from '../lib/metrics';
  import { frontAddress, ipv4Of, ipv6Of, interfaceName, linkLabel, signalText } from '../lib/network';
  import { contributions, pluginName, pluginsOverview } from '../lib/plugins.svelte';
  import { frontDnsItem, frontInterface, gatewayItem, ipv6RoutingItems } from '../lib/routing';
  import { linkTone, type KeyValueItem, type Tone } from '../lib/ui';
  import { fetchWifiNames } from '../lib/wifi';

  // The page Netzwerk (task N1, ORB-NET-001, ORB-NET-002 in part; docs/UI.md,
  // "Network page"; compact layout of D-C132). Three cards on top: the home
  // network, remote access and the traffic; below them one card with a tab
  // per interface. IPv4 in front; IPv6 only under "Erweitert". The live data
  // path of the Dashboard: sampled by the service only while a page watches.
  // The name of the wireless network comes from the privileged side once per
  // visit (it needs netlink, ADR 0012 N10); no hardware address anywhere
  // (ADR 0008 decision 9). A plugin's section with the core's controls for its
  // software is in the tab of its interface (D-C156); #/network/<id> opens it.
  /** The plugin whose tab the address asks for. */
  let { section = null }: { section?: string | null } = $props();

  const live = new LiveSnapshot();
  // The area follows the address; the values are sampled only while shown.
  let hash = $state(location.hash);
  const settings = $derived(hash === NETWORK_SETTINGS_HASH);
  $effect(() => {
    if (!settings) return untrack(() => live.start());
  });

  let wifiNames = $state<Record<string, string>>({});
  onMount(() => void fetchWifiNames().then((n) => (wifiNames = n)));

  const s = $derived(live.snapshot);
  const lastUpdate = $derived(s ? f.formatClock(s.collected_at) : null);
  const measuring = $derived(live.conn === 'live' && !live.afterPause);
  const rate = (bytes: number | null | undefined) => f.formatRate(bytes ?? null) ?? (measuring ? t.netRateWaiting : t.unavailableValue);
  const bytes = (n: number | null) => f.formatBytes(n) ?? t.unavailableValue;

  // The interface that carries the front default route, else the first connected one.
  const primary = $derived.by(() => {
    if (!s) return null;
    const via = frontInterface(s.routing);
    return s.network.find((n) => n.name === via) ?? s.network.find((n) => n.state === 'up') ?? null;
  });
  const mainAddress = $derived(primary ? frontAddress(primary) : null);

  // ---- remote access (contract 11.1): read when the page opens, when the plugin list changes and after a change in a plugin's tab ----
  let remote = $state<RemoteProvider[] | null | undefined>(undefined);
  // Raised after a change in the tab of a plugin, so the card says the same.
  let changes = $state(0);
  $effect(() => {
    void pluginsOverview();
    void changes;
    let gone = false;
    void fetchConnectivity().then((r) => {
      if (!gone) remote = r;
    });
    return () => {
      gone = true;
    };
  });
  const anyPlugin = $derived(pluginsOverview()?.any_available === true);
  const sections = $derived(contributions('section', (c) => c.page === 'network').sort((a, b) => a.plugin.id.localeCompare(b.plugin.id)));
  // One row per plugin that provides remote access or has a section here, in plugin id order.
  const remoteRows = $derived.by(() => {
    const byId = new Map(pluginsOverview()?.plugins.map((p) => [p.id, p]) ?? []);
    const ids = [...new Set([...(remote ?? []).map((p) => p.id), ...sections.map(({ plugin }) => plugin.id)])].sort();
    return ids.map((id) => {
      const plugin = byId.get(id);
      return {
        id,
        name: plugin ? pluginName(plugin) : id,
        provider: remote?.find((p) => p.id === id) ?? null,
        details: sections.some(({ plugin }) => plugin.id === id),
      };
    });
  });

  // A tunnel of a plugin stays up for the kernel while its software is stopped:
  // there the word of the provider counts, not the link.
  function stateBadge(nic: NetworkInterface): { text: string; tone: Tone; up: boolean } {
    const p = remote?.find((x) => x.interface === nic.name || (x.interface === undefined && ownsInterface(x.id, nic.name)));
    if (nic.state === 'up' && p && p.read === 'ok' && p.state && p.state !== 'connected') return { text: msg(remoteStateKey(p)), tone: remoteTone(p), up: false };
    return { text: linkLabel(nic.state), tone: linkTone(nic.state), up: nic.state === 'up' };
  }

  // ---- the interfaces card: the chosen tab stays when new values arrive ----
  // One tab per interface. A plugin with a section here has the tab of its
  // interface, and a tab of its own while that interface is not there
  // (software not installed, not signed in). Its key is the plugin, so the tab
  // and an open sign-in stay when the interface appears.
  interface Tab {
    key: string;
    /** The name in ids. */
    name: string;
    label: string;
    nic: NetworkInterface | null;
    section: (typeof sections)[number] | null;
  }
  const ownsInterface = (id: string, name: string): boolean => {
    const known = remote?.find((p) => p.id === id)?.interface;
    return known ? known === name : name.startsWith(id) && /^\d+$/.test(name.slice(id.length));
  };
  const sectionKey = (id: string) => 'plugin:' + id;
  const tabs = $derived.by<Tab[]>(() => {
    if (!s) return [];
    const rest = [...sections];
    const list = s.network.map((nic): Tab => {
      const at = rest.findIndex(({ plugin }) => ownsInterface(plugin.id, nic.name));
      const own = at < 0 ? null : rest.splice(at, 1)[0]!;
      return { key: own ? sectionKey(own.plugin.id) : nic.name, name: nic.name, label: label(nic), nic, section: own };
    });
    return [...list, ...rest.map((own): Tab => ({ key: sectionKey(own.plugin.id), name: own.plugin.id, label: pluginName(own.plugin), nic: null, section: own }))];
  });
  let chosen = $state<string | null>(null);
  $effect(() => {
    if (section) chosen = sectionKey(section);
  });
  const current = $derived(tabs.find((x) => x.key === chosen) ?? tabs.find((x) => x.nic !== null && x.nic.name === primary?.name) ?? tabs[0] ?? null);
  const label = (nic: NetworkInterface) => interfaceName(nic, s?.network ?? []);
  let buttons: HTMLButtonElement[] = $state([]);
  let card: HTMLElement | undefined = $state();

  // The link in the card "Mesh-VPN" also works while its address is already open.
  function manage(id: string): void {
    chosen = sectionKey(id);
    card?.scrollIntoView?.({ block: 'nearest' });
  }

  function onTabKey(e: KeyboardEvent, i: number): void {
    const n = tabs.length;
    const next = e.key === 'ArrowRight' ? (i + 1) % n : e.key === 'ArrowLeft' ? (i - 1 + n) % n : e.key === 'Home' ? 0 : e.key === 'End' ? n - 1 : -1;
    if (next < 0) return;
    e.preventDefault();
    chosen = tabs[next]!.key;
    buttons[next]?.focus();
  }

  function leftItems(nic: NetworkInterface): KeyValueItem[] {
    const items: KeyValueItem[] = [{ label: t.netState, value: null, badge: { ...stateBadge(nic), testid: 'state-' + nic.name } }];
    if (nic.kind === 'wifi') {
      const ssid = wifiNames[nic.name];
      if (ssid) items.push({ label: t.netSsid, value: ssid, testid: 'ssid-' + nic.name });
      const sig = signalText(nic.signal);
      items.push({ label: t.netSignal, value: sig.value, note: sig.note, mono: true, testid: 'signal-' + nic.name });
    }
    const v4 = ipv4Of(nic);
    items.push({ label: t.netIPv4, value: v4.length > 0 ? v4.join(', ') : null, placeholder: t.netNoAddress, mono: true, testid: 'ipv4-' + nic.name });
    if (s?.routing && frontInterface(s.routing) === nic.name) items.push(gatewayItem(s.routing, 'gateway-' + nic.name));
    return items;
  }

  function rightItems(nic: NetworkInterface): KeyValueItem[] {
    const items: KeyValueItem[] = [];
    if (nic.speed_mbps !== null) items.push({ label: t.netSpeed, value: f.formatSpeed(nic.speed_mbps), mono: true });
    const r = live.rates[nic.name];
    items.push(
      { label: t.netRates, value: `${rate(r?.rx)} / ${rate(r?.tx)}`, mono: true, testid: 'rates-' + nic.name },
      { label: t.netTotalsShort, value: `${bytes(nic.rx_bytes)} / ${bytes(nic.tx_bytes)}`, mono: true, testid: 'totals-' + nic.name },
    );
    return items;
  }

  function advancedItems(nic: NetworkInterface): KeyValueItem[] {
    const v6 = ipv6Of(nic);
    const items: KeyValueItem[] = [{ label: t.netIPv6, value: v6.length > 0 ? v6.join(', ') : null, placeholder: t.netNoAddress, mono: true, testid: 'ipv6-' + nic.name }];
    if (s?.routing) items.push(...ipv6RoutingItems(s.routing));
    return items;
  }
</script>

<PageHeader title={t.networkTitle} subtitle={s ? [s.hostname, fmt('netUpCount', { count: s.network.filter((n) => stateBadge(n).up).length })].filter(Boolean).join(' · ') : undefined}>
  {#snippet aside()}{#if !settings}<ConnectionIndicator state={live.conn} />{/if}{/snippet}
</PageHeader>

<!-- The areas are addresses, so a link to the settings works from anywhere. -->
<ul class="areas" aria-label={t.netAreasLabel}>
  <li><a href={NETWORK_HASH} aria-current={settings ? undefined : 'page'}>{t.netAreaOverview}</a></li>
  <li><a href={NETWORK_SETTINGS_HASH} aria-current={settings ? 'page' : undefined}>{t.netAreaSettings}</a></li>
</ul>

<svelte:window onhashchange={() => (hash = location.hash)} />

{#if settings}
  <NetworkAccess />
  <!-- On a wide window address, Wi-Fi and SSH stand in one row. -->
  <div class="lower">
    <div class="config"><NetworkConfig /></div>
    <SshSettings />
  </div>
{:else}
<div data-testid="network-page">
  {#if s === null}
    {#if live.loadFailed && (live.conn === 'reconnecting' || live.conn === 'stale')}
      <EmptyState icon="warning" tone="warning" title={t.netPageLoadError} description={t.netPageLoadErrorHint} role="alert" data-state="load-error">
        <button type="button" onclick={() => void live.load()}>{t.dashboardRetry}</button>
      </EmptyState>
    {:else}
      <EmptyState icon="clock" title={t.netPageLoading} role="status" data-state="loading" />
    {/if}
  {:else}
    <div class="stack">
      {#if live.troubled}
        <Notice tone="warning" data-state={live.conn} data-testid="connection-notice">
          <p>{live.conn === 'reconnecting' ? t.connLost : t.connStale}</p>
          {#if lastUpdate}<p class="secondary">{fmt('connLastUpdate', { time: lastUpdate })}</p>{/if}
        </Notice>
      {/if}

      <div class="top">
        <Card id="home" title={t.netHome} icon="home" stale={live.stale} sub={primary ? fmt('netHomeVia', { name: label(primary) }) : undefined}>
          {#snippet aside()}{#if primary}<Badge tone={linkTone(primary.state)}>{linkLabel(primary.state)}</Badge>{/if}{/snippet}
          {#if mainAddress}
            <p class="figure-line"><span class="figure num" data-testid="home-address">{mainAddress}</span><CopyButton value={mainAddress} testid="copy-home" /></p>
          {/if}
          {#if s.routing}
            <KeyValueList items={[gatewayItem(s.routing), frontDnsItem(s.routing)]} lined />
          {/if}
        </Card>

        <Card id="remote" title={t.netRemote} icon="network" data-testid="remote-card">
          {#if remoteRows.length === 0}
            {#if remote !== undefined}
              <p class="secondary caption" data-testid="remote-none">{t.netRemoteNone}</p>
              {#if anyPlugin}<p class="card-link"><a href="#/plugins">{t.netRemoteAdd}</a></p>{/if}
            {/if}
          {:else}
            <ul class="providers">
              {#each remoteRows as row (row.id)}
                {@const address = row.provider ? remoteAddress(row.provider) : null}
                <li class="provider" data-testid="remote-{row.id}">
                  <div class="prow">
                    <strong>{row.name}</strong>
                    {#if row.provider}<Badge tone={remoteTone(row.provider)}>{msg(remoteStateKey(row.provider))}</Badge>{/if}
                  </div>
                  {#if address}
                    <div class="prow">
                      <span class="secondary">{t.netRemoteAddress}</span>
                      <span class="addr"><span class="num" data-testid="remote-address-{row.id}">{address}</span><CopyButton value={address} /></span>
                    </div>
                  {/if}
                  {#if row.details}<p class="card-link"><a href={sectionHref(row.id)} onclick={() => manage(row.id)} data-testid="remote-details-{row.id}">{t.netRemoteDetails} ›</a></p>{/if}
                </li>
              {/each}
            </ul>
          {/if}
        </Card>

        {#if primary}
          <Card id="traffic" title={t.netTraffic} icon="activity" stale={live.stale} sub="{t.netRateNow} · {label(primary)}">
            <div class="rates">
              <div>
                <p class="secondary caption">{t.netRx}</p>
                <p class="figure num" class:waiting={!live.rates[primary.name]?.rx} data-testid="rx-now">{rate(live.rates[primary.name]?.rx)}</p>
              </div>
              <div>
                <p class="secondary caption">{t.netTx}</p>
                <p class="figure num" class:waiting={!live.rates[primary.name]?.tx} data-testid="tx-now">{rate(live.rates[primary.name]?.tx)}</p>
              </div>
            </div>
            <KeyValueList
              lined
              items={[
                { label: t.netRxTotal, value: bytes(primary.rx_bytes), mono: true, testid: 'rx-total' },
                { label: t.netTxTotal, value: bytes(primary.tx_bytes), mono: true, testid: 'tx-total' },
              ]}
            />
          </Card>
        {/if}
      </div>

      <div data-testid="interfaces" bind:this={card}>
        <Card id="ifaces" title={t.netPageInterfaces} stale={live.stale}>
          {#snippet aside()}
            {#if tabs.length > 1}
              <div class="tabs" role="tablist" aria-label={t.netPageInterfaces}>
                {#each tabs as tab, i (tab.key)}
                  <button
                    type="button"
                    role="tab"
                    id="tab-{tab.name}"
                    aria-selected={current?.key === tab.key}
                    aria-controls="panel-iface"
                    tabindex={current?.key === tab.key ? 0 : -1}
                    bind:this={buttons[i]}
                    onclick={() => (chosen = tab.key)}
                    onkeydown={(e) => onTabKey(e, i)}
                    title={tab.name}
                    data-testid="tab-{tab.name}">{tab.label}</button
                  >
                {/each}
              </div>
            {/if}
          {/snippet}
          {#if current === null}
            <EmptyState compact icon="info" title={t.netNone} titleTestid="no-network" />
          {:else}
            {@const nic = current.nic}
            {@const own = current.section}
            <div
              id="panel-iface"
              class="panel"
              role={tabs.length > 1 ? 'tabpanel' : undefined}
              aria-labelledby={tabs.length > 1 ? `tab-${current.name}` : undefined}
              data-testid="iface-{current.name}"
            >
              <div class:cols={!own} class:trio={own}>
                {#if nic && own}
                  <KeyValueList items={[...leftItems(nic), ...rightItems(nic)]} lined />
                {:else if nic}
                  <KeyValueList items={leftItems(nic)} lined />
                  <KeyValueList items={rightItems(nic)} lined />
                {/if}
                {#if own}
                  {#key own.plugin.id}
                    <Lazy name="Framed" props={{ plugin: own.plugin, c: own.c, page: 'network', bare: true, onchanged: () => (changes += 1) }} />
                  {/key}
                {/if}
              </div>
              {#if nic}
                <PluginObjectActions object="network.interface" objectRef={nic.name} />
                <details class="advanced" data-testid="advanced">
                  <summary>{t.netAdvanced}</summary>
                  <KeyValueList items={advancedItems(nic)} lined />
                </details>
              {/if}
            </div>
          {/if}
        </Card>
      </div>
    </div>
  {/if}
</div>
{/if}

<style>
  .areas {
    margin-bottom: var(--space-3);
  }

  .config {
    margin-top: var(--grid-gap);
  }

  .secondary {
    color: var(--color-text-secondary);
  }
  .caption {
    margin: 0;
    font-size: var(--text-sm);
  }
  /* Three cards in a row on a laptop; one below the other on a phone. */
  .top {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr));
    gap: var(--grid-gap);
  }
  .figure-line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    margin: 0 0 var(--space-2);
  }
  .figure {
    margin: 0;
    font-size: var(--text-2xl);
    font-weight: var(--weight-bold);
    letter-spacing: -0.02em;
    overflow-wrap: anywhere;
  }
  /* "Wird ermittelt …" is a word, not a figure: small enough to stay on one line. */
  .figure.waiting {
    font-size: var(--text-md);
    font-weight: var(--weight-regular);
    letter-spacing: 0;
    line-height: calc(var(--text-2xl) * 1.2);
    color: var(--color-text-secondary);
  }
  .rates {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(7rem, 1fr));
    gap: var(--space-3);
    margin-bottom: var(--space-2);
  }
  .rates p {
    margin: 0;
  }
  .providers {
    display: grid;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .provider {
    display: grid;
    gap: var(--space-1);
    padding-top: var(--space-2);
    border-top: 1px solid var(--color-border);
    font-size: var(--text-sm);
  }
  .prow {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }
  .addr {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    font-weight: var(--weight-medium);
  }
  .card-link {
    margin: var(--space-1) 0 0;
    font-size: var(--text-sm);
  }
  .tabs {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
    padding: 3px;
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }
  .tabs button {
    min-height: 1.75rem;
    padding: 0 var(--space-3);
    background: transparent;
    border: 1px solid transparent;
    border-radius: var(--radius-sm);
    color: var(--color-text-secondary);
  }
  .tabs button[aria-selected='true'] {
    color: var(--color-text);
    font-weight: var(--weight-semibold);
    background: var(--color-surface);
    border-color: var(--color-border);
    box-shadow: var(--shadow-card);
  }
  /* One height for every tab, so the card does not jump; "Erweitert" at the foot. */
  .panel {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    min-width: 0;
  }
  .advanced {
    margin-top: auto;
  }
  @media (min-width: 75rem) {
    .panel {
      min-height: 16.5rem;
    }
  }
  /* A plugin's tab: the interface, the section and the management side by side. */
  .trio {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr));
    align-items: start;
    gap: var(--space-3) var(--space-6);
  }
  .trio :global(.bare) {
    display: contents;
  }
  .trio > :global(:not(.kv, .bare)) {
    grid-column: 1 / -1;
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr));
    align-items: start;
    column-gap: var(--space-6);
    row-gap: var(--space-1);
  }
  @media (forced-colors: active) {
    .tabs button[aria-selected='true'] {
      border-color: Highlight;
    }
  }

  /* Phone: the tabs are touch targets of at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    a {
      display: inline-flex;
      align-items: center;
      min-height: var(--target-touch);
    }

    .tabs button {
      min-height: var(--target-touch);
    }
  }

  @media (min-width: 75rem) {
    /* Three columns; the cards of the row begin and end on one line. */
    .lower {
      display: grid;
      grid-template-columns: minmax(0, 2fr) minmax(0, 1fr);
      gap: var(--grid-gap);
    }

    .lower .config {
      display: flex;
      flex-direction: column;
    }

    /* The address card gets more of the two thirds, so that a row stays one line. */
    .lower .config > :global(.grid) {
      flex: 1;
      grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr);
    }

    .lower > :global(.ssh-grid) {
      grid-template-columns: minmax(0, 1fr);
      grid-template-rows: auto 1fr;
      margin-top: var(--grid-gap);
    }
  }
</style>
