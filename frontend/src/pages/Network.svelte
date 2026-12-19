<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import Card from '../components/Card.svelte';
  import ConnectionIndicator from '../components/ConnectionIndicator.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import Icon from '../components/Icon.svelte';
  import KeyValueList from '../components/KeyValueList.svelte';
  import Notice from '../components/Notice.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PluginParts from '../components/plugin/PluginParts.svelte';
  import PluginObjectActions from '../components/plugin/PluginObjectActions.svelte';
  import * as f from '../lib/format';
  import { kindIcon } from '../lib/icons';
  import { fmt, t } from '../lib/i18n';
  import { LiveSnapshot } from '../lib/live.svelte';
  import type { NetworkInterface } from '../lib/metrics';
  import { addressesOf, hiddenNote, kindLabel, linkLabel, signalText, signalWord } from '../lib/network';
  import { routingItems } from '../lib/routing';
  import { linkTone, type KeyValueItem } from '../lib/ui';

  // Task N1 (ORB-NET-001, ORB-NET-002 in part; docs/UI.md, "Network page"). The
  // live data path of the Dashboard: sampled by the service only while a page
  // watches. No SSID (it needs netlink, ADR 0008 S1.5), and no hardware address
  // anywhere (decision 9); hidden addresses are only counted (task SF1).
  // Nothing on this page changes the device.
  const live = new LiveSnapshot();
  onMount(() => live.start());

  const s = $derived(live.snapshot);
  const lastUpdate = $derived(s ? f.formatClock(s.collected_at) : null);
  const measuring = $derived(live.conn === 'live' && !live.afterPause);

  function facts(nic: NetworkInterface): KeyValueItem[] {
    const rate = live.rates[nic.name];
    const rateText = (bytes: number | null | undefined) => f.formatRate(bytes ?? null) ?? (measuring ? t.netRateWaiting : t.unavailableValue);
    // Kind and link state stand in the head of the card.
    const items: KeyValueItem[] = [{ label: t.netSpeed, value: f.formatSpeed(nic.speed_mbps), mono: true }];
    items.push(
      { label: t.netRx, value: rateText(rate?.rx), mono: true, testid: 'rx-' + nic.name },
      { label: t.netTx, value: rateText(rate?.tx), mono: true, testid: 'tx-' + nic.name },
      {
        label: t.netTotals,
        value: `${t.netRx} ${f.formatBytes(nic.rx_bytes) ?? t.unavailableValue}, ${t.netTx} ${f.formatBytes(nic.tx_bytes) ?? t.unavailableValue}`,
        mono: true,
      },
    );
    return items;
  }

  // The interface that carries the default route, else the first connected one. Its address and
  // rates are the large figures of the two upper cards.
  const primary = $derived.by(() => {
    if (!s) return null;
    const via = s.routing?.ipv4?.interface ?? s.routing?.ipv6?.interface;
    return s.network.find((n) => n.name === via) ?? s.network.find((n) => n.state === 'up') ?? null;
  });
  const mainAddress = $derived(primary ? (addressesOf(primary)[0]?.split('/')[0] ?? null) : null);
  const rate = (bytes: number | null | undefined) => f.formatRate(bytes ?? null) ?? (measuring ? t.netRateWaiting : t.unavailableValue);
</script>

<PageHeader title={t.networkTitle} subtitle={s ? [s.hostname, fmt('netUpCount', { count: s.network.filter((n) => n.state === 'up').length })].filter(Boolean).join(' · ') : undefined}>
  {#snippet aside()}<ConnectionIndicator state={live.conn} />{/snippet}
</PageHeader>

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

      <h2 class="section">{t.netPageConnections}</h2>
      <div class="overview">
        {#if s.routing}
          <Card id="routing" title={t.netLinkState} icon="network" stale={live.stale} sub={primary ? `${kindLabel(primary.kind)} · ${primary.name}` : undefined}>
            {#snippet aside()}{#if primary}<Badge tone={linkTone(primary.state)}>{linkLabel(primary.state)}</Badge>{/if}{/snippet}
            {#if mainAddress}<p class="figure num">{mainAddress}</p>{/if}
            <KeyValueList items={routingItems(s.routing)} lined />
          </Card>
        {/if}
        {#if primary}
          <Card id="traffic" title={t.netTraffic} icon="activity" stale={live.stale} sub="{t.netRateNow} · {primary.name}">
            <div class="rates">
              <div>
                <p class="secondary caption">{t.netRx}</p>
                <p class="figure num">{rate(live.rates[primary.name]?.rx)}</p>
              </div>
              <div>
                <p class="secondary caption">{t.netTx}</p>
                <p class="figure num">{rate(live.rates[primary.name]?.tx)}</p>
              </div>
            </div>
            <KeyValueList
              lined
              items={[
                {
                  label: t.netTotals,
                  value: `${t.netRx} ${f.formatBytes(primary.rx_bytes) ?? t.unavailableValue}, ${t.netTx} ${f.formatBytes(primary.tx_bytes) ?? t.unavailableValue}`,
                  mono: true,
                },
              ]}
            />
          </Card>
        {/if}
      </div>

      <div class="stack-sm" data-testid="interfaces">
        <h2 class="section">{t.netPageInterfaces}</h2>
        {#if s.network.length === 0}
          <EmptyState compact icon="info" title={t.netNone} titleTestid="no-network" />
        {:else}
          <ul class="ifaces" data-stale={live.stale}>
            {#each s.network as nic (nic.name)}
              {@const hidden = hiddenNote(nic)}
              <li class="iface stack-sm" data-testid="iface-{nic.name}">
                <div class="line">
                  <div class="nic">
                    <span class="tile-icon"><Icon name={kindIcon(nic.kind)} /></span>
                    <span class="names">
                      <h3 class="num truncate" title={nic.name}>{nic.name}</h3>
                      <span class="secondary caption">{kindLabel(nic.kind)}</span>
                    </span>
                  </div>
                  <Badge tone={linkTone(nic.state)}>{linkLabel(nic.state)}</Badge>
                </div>
                <div>
                  {#if nic.kind === 'wifi'}
                    {@const sig = signalText(nic.signal)}
                    <div class="fact">
                      <span class="secondary">{t.netSignal}</span>
                      <span class="value num" data-testid="signal-{nic.name}">
                        {#if sig.value}
                          <span class="bars" aria-hidden="true" data-level={signalWord(nic.signal?.level_dbm ?? null) ?? 'none'}><i></i><i></i><i></i><i></i></span>
                          {sig.value}{#if sig.note}{' '}<span class="secondary">({sig.note})</span>{/if}
                        {:else}
                          <span class="secondary">{t.unavailableValue}</span>
                        {/if}
                      </span>
                    </div>
                  {/if}
                  <section class="fact" aria-label="{t.netAddresses} {nic.name}">
                    <span class="secondary">{t.netAddresses}</span>
                    <div class="value">
                      <ul class="addresses" data-testid="addresses-{nic.name}">
                        {#each addressesOf(nic) as address (address)}
                          <li class="address num">{address}</li>
                        {:else}
                          <li class="secondary">{t.netNoAddress}</li>
                        {/each}
                      </ul>
                      {#if hidden}<p class="secondary caption" data-testid="hidden-{nic.name}">{hidden}</p>{/if}
                    </div>
                  </section>
                  <div class="rest"><KeyValueList items={facts(nic)} lined /></div>
                </div>
                <PluginObjectActions object="network.interface" objectRef={nic.name} />
              </li>
            {/each}
          </ul>
        {/if}
      </div>

      <div class="card-grid">
        <PluginParts point="section" page="network" />
      </div>
    </div>
  {/if}
</div>

<style>
  .secondary {
    color: var(--color-text-secondary);
  }
  .stack-sm {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    min-width: 0;
  }
  .section {
    margin: var(--space-2) 0 0;
    font-size: var(--text-xs);
    font-weight: var(--weight-semibold);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--color-text-secondary);
  }
  .overview,
  .ifaces {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 19rem), 1fr));
    gap: var(--grid-gap);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .iface {
    align-content: start;
    padding: 0.875rem 1.125rem;
    background: var(--color-surface);
    border: 1px solid transparent;
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-card);
  }
  .ifaces[data-stale='true'] .iface > * {
    opacity: var(--opacity-stale);
  }
  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    min-width: 0;
  }
  .nic {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-width: 0;
  }
  .names h3 {
    font-size: var(--text-md);
  }
  .tile-icon {
    display: inline-flex;
    flex: none;
    padding: var(--space-2);
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
    border-radius: var(--radius-sm);
  }
  .names {
    display: grid;
    min-width: 0;
  }
  .fact {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0 var(--space-4);
    padding-block: 0.3125rem;
    font-size: var(--text-sm);
    line-height: var(--leading-snug);
    border-bottom: 1px solid var(--color-border);
  }
  .value {
    min-width: 0;
    margin-inline-start: auto;
    font-weight: var(--weight-medium);
    text-align: end;
  }
  .rest {
    padding-top: 0;
  }
  /* Four bars beside the signal value; the word and the number say the same. */
  .bars {
    display: inline-flex;
    align-items: flex-end;
    gap: 2px;
    margin-inline-end: var(--space-1);
  }
  .bars i {
    width: 3px;
    border-radius: 1px;
    background: var(--color-border);
  }
  .bars i:nth-child(1) { height: 4px; }
  .bars i:nth-child(2) { height: 6px; }
  .bars i:nth-child(3) { height: 9px; }
  .bars i:nth-child(4) { height: 11px; }
  .bars[data-level='weak'] i:nth-child(-n + 1),
  .bars[data-level='fair'] i:nth-child(-n + 3),
  .bars[data-level='good'] i {
    background: var(--color-success-border);
  }
  .figure {
    margin: 0;
    font-size: var(--text-2xl);
    font-weight: var(--weight-bold);
    letter-spacing: -0.02em;
    overflow-wrap: anywhere;
  }
  .rates {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(7rem, 1fr));
    gap: var(--space-3);
  }
  .addresses {
    display: grid;
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .address {
    overflow-wrap: anywhere;
  }
  .caption {
    margin: 0;
    font-size: var(--text-sm);
  }
  @media (forced-colors: active) {
    .iface {
      border-color: CanvasText;
    }
  }
</style>
