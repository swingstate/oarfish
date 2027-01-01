<script lang="ts">
  import type { DriveIO } from '../lib/metrics';
  import { onMount } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import Card from '../components/Card.svelte';
  import ConnectionIndicator from '../components/ConnectionIndicator.svelte';
  import DiagnosisCard from '../components/DiagnosisCard.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import PluginParts from '../components/plugin/PluginParts.svelte';
  import KeyValueList from '../components/KeyValueList.svelte';
  import Meter from '../components/Meter.svelte';
  import MetricValue from '../components/MetricValue.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { fetchDevice, formatMemory, type Device } from '../lib/device';
  import * as f from '../lib/format';
  import { fmt, has, msg, t } from '../lib/i18n';
  import { LiveSnapshot } from '../lib/live.svelte';
  import { cpuTemperature, memoryUsedPercent } from '../lib/metrics';
  import { fetchProcesses, type Process } from '../lib/processes';
  import { sensorName } from '../lib/sensors';
  import { tierTone, type KeyValueItem } from '../lib/ui';

  // The page Hardware (ORB-DET; docs/UI.md, "Hardware page"): the profile with a
  // drawing of the board, the hardware and the system, the load now (processor,
  // memory, busiest processes, drives) and the diagnostics closed below.
  // Read-only.

  // Drawn for Oarfish. A drawing is found by the id of the profile, which is its
  // file name; a board without its own gets the neutral one.
  const drawings = import.meta.glob<string>('../assets/boards/*.svg', { eager: true, query: '?no-inline', import: 'default' });
  const drawing = (id: string) => drawings[`../assets/boards/${id}.svg`] ?? drawings['../assets/boards/generic-arm64.svg'];
  // The threshold of the temperature alert (CPUTemperatureRelevantC, alerts.go).
  const hotCelsius = 70;
  const processMs = 3000;

  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let device = $state<Device | null>(null);
  let processes = $state<Process[] | null>(null);

  async function load() {
    phase = 'loading';
    const result = await fetchDevice();
    if (result.ok) {
      device = result.device;
      phase = 'ready';
    } else {
      phase = 'error';
    }
  }

  const live = new LiveSnapshot();
  onMount(() => {
    void load();
    const stop = live.start();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let gone = false;
    // The processes are read only while this page is open and visible.
    async function readProcesses() {
      if (!document.hidden) processes = await fetchProcesses();
      if (!gone) timer = setTimeout(readProcesses, processMs);
    }
    void readProcesses();
    return () => {
      gone = true;
      clearTimeout(timer);
      stop();
    };
  });
  const s = $derived(live.snapshot);

  const osName = (d: Device) =>
    d.os.pretty_name ?? (d.os.id ? `${d.os.id}${d.os.version_id ? ' ' + d.os.version_id : ''}` : null);

  const label = (prefix: string, value: string) => msg(has(prefix + value) ? prefix + value : prefix + 'unknown');

  const subtitle = $derived(
    device ? [device.hardware.model?.replace(/ Rev [\d.]+$/, ''), osName(device)].filter(Boolean).join(' · ') : undefined,
  );

  // Task N0: the installed memory comes from the board profile. Where it is
  // known, the row names it and the usable memory (MemTotal) as a note, and the
  // limitation says the size without "etwa". Where it is not known, the row
  // shows the usable memory and the limitation keeps "etwa".
  const installedMemory = (d: Device) => formatMemory(d.hardware.memory_installed_bytes ?? null);
  function memoryItem(d: Device) {
    const total = formatMemory(d.hardware.memory_total_bytes);
    const installed = installedMemory(d);
    if (installed === null) return { label: t.fieldMemory, value: total, placeholder: t.unknownValue, testid: 'memory' };
    return { label: t.fieldMemory, value: installed, note: total === null ? null : fmt('memUsableNote', { usable: total }), testid: 'memory' };
  }
  function limitationText(d: Device, key: string): string {
    const installed = installedMemory(d);
    if (key === 'memory_512mb' && installed !== null) return fmt('limitationMemoryInstalled', { installed });
    return msg('limitation.' + key);
  }

  // For example "4× Cortex-A53 · 1,0 GHz"; only the parts that were read.
  function cpuText(d: Device): string | null {
    const cores = s?.cpu.cores ?? null;
    const mhz = s?.cpu.frequency.max_mhz ?? null;
    const name = d.hardware.cpu_core ?? null;
    const first = cores === null ? name : name === null ? String(cores) : `${cores}× ${name}`;
    const clock = mhz === null ? null : mhz >= 1000 ? `${new Intl.NumberFormat('de-DE', { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(mhz / 1000)} GHz` : f.formatMHz(mhz);
    return [first, clock].filter(Boolean).join(' · ') || null;
  }

  const rootDisk = $derived(s?.storage.find((x) => x.mount_point === '/')?.disk || null);

  function temperature(d: Device): KeyValueItem {
    // The live value where it is there, else the one of the detection.
    const celsius = (s ? cpuTemperature(s) : null) ?? d.sensors.cpu_temperature_celsius;
    return {
      label: t.fieldCpuTemp,
      value: f.formatCelsius(celsius),
      note: celsius === null ? null : celsius < hotCelsius ? t.tempNormal : t.tempHigh,
      testid: 'cpu-temperature',
    };
  }

  function hardwareItems(d: Device): KeyValueItem[] {
    return [
      { label: t.fieldModel, value: d.hardware.model, placeholder: t.unknownValue },
      { label: t.fieldSoc, value: d.hardware.soc_family, placeholder: t.unknownValue },
      { label: t.fieldCpu, value: cpuText(d), placeholder: t.unknownValue, testid: 'cpu-model' },
      memoryItem(d),
      { label: t.fieldBootMedium, value: msg('bootMedium.' + d.boot_medium.type), note: rootDisk },
      temperature(d),
    ];
  }

  function systemItems(d: Device): KeyValueItem[] {
    return [
      { label: t.fieldOs, value: osName(d), placeholder: t.unknownValue },
      { label: t.fieldKernel, value: d.kernel.release, placeholder: t.unknownValue, mono: true },
      { label: t.fieldArch, value: d.hardware.arch },
      ...(s ? [{ label: t.sumUptime, value: f.formatUptime(s.uptime_seconds), placeholder: t.unknownValue, testid: 'uptime' }] : []),
    ];
  }

  // What the card above leaves out, for the diagnostics.
  function detected(d: Device): { label: string; value: string }[] {
    return [
      { label: t.fieldOsAdapter, value: `${label('adapter.', d.os.adapter)} (${label('adapterStatus.', d.os.adapter_status)})` },
      ...(d.hardware.vendor ? [{ label: t.fieldVendor, value: d.hardware.vendor }] : []),
      ...(d.hardware.revision_code ? [{ label: t.fieldRevision, value: d.hardware.revision_code }] : []),
    ];
  }

  // Step HW1: only what this hardware reports. "No undervoltage" is said only
  // where the profile names a voltage monitor, since a silent alarm proves nothing.
  const decimal = (n: number) => new Intl.NumberFormat('de-DE', { maximumFractionDigits: 2 }).format(n);
  const coolingItems = $derived.by((): KeyValueItem[] => {
    // With nothing but the processor's temperature, which the card above
    // already names, there is no card of its own.
    if (!s || (!(s.fans ?? []).length && s.temperatures.every((x) => x.cpu))) return [];
    const temps = s.temperatures.map((x) => ({ label: sensorName(x), value: f.formatCelsius(x.celsius), placeholder: t.unavailableValue, testid: 'sensor-' + x.id }));
    const fans = (s.fans ?? []).map((fan, i) => ({
      label: i === 0 ? t.fanLabel : `${t.fanLabel} ${i + 1}`,
      value:
        fan.rpm === null
          ? null
          : fan.rpm === 0
            ? t.fanStopped
            : [fmt('fanRpm', { rpm: fan.rpm }), fan.percent === null ? null : `${fan.percent} %`].filter(Boolean).join(' · '),
      placeholder: t.unavailableValue,
      note: fan.starts_at_celsius === null ? null : fmt('fanStartsAt', { temperature: f.formatCelsius(fan.starts_at_celsius) ?? '' }),
      testid: 'fan-' + fan.id,
    }));
    return [...temps, ...fans];
  });
  function powerItems(d: Device): KeyValueItem[] {
    const p = s?.power;
    if (!p) return [];
    const items: KeyValueItem[] = [];
    if (p.supply_max_milliamps !== null) {
      const amps = decimal(p.supply_max_milliamps / 1000);
      const needed = d.profile.supply_required_milliamps ?? 0;
      const note = p.supply_max_milliamps < needed ? fmt('psuWeak', { amps: decimal(needed / 1000) }) : null;
      items.push({ label: t.psuLabel, value: fmt('psuAmps', { amps }), note, warn: note !== null, testid: 'psu' });
    }
    if (p.undervoltage === true || (p.undervoltage === false && d.profile.sensors?.includes('undervoltage'))) {
      items.push({ label: t.undervoltageLabel, value: p.undervoltage ? t.undervoltageYes : t.undervoltageNo, warn: p.undervoltage, testid: 'undervoltage' });
    }
    if (p.clock_battery_millivolts !== null) {
      const mv = p.clock_battery_millivolts;
      items.push({ label: t.clockBatteryLabel, value: mv === 0 ? t.clockBatteryNone : `${decimal(mv / 1000)} V`, testid: 'clock-battery' });
    }
    return items;
  }

  const usedPercent = $derived(s ? memoryUsedPercent(s) : null);
  const bytes = (n: number | null | undefined) => f.formatBytes(n ?? null) ?? t.unavailableValue;
</script>

<PageHeader title={t.deviceTitle} {subtitle}>
  {#snippet aside()}<ConnectionIndicator state={live.conn} />{/snippet}
</PageHeader>

{#snippet rates(d: DriveIO)}
  <span class="caption num drive-rates">
    <span><span class="visually-hidden">{t.ioRead}</span><span aria-hidden="true">{t.ioRead.slice(0, 1)}</span> {f.formatRate(d.read_bytes_per_second) ?? '–'}</span>
    <span><span class="visually-hidden">{t.ioWrite}</span><span aria-hidden="true">{t.ioWrite.slice(0, 1)}</span> {f.formatRate(d.write_bytes_per_second) ?? '–'}</span>
  </span>
{/snippet}

{#if phase === 'loading'}
  <EmptyState icon="clock" title={t.deviceLoading} role="status" />
{:else if phase === 'error' || device === null}
  <EmptyState icon="warning" tone="warning" title={t.deviceError} description={t.deviceErrorHint} role="alert" data-state="unreachable">
    <button type="button" onclick={load}>{t.deviceReload}</button>
  </EmptyState>
{:else}
  {@const sup = device.support}
  <!-- Support levels that restrict something are explained in words; the others only on the badge. -->
  {@const explain = sup.tier !== 'verified' && sup.tier !== 'compatible'}
  <div class="stack">
    <Card id="board" title={t.boardHeading} plain>
      <div class="cols">
        <section class="part support" aria-labelledby="support-heading">
          <h3 class="overline" id="support-heading">{t.fieldProfile}</h3>
          <p class="profile">
            <span class="name num">{device.profile.id} {device.profile.version}</span>
            <Badge tone={tierTone(sup.tier)} data-testid="tier" title={msg(sup.explanation_key)}>{msg('tier.' + sup.tier)}</Badge>
          </p>
          <p class={explain ? 'hint' : 'visually-hidden'} data-testid="support-text" data-tier={sup.tier}>{msg(sup.explanation_key)}</p>
          <img
            class="board"
            src={drawing(device.profile.id)}
            alt={fmt('boardAlt', { name: device.hardware.model ?? device.profile.id })}
            data-testid="board-picture"
          />
        </section>
        <section class="part" aria-labelledby="hardware-heading">
          <h3 class="overline" id="hardware-heading">{t.hardwareHeading}</h3>
          <KeyValueList lined items={hardwareItems(device)} />
        </section>
        <section class="part" aria-labelledby="os-heading">
          <h3 class="overline" id="os-heading">{t.osHeading}</h3>
          <KeyValueList lined items={systemItems(device)} />
          {#if sup.limitations.length > 0}
            <h4 class="overline">{t.limitationsHeading}</h4>
            <ul class="limitations">
              {#each sup.limitations as key (key)}
                <li><Badge icon="info">{limitationText(device, key)}</Badge></li>
              {/each}
            </ul>
          {/if}
        </section>
      </div>
    </Card>

    {#if s}
      <section class="now" aria-labelledby="now-heading" data-testid="load-now">
        <h2 class="overline" id="now-heading">{t.loadNowHeading}</h2>
        <div class="tiles">
          <Card id="cpu" title={t.cpuHeading} icon="chip" stale={live.stale}>
            <p class="metric num" data-testid="cpu-usage">
              {#if s.cpu.usage_percent === null}{t.unavailableValue}{:else}<MetricValue text={f.formatPercent(s.cpu.usage_percent) ?? ''} />{/if}
            </p>
            <p class="caption" data-testid="cpu-load">
              {t.cpuLast} <b class="num">{s.cpu.load ? [s.cpu.load.one, s.cpu.load.five, s.cpu.load.fifteen].map(f.formatLoad).join(' · ') : t.unavailableValue}</b>
              {t.cpuPeriods}
            </p>
            {#if s.cpu.governor}
              <p class="caption" data-testid="cpu-governor">{t.cpuGovernor} <b>{s.cpu.governor}</b></p>
            {/if}
            {#if s.cpu.core_usage && s.cpu.core_usage.length > 0}
              <ul class="cores" data-testid="cores">
                {#each s.cpu.core_usage as usage, i (i)}
                  <li class="bar-row">
                    <span class="bar-label">{fmt('coreName', { n: i })}</span>
                    <Meter value={usage} label={fmt('coreName', { n: i })} />
                    <span class="bar-value num">{f.formatPercent(usage)}</span>
                  </li>
                {/each}
              </ul>
            {:else}
              <Meter value={s.cpu.usage_percent} label={t.cpuUsage} />
            {/if}
          </Card>
          <Card id="memory" title={t.memHeading} icon="memory" stale={live.stale}>
            <p class="metric num" data-testid="memory-used">
              {#if s.memory.used_bytes === null || s.memory.total_bytes === null}{t.unavailableValue}{:else}<MetricValue text={f.formatBytes(s.memory.used_bytes) ?? ''} /> <span class="of">{fmt('ofTotal', { total: f.formatBytes(s.memory.total_bytes) ?? '' })}</span>{/if}
            </p>
            <Meter value={usedPercent} label={t.memUsed} />
            {#if usedPercent !== null}<p class="caption">{fmt('memUsedPercent', { percent: f.formatPercent(usedPercent) ?? '' })}</p>{/if}
            <div class="bottom">
              <KeyValueList
                items={[
                  { label: t.memCache, value: bytes(s.memory.cached_bytes), mono: true, testid: 'cache' },
                  { label: t.memAvailable, value: bytes(s.memory.available_bytes), mono: true },
                  {
                    label: t.memSwapShort,
                    value: s.memory.swap_total_bytes
                      ? fmt('memUsedOf', { used: f.formatBytes(s.memory.swap_used_bytes) ?? t.unknownValue, total: f.formatBytes(s.memory.swap_total_bytes) ?? '' })
                      : t.memSwapNone,
                    mono: true,
                    testid: 'swap',
                  },
                ]}
              />
            </div>
          </Card>
          <Card id="processes" title={t.procHeading} icon="activity">
            {#if processes === null || processes.length === 0}
              <p class="caption" data-testid="processes-none">{t.procNone}</p>
            {:else}
              <table aria-labelledby="processes-heading" data-testid="processes">
                <thead>
                  <tr><th scope="col">{t.procName}</th><th scope="col">{t.procCpu}</th><th scope="col">{t.procRam}</th></tr>
                </thead>
                <tbody>
                  {#each processes as p, i (i)}
                    <tr>
                      <td class="proc">{p.name}</td>
                      <td class="num">{p.cpu_percent === null ? '–' : `${new Intl.NumberFormat('de-DE', { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(p.cpu_percent)} %`}</td>
                      <td class="num">{f.formatBytes(p.memory_bytes)}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            {/if}
          </Card>
          <Card id="disk-io" title={t.ioHeading} icon="drive" stale={live.stale}>
            {#if s.disk_io?.drives && s.disk_io.drives.length > 1}
              {@const io = s.disk_io}
              <!-- From four drives on one line each, with the rates of all drives below. -->
              {@const short = s.disk_io.drives.length > 3}
              <ul class="drives" class:short data-testid="io-drives">
                {#each s.disk_io.drives as d (d.name)}
                  <li>
                    <span class="bar-row">
                      <span class="bar-label">{d.name}</span>
                      <Meter value={d.busy_percent} label={`${t.ioLoad} ${d.name}`} />
                      <span class="bar-value num">{f.formatPercent(d.busy_percent) ?? '–'}</span>
                    </span>
                    {#if !short}
                      {@render rates(d)}
                    {/if}
                  </li>
                {/each}
              </ul>
              {#if short}
                <p class="caption num drive-rates bottom" data-testid="io-sum">
                  <span>{t.ioRead} {f.formatRate(io.read_bytes_per_second) ?? '–'}</span>
                  <span>{t.ioWrite} {f.formatRate(io.write_bytes_per_second) ?? '–'}</span>
                </p>
              {:else}
                <p class="caption bottom" aria-hidden="true">{t.ioRead} · {t.ioWrite}</p>
              {/if}
            {:else if s.disk_io}
              {@const io = s.disk_io}
              <dl class="rates">
                <div><dt>{t.ioRead}</dt><dd class="num" data-testid="io-read">{f.formatRate(io.read_bytes_per_second) ?? t.unavailableValue}</dd></div>
                <div><dt>{t.ioWrite}</dt><dd class="num" data-testid="io-write">{f.formatRate(io.write_bytes_per_second) ?? t.unavailableValue}</dd></div>
              </dl>
              <p class="bar-row">
                <span class="bar-label">{t.ioLoad}</span>
                <Meter value={io.busy_percent} label={t.ioLoad} />
                <span class="bar-value num">{f.formatPercent(io.busy_percent) ?? '–'}</span>
              </p>
              <div class="bottom">
                <KeyValueList
                  items={[
                    { label: t.ioRequests, value: new Intl.NumberFormat('de-DE', { notation: 'compact', maximumFractionDigits: 2 }).format(io.requests), mono: true },
                    {
                      label: t.ioLatency,
                      value: io.latency_ms === null ? '–' : fmt('ioMs', { value: new Intl.NumberFormat('de-DE', { maximumFractionDigits: 1 }).format(io.latency_ms) }),
                      mono: true,
                    },
                  ]}
                />
              </div>
            {:else}
              <p class="caption" data-testid="io-none">{t.unavailableValue}</p>
            {/if}
          </Card>
        </div>
      </section>
    {/if}

    {#if s && (coolingItems.length > 0 || powerItems(device).length > 0)}
      <section class="sensors" data-testid="sensors">
        {#if coolingItems.length > 0}
          <Card id="cooling" title={t.coolingHeading} icon="chip" stale={live.stale}>
            <KeyValueList lined items={coolingItems} />
          </Card>
        {/if}
        {#if powerItems(device).length > 0}
          <Card id="power" title={t.powerSupplyHeading} icon="activity" stale={live.stale}>
            <KeyValueList lined items={powerItems(device)} />
          </Card>
        {/if}
      </section>
    {/if}

    <DiagnosisCard
      capabilities={device.capabilities}
      matchedBy={device.profile.matched_by}
      facts={detected(device)}
    />
    <PluginParts point="section" page="device" />
  </div>
{/if}

<style>
  /* Three columns on a laptop, one below the other on a phone. */
  .cols {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-4) var(--space-6);
    padding-block: var(--space-1);
  }

  @media (min-width: 64rem) {
    .cols {
      grid-template-columns: 14.5rem minmax(0, 1fr) minmax(0, 1fr);
    }
  }

  /* Room for a longer profile name and its badge in one line. */
  @media (min-width: 80rem) {
    .cols {
      grid-template-columns: fit-content(18.5rem) minmax(0, 1fr) minmax(0, 1fr);
    }
  }

  .part {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    gap: var(--space-2);
    min-width: 0;
  }

  /* The drawing stands in the middle of what the profile line leaves. */
  .support {
    display: flex;
    flex-direction: column;
  }

  .profile {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1) var(--space-2);
  }

  .name {
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    overflow-wrap: anywhere;
  }

  /* The drawing has no background of its own, so it stands on the card in both themes. */
  .board {
    display: block;
    margin: auto;
    width: 100%;
    max-width: 12.6rem;
    max-height: 8.1rem;
    object-fit: contain;
  }

  .limitations {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
  }

  .now {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
  }

  /* Four in a row on a wide window, two on a laptop, one on a phone. */
  .tiles {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--grid-gap);
  }

  @media (min-width: 48rem) {
    .tiles {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }

  @media (min-width: 75rem) {
    .tiles {
      grid-template-columns: repeat(4, minmax(0, 1fr));
    }
  }

  .sensors {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-items: stretch;
    gap: var(--grid-gap);
  }

  @media (min-width: 48rem) {
    .sensors {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    /* A card alone takes the whole row. */
    .sensors > :global(:only-child) {
      grid-column: 1 / -1;
    }
  }

  .tiles :global(.card > .body) {
    display: flex;
    flex: 1;
    flex-direction: column;
  }

  .metric {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    column-gap: var(--space-1);
  }

  .of,
  .caption {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .caption {
    font-size: var(--text-xs);
  }

  .caption b {
    color: var(--color-text);
  }

  .bottom {
    margin-top: auto;
  }

  .cores {
    display: grid;
    gap: var(--space-2);
  }

  .drives {
    display: grid;
    gap: var(--space-3);
  }

  .drives.short {
    gap: var(--space-2);
  }

  .drives .bar-row {
    grid-template-columns: 4rem minmax(0, 1fr) 2.5rem;
  }

  .drives .bar-label {
    color: var(--color-text);
    font-weight: var(--weight-semibold);
    overflow-wrap: anywhere;
  }

  .drives .drive-rates {
    margin-top: var(--space-1);
  }

  .drive-rates {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0 var(--space-3);
  }

  .bar-row {
    display: grid;
    grid-template-columns: 3.25rem minmax(0, 1fr) 2.75rem;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--text-xs);
  }

  .bar-label {
    color: var(--color-text-secondary);
  }

  .bar-value {
    text-align: end;
    font-weight: var(--weight-semibold);
  }

  table {
    width: 100%;
    table-layout: fixed;
    border-collapse: collapse;
    font-size: var(--text-xs);
  }

  th,
  td {
    padding-block: var(--space-1);
    text-align: end;
    white-space: nowrap;
  }

  th {
    font-weight: var(--weight-semibold);
    color: var(--color-text-secondary);
  }

  th:first-child,
  td:first-child {
    width: 38%;
    text-align: start;
  }

  td {
    border-top: 1px solid var(--color-border);
    font-weight: var(--weight-semibold);
  }

  .proc {
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .rates {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-5);
  }

  .rates div {
    display: flex;
    flex-direction: column-reverse;
  }

  .rates dt {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .rates dd {
    margin: 0;
    font-size: var(--text-lg);
    font-weight: var(--weight-bold);
  }

  /* Laptop window (base.css): a smaller drawing and the cores in two columns. */
  @media (min-width: 60rem) and (max-height: 56rem) {
    .board {
      max-height: 5.5rem;
    }

    .cores {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: var(--space-1) var(--space-3);
    }

    .cores .bar-row {
      grid-template-columns: 2.75rem minmax(0, 1fr) 2.25rem;
      gap: var(--space-1);
    }
  }
</style>
