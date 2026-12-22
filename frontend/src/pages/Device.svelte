<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import Card from '../components/Card.svelte';
  import ConnectionIndicator from '../components/ConnectionIndicator.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import FoldCard from '../components/FoldCard.svelte';
  import HostCard from '../components/HostCard.svelte';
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
  import { tierTone, type KeyValueItem } from '../lib/ui';

  // The page Hardware (ORB-DET; docs/UI.md, "Hardware page"; VR1b): one card with
  // the profile, the hardware and the system, the load now from the live data
  // path of the Dashboard, and the technical lists closed below. Read-only.

  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let device = $state<Device | null>(null);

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
    return live.start();
  });
  const s = $derived(live.snapshot);

  const osName = (d: Device) =>
    d.os.pretty_name ?? (d.os.id ? `${d.os.id}${d.os.version_id ? ' ' + d.os.version_id : ''}` : null);

  const label = (prefix: string, value: string) => msg(has(prefix + value) ? prefix + value : prefix + 'unknown');

  // Task N0: the installed memory comes from the board profile. Where it is
  // known, the row names it and the usable memory (MemTotal) as a note, and the
  // limitation says the size without "etwa". Where it is not known, the row
  // shows the usable memory and the limitation keeps "etwa".
  const installedMemory = (d: Device) => formatMemory(d.hardware.memory_installed_bytes ?? null);
  function memoryItem(d: Device) {
    const total = formatMemory(d.hardware.memory_total_bytes);
    const installed = installedMemory(d);
    if (installed === null) return { label: t.fieldMemory, value: total, placeholder: t.unknownValue, mono: true, testid: 'memory' };
    return { label: t.fieldMemory, value: installed, note: total === null ? null : fmt('memUsableNote', { usable: total }), mono: true, testid: 'memory' };
  }
  function limitationText(d: Device, key: string): string {
    const installed = installedMemory(d);
    if (key === 'memory_512mb' && installed !== null) return fmt('limitationMemoryInstalled', { installed });
    return msg('limitation.' + key);
  }

  function hardwareItems(d: Device): KeyValueItem[] {
    return [
      { label: t.fieldModel, value: d.hardware.model, placeholder: t.unknownValue },
      { label: t.fieldVendor, value: d.hardware.vendor, placeholder: t.unknownValue },
      { label: t.fieldSoc, value: d.hardware.soc_family, placeholder: t.unknownValue },
      ...(d.hardware.revision_code ? [{ label: t.fieldRevision, value: d.hardware.revision_code, mono: true }] : []),
      memoryItem(d),
      { label: t.fieldBootMedium, value: msg('bootMedium.' + d.boot_medium.type) },
      // The live value where it is there, else the one of the detection.
      { label: t.fieldCpuTemp, value: f.formatCelsius((s ? cpuTemperature(s) : null) ?? d.sensors.cpu_temperature_celsius), mono: true, testid: 'cpu-temperature' },
    ];
  }

  function systemItems(d: Device): KeyValueItem[] {
    return [
      { label: t.fieldOs, value: osName(d), placeholder: t.unknownValue },
      { label: t.fieldOsAdapter, value: label('adapter.', d.os.adapter), note: label('adapterStatus.', d.os.adapter_status) },
      { label: t.fieldKernel, value: d.kernel.release, placeholder: t.unknownValue, mono: true },
      { label: t.fieldArch, value: d.hardware.arch },
      ...(s ? [{ label: t.sumUptime, value: f.formatUptime(s.uptime_seconds), placeholder: t.unknownValue, testid: 'uptime' }] : []),
    ];
  }
</script>

<PageHeader title={t.deviceTitle}>
  {#snippet aside()}<ConnectionIndicator state={live.conn} />{/snippet}
</PageHeader>

{#if phase === 'loading'}
  <EmptyState icon="clock" title={t.deviceLoading} role="status" />
{:else if phase === 'error' || device === null}
  <EmptyState icon="warning" tone="warning" title={t.deviceError} description={t.deviceErrorHint} role="alert" data-state="unreachable">
    <button type="button" onclick={load}>{t.deviceReload}</button>
  </EmptyState>
{:else}
  {@const sup = device.support}
  {@const available = device.capabilities.filter((c) => c.available).length}
  <div class="stack">
    <Card id="board" title={t.boardHeading} plain>
      <div class="cols">
        <section class="part" aria-labelledby="support-heading">
          <h3 class="overline" id="support-heading">{t.fieldProfile}</h3>
          <p class="profile"><span class="name num">{device.profile.id} {device.profile.version}</span> <Badge tone={tierTone(sup.tier)} data-testid="tier">{msg('tier.' + sup.tier)}</Badge></p>
          <p class="hint" data-testid="support-text" data-tier={sup.tier}>{msg(sup.explanation_key)}</p>
          {#if sup.limitations.length > 0}
            <h4 class="overline">{t.limitationsHeading}</h4>
            <ul class="limitations">
              {#each sup.limitations as key (key)}
                <li><Badge icon="info">{limitationText(device, key)}</Badge></li>
              {/each}
            </ul>
          {/if}
        </section>
        <section class="part" aria-labelledby="hardware-heading">
          <h3 class="overline" id="hardware-heading">{t.hardwareHeading}</h3>
          <KeyValueList lined items={hardwareItems(device)} />
        </section>
        <section class="part" aria-labelledby="os-heading">
          <h3 class="overline" id="os-heading">{t.osHeading}</h3>
          <KeyValueList lined items={systemItems(device)} />
        </section>
      </div>
    </Card>

    {#if s}
      <section class="now" aria-labelledby="now-heading" data-testid="load-now">
        <h2 class="overline" id="now-heading">{t.loadNowHeading}</h2>
        <div class="tiles">
          <Card id="cpu" title={t.cpuHeading} tile stale={live.stale}>
            <p class="metric num" data-testid="cpu-usage">
              {#if s.cpu.usage_percent === null}{t.unavailableValue}{:else}<MetricValue text={f.formatPercent(s.cpu.usage_percent) ?? ''} />{/if}
            </p>
            <Meter value={s.cpu.usage_percent} label={t.cpuUsage} />
            <KeyValueList
              items={[
                {
                  label: t.cpuLoadAll,
                  value: s.cpu.load ? [s.cpu.load.one, s.cpu.load.five, s.cpu.load.fifteen].map(f.formatLoad).join(' · ') : null,
                  mono: true,
                  testid: 'cpu-load',
                },
              ]}
            />
          </Card>
          <Card id="memory" title={t.memHeading} tile stale={live.stale}>
            <p class="metric num" data-testid="memory-used">
              {#if s.memory.used_bytes === null || s.memory.total_bytes === null}{t.unavailableValue}{:else}<MetricValue text={f.formatBytes(s.memory.used_bytes) ?? ''} /> <span class="of">{fmt('ofTotal', { total: f.formatBytes(s.memory.total_bytes) ?? '' })}</span>{/if}
            </p>
            <Meter value={memoryUsedPercent(s)} label={t.memUsed} />
            <KeyValueList
              items={[
                { label: t.memAvailable, value: f.formatBytes(s.memory.available_bytes), mono: true },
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
          </Card>
        </div>
      </section>
    {/if}

    <FoldCard id="capabilities" title={t.capabilitiesHeading}>
      {#snippet aside()}{fmt('capCount', { available, total: device!.capabilities.length })}{/snippet}
      <ul class="capabilities">
        {#each device.capabilities as cap (cap.id)}
          <li data-available={cap.available}>
            <span>{msg('capability.' + cap.id)}</span>
            {#if cap.available}
              <Badge tone="success" icon="success">{t.capAvailable}</Badge>
            {:else}
              <Badge tone="neutral">{t.capUnavailable}</Badge>
            {/if}
            <span class="source"><code>{cap.source}</code>{#if cap.reason}: {msg('capabilityReason.' + cap.reason)}{/if}</span>
          </li>
        {/each}
      </ul>
      <p class="hint">{t.fieldMatchedBy}: {msg('matchedBy.' + device.profile.matched_by)}</p>
    </FoldCard>
    <HostCard />
    <PluginParts point="section" page="device" />
  </div>
{/if}

<style>
  /* Three columns on a laptop, one below the other on a phone. */
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr));
    gap: var(--space-4) var(--space-6);
    padding-block: var(--space-1);
  }

  .part {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    gap: var(--space-2);
    min-width: 0;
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

  .limitations {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
  }

  h4 {
    margin-top: var(--space-1);
  }

  .now {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
  }

  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 15rem), 1fr));
    gap: var(--grid-gap);
  }

  .tiles :global(.tile > .body) {
    gap: var(--space-2);
  }

  .metric {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    column-gap: var(--space-1);
  }

  .of {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .capabilities {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 24rem), 1fr));
    column-gap: var(--space-6);
    font-size: var(--text-sm);
  }

  .capabilities li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0 var(--space-3);
    padding-block: var(--space-1);
    border-bottom: 1px solid var(--color-border);
  }

  .source {
    flex-basis: 100%;
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }
</style>
