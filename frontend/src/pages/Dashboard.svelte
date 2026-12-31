<script lang="ts">
  import { sensorName } from '../lib/sensors';
  import { onMount } from 'svelte';
  import AlertList from '../components/AlertList.svelte';
  import Card from '../components/Card.svelte';
  import DashboardMore from '../components/DashboardMore.svelte';
  import ConnectionIndicator from '../components/ConnectionIndicator.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import KeyValueList from '../components/KeyValueList.svelte';
  import Meter from '../components/Meter.svelte';
  import MetricValue from '../components/MetricValue.svelte';
  import Notice from '../components/Notice.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { loadRenderer } from '../components/plugin/Lazy.svelte';
  import PluginParts from '../components/plugin/PluginParts.svelte';
  import { contributions } from '../lib/plugins.svelte';
  import Sparkline from '../components/Sparkline.svelte';
  import * as f from '../lib/format';
  import { fetchConnectivity, remoteAddress, remoteStateKey, remoteTone, type RemoteProvider } from '../lib/connectivity';
  import { fmt, has, msg, t } from '../lib/i18n';
  import {
    cpuTemperature,
    fetchMetrics,
    memoryUsedPercent,
    pushPoint,
    type Alert,
    type DeviceSummary,
    type History,
    type Snapshot,
    type Storage,
    type Temperature,
  } from '../lib/metrics';
  import { frontInterface } from '../lib/routing';
  import { frontAddress } from '../lib/network';
  import { fetchSession, sessionLost } from '../lib/session';
  import { MetricsStream, type StreamState } from '../lib/stream';
  import { seriesRange, tierTone, type KeyValueItem, type MeterLevel } from '../lib/ui';

  let snapshot = $state<Snapshot | null>(null);
  let device = $state<DeviceSummary | null>(null);
  let alerts = $state<Alert[]>([]);
  let cpuSeries = $state<(number | null)[]>([]);
  let memSeries = $state<(number | null)[]>([]);
  let tempSeries = $state<(number | null)[]>([]);
  // The mesh VPN plugins that provide remote access (null: none, or not readable). Asked again every half minute.
  // undefined: not asked yet; null: no answer.
  let mesh = $state<RemoteProvider[] | null | undefined>(undefined);
  let conn = $state<StreamState>('connecting');
  let loadFailed = $state(false);
  // The tab was hidden and no value has arrived since: what is shown is from before the pause.
  let afterPause = $state(false);

  // Not reactive: bookkeeping that decides which data wins.
  let lastAt = 0;
  let alertsFromStream = false;
  let historyFromStream = false;
  let loadingDevice = false;

  // The stream is open but silent, or broken.
  const troubled = $derived(snapshot !== null && (conn === 'stale' || conn === 'reconnecting'));
  // Old values are marked: the connection is troubled, or the tab was shown again and the stream has not
  // delivered a value yet (it is still opening, or open and about to send its first sample).
  const stale = $derived(troubled || (snapshot !== null && afterPause));
  // A statement about the present ("no alerts", "measuring") is only made while the stream is live and fresh.
  const live = $derived(conn === 'live' && !afterPause);

  function applySnapshot(s: Snapshot, fromStream: boolean): void {
    const at = Date.parse(s.collected_at);
    if (at <= lastAt) return; // an older reading must not replace a newer one
    lastAt = at;
    snapshot = s;
    if (fromStream) {
      cpuSeries = pushPoint(cpuSeries, s.cpu.usage_percent);
      memSeries = pushPoint(memSeries, memoryUsedPercent(s));
      tempSeries = pushPoint(tempSeries, cpuTemperature(s));
    }
  }

  function setHistory(h: History): void {
    cpuSeries = h.cpu_percent.slice(-60);
    memSeries = h.memory_used_percent.slice(-60);
    tempSeries = h.temperature_celsius.slice(-60);
  }

  async function load(): Promise<void> {
    if (loadingDevice) return;
    loadingDevice = true;
    loadFailed = false;
    const result = await fetchMetrics();
    loadingDevice = false;
    if (!result.ok) {
      loadFailed = true;
      return;
    }
    const m = result.metrics;
    device = m.device;
    applySnapshot(m, false);
    // The one-shot request is a fresh reading, unless the tab is hidden: then it will be old when the tab returns.
    if (conn !== 'paused') afterPause = false;
    if (!alertsFromStream) alerts = m.alerts;
    if (!historyFromStream) setHistory(m.history);
  }

  onMount(() => {
    const stream = new MetricsStream({
      onSnapshot: (s) => {
        afterPause = false;
        applySnapshot(s, true);
      },
      onAlerts: (a) => {
        alertsFromStream = true;
        alerts = a;
      },
      onHistory: (h) => {
        historyFromStream = true;
        setHistory(h);
      },
      onState: (s) => {
        conn = s;
        // Set when the tab is hidden (the visibility event itself, no timer): when it is shown again, the
        // old values are marked from the first frame on, until a value arrives.
        if (s === 'paused') afterPause = true;
        // The device summary only comes with the one-shot request; try again if it failed.
        if (s === 'live' && device === null) void load();
      },
      // The server ended the stream because the session ended (logout elsewhere,
      // expiry, a password change): back to the login page, no reconnect.
      onSessionEnded: () => sessionLost('expired'),
    }, {
      // Before reconnecting by hand after a refused stream: is the session still
      // there? A network error counts as yes (unstable Wi-Fi, ORB-NFR-014).
      checkSession: async () => {
        const r = await fetchSession();
        if (!r.ok || r.session.state === 'authenticated') return true;
        sessionLost(r.session.state === 'setup_required' ? 'setup_required' : 'expired');
        return false;
      },
    });
    stream.start();
    void load();
    // The mesh VPN state: read now and every half minute, only while the tab is shown (ORB-DASH-006).
    let gone = false;
    let timer: ReturnType<typeof setInterval> | undefined;
    const readMesh = () =>
      void fetchConnectivity().then((r) => {
        if (!gone) mesh = r;
      });
    const startMesh = () => {
      if (timer !== undefined || document.hidden) return;
      readMesh();
      timer = setInterval(readMesh, 30000);
    };
    const stopMesh = () => {
      clearInterval(timer);
      timer = undefined;
    };
    const onVisibility = () => (document.hidden ? stopMesh() : startMesh());
    document.addEventListener('visibilitychange', onVisibility);
    startMesh();
    return () => {
      gone = true;
      stopMesh();
      document.removeEventListener('visibilitychange', onVisibility);
      stream.stop();
    };
  });

  const or = (value: string | null | undefined, fallback: string = t.unknownValue) => value ?? fallback;
  const lastUpdate = $derived(snapshot ? f.formatClock(snapshot.collected_at) : null);

  const tempRange = $derived(seriesRange(tempSeries, { min: 20, max: 80 }));

  const lastOf = (series: (number | null)[]) => series.findLast((v) => v !== null) ?? null;
  const barLevel = (percent: number): MeterLevel => (percent > 95 ? 'critical' : percent > 85 ? 'relevant' : 'ok');

  // Texts for values the API names by key. A value this version does not know
  // gets the neutral wording, never a raw key and never a guess.
  const linkLabel = (state: string) => msg(has('linkState.' + state) ? 'linkState.' + state : 'linkState.unknown');
  const kindLabel = (kind: string) => msg(has('netKind.' + kind) ? 'netKind.' + kind : 'netKind.other');

  const cpuFrequency = (s: Snapshot): string | null => {
    const { current_mhz: now, max_mhz: max } = s.cpu.frequency;
    if (now === null) return null;
    if (max === null) return f.formatMHz(now);
    return fmt('cpuFreqOfMax', { current: f.formatMHz(now) ?? '', max: f.formatMHz(max) ?? '' });
  };

  // The card "Gerät": the facts of the device, and how it is connected.
  const deviceItems = (s: Snapshot, d: DeviceSummary | null): KeyValueItem[] => {
    return [
      { label: t.sumHost, value: s.hostname, placeholder: t.unknownValue, truncate: true, testid: 'hostname' },
      { label: t.sumBoard, value: d?.model ?? null, placeholder: t.unknownValue, note: d?.soc_family ?? null },
      { label: t.memHeading, value: f.formatInstalledMemory(s.memory.total_bytes), placeholder: t.unknownValue, testid: 'installed-memory' },
      { label: t.sumOs, value: d?.os_pretty_name ?? null, placeholder: t.unknownValue },
      { label: t.sumUptime, value: f.formatUptime(s.uptime_seconds), placeholder: t.unknownValue, testid: 'uptime' },
      {
        label: t.sumSupport,
        value: null,
        placeholder: t.unknownValue,
        badge: d?.support_tier ? { text: msg('tier.' + d.support_tier), tone: tierTone(d.support_tier), testid: 'tier' } : undefined,
      },
    ];
  };

  // The storage tile shows the system file system in big; the others follow in the same card.
  const systemDisk = (list: Storage[]) => list.find((d) => d.mount_point === '/') ?? list[0];
  // The temperature tile shows the processor sensor in big, else the first one.
  const mainSensor = (list: Temperature[]) => list.find((x) => x.cpu) ?? list[0];

  // The network tile: the interface that carries the default route, else the first one with a link.
  const activeInterface = (s: Snapshot) => {
    const via = frontInterface(s.routing);
    return s.network.find((n) => n.name === via) ?? s.network.find((n) => n.link_up) ?? null;
  };
  // The mesh VPN row exists only when a plugin provides one that is set up and readable; without it nothing is drawn.
  const meshProvider = $derived(
    (mesh ?? []).filter((p) => p.read === 'ok' && p.state !== undefined && p.state !== 'not_installed').sort((a, b) => Number(b.state === 'connected') - Number(a.state === 'connected'))[0] ?? null,
  );
  const meshItems = (p: RemoteProvider): KeyValueItem[] => [
    {
      label: t.netMesh,
      value: null,
      badge: { text: p.state === 'connected' ? t.netMeshActive : msg(remoteStateKey(p)), tone: remoteTone(p), testid: 'mesh-state' },
    },
    ...(p.state === 'connected' && remoteAddress(p) ? [{ label: t.netMeshAddress, value: remoteAddress(p), mono: true, testid: 'mesh-address' }] : []),
  ];
  // A mesh VPN plugin shows in the network tile, not as a card of its own. Plugin cards wait for the answer, so
  // that such a card never flashes up first.
  const meshIds = $derived((mesh ?? []).map((p) => p.id));
  // The containers plugin's card is the core's own, like its page Apps.
  const apps = $derived.by(() => {
    const found = contributions('page', (c) => c.view !== undefined).find(({ plugin }) => plugin.id === 'containers');
    return found?.c.view ? { plugin: found.plugin, view: found.c.view } : null;
  });
  // The publish plugin's card is the core's own, like its page (PUB2, D-C189).
  const publishing = $derived.by(() => {
    const found = contributions('page', (c) => c.view !== undefined).find(({ plugin }) => plugin.id === 'publish');
    return found?.c.view ? { plugin: found.plugin, view: found.c.view } : null;
  });
  const alertsTitle = $derived(alerts.length > 0 ? `${t.alertsHeading} (${alerts.length})` : t.alertsHeading);
</script>

<div class="dash-page" data-testid="dash-page">
<PageHeader title={t.dashboardTitle}>
  {#snippet aside()}<ConnectionIndicator state={conn} />{/snippet}
</PageHeader>

{#if snapshot === null}
  {#if loadFailed && (conn === 'reconnecting' || conn === 'stale')}
    <EmptyState icon="warning" tone="warning" title={t.dashboardLoadError} description={t.dashboardLoadErrorHint} data-state="unreachable">
      <button type="button" onclick={load}>{t.dashboardRetry}</button>
    </EmptyState>
  {:else}
    <EmptyState icon="clock" title={conn === 'connecting' ? t.dashboardLoading : t.connConnecting} titleTestid="dashboard-loading" />
  {/if}
{:else}
  {@const s = snapshot}
  <div class="stack dash-fit">
    {#if troubled}
      <Notice tone="warning" data-state={conn} data-testid="connection-notice">
        <p>{conn === 'reconnecting' ? t.connLost : t.connStale}</p>
        {#if lastUpdate}<p class="secondary">{fmt('connLastUpdate', { time: lastUpdate })}</p>{/if}
      </Notice>
    {/if}

    <div class="stack dashboard" class:quiet={alerts.length === 0} data-stale={stale} data-testid="dashboard">
      <!-- Without an alert there is no box (owner's wish). It stays in the page for a screen reader, so that the
           live region exists before the first alert and announces it. -->
      <div class="alerts-box" class:visually-hidden={alerts.length === 0} data-testid="alerts-box">
        <Card id="alerts" title={alertsTitle} {stale}>
          <AlertList {alerts} stale={!live} />
        </Card>
      </div>

      <div class="grid-box">
      <div class="tiles">
        <Card id="cpu" title={t.cpuHeading} tile {stale}>
          <p class="metric num" class:missing={s.cpu.usage_percent === null} data-testid="cpu-usage">
            {#if s.cpu.usage_percent === null}{t.unavailableValue}{:else}<MetricValue text={f.formatPercent(s.cpu.usage_percent) ?? ''} />{/if}
          </p>
          <div class="facts">
            <KeyValueList
              items={[
                { label: t.cpuLoad, value: s.cpu.load ? f.formatLoad(s.cpu.load.one) : null },
                { label: t.cpuFreq, value: cpuFrequency(s), testid: 'cpu-frequency' },
                s.temperatures.length === 0
                  ? { label: t.tempHeading, value: null, placeholder: t.tempNone, testid: 'no-sensors' }
                  : (() => {
                      const main = mainSensor(s.temperatures)!;
                      return {
                        label: t.tempHeading,
                        value: main.celsius === null ? null : f.formatCelsius(main.celsius),
                        placeholder: t.unavailableValue,
                        title: sensorName(main),
                        mono: true,
                        testid: 'temperature-' + main.id,
                      };
                    })(),
              ]}
            />
          </div>
          <details class="more">
            <summary title={t.technicalDetails}><span class="visually-hidden">{t.technicalDetails}</span></summary>
            <div class="details-body">
          <Sparkline
            values={cpuSeries}
            min={0}
            max={100}
            label={fmt('sparkCpu', { value: or(f.formatPercent(lastOf(cpuSeries)), t.unavailableValue) })}
          />
          {#if s.temperatures.length > 0}
            <Sparkline
              values={tempSeries}
              min={tempRange.min}
              max={tempRange.max}
              label={fmt('sparkTemperature', { value: or(f.formatCelsius(lastOf(tempSeries)), t.unavailableValue) })}
            />
            {#if s.temperatures.length > 1}
              <ul class="rows">
                {#each s.temperatures.filter((x) => x !== mainSensor(s.temperatures)) as sensor (sensor.id)}
                  <li class="line">
                    <span class="truncate" title={sensorName(sensor)}>{sensorName(sensor)}</span>
                    {#if sensor.celsius === null}
                      <strong class="secondary" data-testid="temperature-{sensor.id}">{t.unavailableValue}</strong>
                    {:else}
                      <strong class="num" data-testid="temperature-{sensor.id}">{f.formatCelsius(sensor.celsius)}</strong>
                    {/if}
                  </li>
                {/each}
              </ul>
            {/if}
            <KeyValueList
              items={s.temperatures.map((sensor): KeyValueItem => ({
                label: sensor.name,
                value: `${sensor.id}, ${msg(has('tempSource.' + sensor.source) ? 'tempSource.' + sensor.source : 'tempSource.hwmon')}`,
              }))}
            />
          {/if}
              <KeyValueList
                items={[
                  { label: t.cpuGovernor, value: s.cpu.governor },
                  { label: t.cpuCores, value: s.cpu.cores === null ? null : String(s.cpu.cores), placeholder: t.unknownValue, mono: true },
                  {
                    label: t.cpuLoadLong,
                    value: s.cpu.load ? `${f.formatLoad(s.cpu.load.five)} / ${f.formatLoad(s.cpu.load.fifteen)}` : null,
                    mono: true,
                  },
                ]}
              />
              {#if s.cpu.frequency.current_mhz === null}<p class="secondary">{t.cpuNoFreq}</p>{/if}
            </div>
          </details>
          <div class="graphs"><Meter value={s.cpu.usage_percent} label={t.cpuUsage} /></div>
        </Card>

        <Card id="memory" title={t.memHeading} tile {stale}>
          {#if s.memory.total_bytes === null || s.memory.used_bytes === null}
            <p class="metric missing" data-testid="memory-used">{t.unavailableValue}</p>
          {:else}
            <p class="metric num" data-testid="memory-used">
              <MetricValue text={fmt('memUsedOf', { used: f.formatBytes(s.memory.used_bytes) ?? '', total: f.formatBytes(s.memory.total_bytes) ?? '' })} />
            </p>
          {/if}
          <div class="facts">
            <KeyValueList
              items={[
                { label: t.memAvailable, value: f.formatBytes(s.memory.available_bytes) },
              ]}
            />
          </div>
          <details class="more">
            <summary title={t.technicalDetails}><span class="visually-hidden">{t.technicalDetails}</span></summary>
            <div class="details-body">
          <Sparkline
            values={memSeries}
            min={0}
            max={100}
            label={fmt('sparkMemory', { value: or(f.formatPercent(lastOf(memSeries)), t.unavailableValue) })}
          />
              <KeyValueList
                items={[
                {
                  label: t.memSwap,
                  testid: 'swap',
                  value:
                    s.memory.swap_total_bytes === null || s.memory.swap_used_bytes === null || s.memory.swap_total_bytes === 0
                      ? t.memSwapNone
                      : fmt('memUsedOf', { used: f.formatBytes(s.memory.swap_used_bytes) ?? '', total: f.formatBytes(s.memory.swap_total_bytes) ?? '' }),
                },
                ]}
              />
            </div>
          </details>
          <div class="graphs"><Meter value={s.memory.total_bytes === null || s.memory.used_bytes === null ? null : memoryUsedPercent(s)} label={t.memUsed} /></div>
        </Card>

        <Card id="storage" title={t.storageHeading} tile {stale}>
          {#if s.storage.length === 0}
            <EmptyState compact icon="info" title={t.storageNone} titleTestid="no-storage" />
          {:else}
            {@const main = systemDisk(s.storage)!}
            <div class="stack-sm main-disk" data-testid="storage-{main.mount_point}">
              <p class="metric num"><MetricValue text={f.formatPercent(main.used_percent) ?? ''} /></p>
              <p class="line caption">
                <strong class="truncate" title={main.mount_point}>{main.mount_point}</strong>
                <span class="secondary">
                  {fmt('storageUsedOf', { used: f.formatBytes(main.used_bytes) ?? '', total: f.formatBytes(main.total_bytes) ?? '' })}
                </span>
              </p>
              <Meter value={main.used_percent} level={barLevel(main.used_percent)} label="{t.storageHeading} {main.mount_point}" />
            </div>
            <details class="more">
              <summary title={t.technicalDetails}><span class="visually-hidden">{t.technicalDetails}</span></summary>
              <div class="details-body">
            {#if s.storage.length > 1}
              <ul class="rows others">
                {#each s.storage.filter((d) => d !== main) as disk (disk.mount_point)}
                  <li class="stack-sm" data-testid="storage-{disk.mount_point}">
                    <div class="line">
                      <strong class="truncate" title={disk.mount_point}>{disk.mount_point}</strong>
                      <span>{f.formatPercent(disk.used_percent)}</span>
                    </div>
                    <Meter value={disk.used_percent} level={barLevel(disk.used_percent)} label="{t.storageHeading} {disk.mount_point}" />
                    <span class="secondary caption">
                      {fmt('storageUsedOf', { used: f.formatBytes(disk.used_bytes) ?? '', total: f.formatBytes(disk.total_bytes) ?? '' })}
                    </span>
                  </li>
                {/each}
              </ul>
            {/if}
                {#each s.storage as disk (disk.mount_point)}
                  <KeyValueList
                    items={[
                      { label: t.storageFsType, value: disk.fs_type, title: disk.mount_point },
                      { label: t.storageFree, value: f.formatBytes(disk.available_bytes), mono: true },
                    ]}
                  />
                {/each}
              </div>
            </details>
          {/if}
        </Card>

        <Card id="network" title={t.netHeading} tile {stale}>
          {#if s.network.length === 0}
            <EmptyState compact icon="info" title={t.netNone} titleTestid="no-network" />
          {:else}
            {@const nic = activeInterface(s)}
            {#if nic === null}
              <p class="metric missing" data-testid="net-none">{linkLabel('down')}</p>
            {:else}
              <p class="metric num" data-testid="network-{nic.name}"><MetricValue text={kindLabel(nic.kind)} /></p>
              <div class="facts">
                <KeyValueList
                  items={[
                    { label: t.netInterface, value: nic.name, mono: true, title: nic.name, testid: 'net-interface' },
                    { label: t.netAddress, value: frontAddress(nic), placeholder: t.netNoAddress, mono: true, testid: 'net-address' },
                    ...(meshProvider ? meshItems(meshProvider) : []),
                  ]}
                />
              </div>
            {/if}
            <p class="card-link"><a href="#/network" data-testid="net-page-link">{t.netPageLink}</a></p>
          {/if}
        </Card>
      </div>
      </div>

      <div class="grid-box">
      <div class="pair">
        <!-- Cards of plugins (containers and apps, mesh VPN) come first, on the left, as in the mockup. The core
             draws nothing for them and works without them (contract 2.2). -->
        {#if apps}
          <!-- Nothing shows while the renderer loads, so the row does not jump twice. -->
          {#await loadRenderer() then m}<m.AppsCard plugin={apps.plugin} view={apps.view} />{:catch}<!-- no card -->{/await}
        {/if}
        {#if publishing}
          {#await loadRenderer() then m}<m.PublishCard plugin={publishing.plugin} view={publishing.view} />{:catch}<!-- no card -->{/await}
        {/if}
        {#if mesh !== undefined}<PluginParts point="dashboard.card" exclude={meshIds} />{/if}
        <Card id="device" title={t.deviceTitle} icon="device" {stale}>
          <KeyValueList items={deviceItems(s, device)} lined />
          <p class="card-link"><a href="#/hardware" data-testid="device-page-link">{t.sumDeviceLink}</a></p>
        </Card>
      </div>
      </div>

      <DashboardMore {stale} />
    </div>
  </div>
{/if}
</div>

<style>
  /* Window height: on a laptop-sized window the page fits without scrolling. The notices get a ceiling, the
     lower cards take what is left, and whatever does not fit scrolls inside its own box. The ceilings follow
     the window height (dvh), so a tall monitor gets bigger boxes. A window that is too low, or a narrow one
     (top bar layout), keeps the normal page scroll. */
  @media (min-width: 60rem) and (min-height: 36rem) {
    .dash-page {
      display: flex;
      flex-direction: column;
      /* The window minus the vertical padding of the main column (AppShell). */
      height: calc(100dvh - 2 * var(--space-4));
      min-height: 0;
    }

    .dash-page > :global(.page-header) {
      flex: none;
    }

    .dash-fit {
      flex: 1;
      min-height: 0;
      display: flex;
      flex-direction: column;
    }

    .dash-fit > :global(.notice) {
      flex: none;
    }

    .dashboard {
      flex: 1;
      min-height: 0;
      grid-template-rows: auto auto auto minmax(8.5rem, 1fr);
    }

    /* The hidden alerts box takes no row. */
    .dashboard.quiet {
      grid-template-rows: auto auto minmax(8.5rem, 1fr);
    }

    .dashboard :global(#alerts) {
      max-height: clamp(7rem, 26dvh, 24rem);
      min-height: 0;
    }

    .dashboard :global(#alerts > .body),
    .pair :global(.card > .body) {
      min-height: 0;
      overflow-y: auto;
      overscroll-behavior: contain;
    }

    .pair {
      /* On a tall monitor the cards stay as high as their content needs, up to this ceiling. */
      max-height: clamp(18rem, 46dvh, 32rem);
      grid-template-rows: minmax(0, 1fr);
      align-items: start;
    }

    .pair > :global(.card) {
      min-height: 0;
      max-height: 100%;
    }

    /* A wide monitor lets the dashboard use more of its width than other pages. */
    :global(.content:has(.dash-page)) {
      --content-max: 112rem;
    }
  }

  /* The columns follow the room of the content, not of the window: with or without the sidebar
     there are one, two or four tiles, and one or two cards below them. */
  .grid-box {
    container-type: inline-size;
  }

  .tiles,
  .pair {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--grid-gap);
  }

  @container (min-width: 34rem) {
    .tiles {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }

  @container (min-width: 58rem) {
    .tiles {
      grid-template-columns: repeat(4, minmax(0, 1fr));
    }

    /* Cards of plugins and apps stand to the left of the hardware card and are as high as it; a card alone takes
       the whole row. No selector counts the cards: they arrive after the first paint, and Safari kept the styles
       of the lone card then (:has with :nth-child), so the apps card stood above the hardware card. */
    .pair {
      display: flex;
      align-items: stretch;
      /* As high as the tallest card, not as high as the room below the tiles. */
      height: auto;
    }

    .pair > :global(.card) {
      flex: 1 1 0;
    }
  }

  /* A wide hardware card (no other card beside it) runs its rows in two columns, so it stays low. */
  .pair > :global([aria-labelledby='device-heading']) {
    container-type: inline-size;
  }

  @container (min-width: 44rem) {
    .pair :global([aria-labelledby='device-heading'] .kv) {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      column-gap: var(--space-6);
    }
  }

  .missing {
    font-size: var(--text-lg);
    font-weight: var(--weight-regular);
    font-family: var(--font-sans);
    color: var(--color-text-secondary);
  }

  .secondary {
    color: var(--color-text-secondary);
  }

  .caption {
    font-size: var(--text-sm);
  }

  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-3);
    min-width: 0;
  }

  .stack-sm {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    min-width: 0;
  }

  .details-body {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
    padding: var(--space-2) 0 var(--space-1);
  }

  /* The big number of a tile, then its caption, then the bar at the foot. */
  .metric {
    margin-top: var(--space-2);
    line-height: 1;
    overflow-wrap: anywhere;
  }

  .metric :global(.rest) {
    margin-top: var(--space-2);
    line-height: var(--leading-normal);
  }

  .facts,
  .tiles .caption {
    margin-top: var(--space-2);
    font-size: var(--text-sm);
    line-height: var(--leading-normal);
  }

  .facts :global(.kv) {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--space-3);
  }

  .facts :global(.row) {
    justify-content: flex-start;
    column-gap: var(--space-1);
  }

  .facts :global(dd) {
    text-align: start;
    font-weight: var(--weight-medium);
  }

  .graphs {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    margin-top: auto;
    padding-top: var(--space-2);
  }

  .main-disk {
    display: contents;
  }

  .main-disk .caption {
    justify-content: flex-start;
  }

  .main-disk :global(.meter) {
    order: 1;
    margin-top: auto;
  }

  .others {
    font-size: var(--text-sm);
  }

  /* The technical details of a tile open from a small control at its top right. */
  .more > summary {
    position: absolute;
    top: var(--space-3);
    right: var(--space-3);
    justify-content: center;
    min-width: var(--target-min);
    min-height: var(--target-min);
  }

  .more[open] {
    order: 2;
    margin-top: var(--space-2);
    font-size: var(--text-sm);
  }

  .card-link {
    margin-top: auto;
  }

  .card-link a {
    display: inline-flex;
    align-items: center;
    min-height: var(--target-min);
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    text-decoration: none;
  }

  .card-link a:hover {
    text-decoration: underline;
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    .tiles {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .tiles > :global(.card:has(details[open])) {
      grid-column: 1 / -1;
    }

    /* A tile holds the number, one fact and the bar; the rest is on the pages Hardware and Netzwerk. */
    .facts :global(.row:has([data-testid='cpu-frequency'])),
    .facts :global(.row:has([data-testid='net-interface'])),
    .facts :global(.row:first-child:not(:has([data-testid]))):not(:only-child) {
      display: none;
    }

    .facts,
    .tiles .caption {
      font-size: var(--text-xs);
    }

    .metric :global(.rest) {
      margin-top: var(--space-1);
      font-size: var(--text-xs);
    }

    /* The network page is one tap away in the navigation. */
    .tiles .card-link {
      display: none;
    }

    .more > summary {
      top: 0;
      right: 0;
    }
  }
</style>
