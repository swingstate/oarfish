<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import Card from '../components/Card.svelte';
  import ConnectionIndicator from '../components/ConnectionIndicator.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import Icon from '../components/Icon.svelte';
  import Meter from '../components/Meter.svelte';
  import Notice from '../components/Notice.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PluginParts from '../components/plugin/PluginParts.svelte';
  import PluginObjectActions from '../components/plugin/PluginObjectActions.svelte';
  import { fetchDevice, type Device } from '../lib/device';
  import * as f from '../lib/format';
  import { fmt, has, msg, t } from '../lib/i18n';
  import { LiveSnapshot } from '../lib/live.svelte';
    import { capacityLevel, capacityWarning, deviceText, mountKindNote, mountKindText, rootDisk, storageMarks } from '../lib/storage';
  import type { MeterLevel } from '../lib/ui';

  // Task ST1 (ORB-STO-001 to -003, the low-capacity part of -004, -005, -006;
  // docs/UI.md, "Storage page"). Read-only: no mount, no format, no health
  // value, no write-load hint. The live data path of the Dashboard; the boot
  // medium comes from the detection (GET /api/v1/device), read once.
  const live = new LiveSnapshot();
  let device = $state<Device | null>(null);
  onMount(() => {
    void fetchDevice().then((r) => {
      if (r.ok) device = r.device;
    });
    return live.start();
  });

  const s = $derived(live.snapshot);
  const lastUpdate = $derived(s ? f.formatClock(s.collected_at) : null);
  const root = $derived(s ? rootDisk(s.storage) : '');

  const meterLevel = (p: number): MeterLevel => {
    const l = capacityLevel(p);
    return l === 'critical' ? 'critical' : l === 'relevant' ? 'relevant' : 'ok';
  };

  const joined = (parts: (string | null | undefined)[]) => parts.filter(Boolean).join(' · ');
  const freeOf = (free: number | null, total: number | null) => (free === null || total === null ? null : fmt('stoFreeOf', { free: f.formatBytes(free) ?? '', total: f.formatBytes(total) ?? '' }));

  const medium = $derived(device ? msg(has('bootMedium.' + device.boot_medium.type) ? 'bootMedium.' + device.boot_medium.type : 'bootMedium.unknown') : t.unavailableValue);
</script>

<PageHeader title={t.storagePageTitle}>
  {#snippet aside()}<ConnectionIndicator state={live.conn} />{/snippet}
</PageHeader>

<div data-testid="storage-page">
  {#if s === null}
    {#if live.loadFailed && (live.conn === 'reconnecting' || live.conn === 'stale')}
      <EmptyState icon="warning" tone="warning" title={t.stoPageLoadError} description={t.stoPageLoadErrorHint} role="alert" data-state="load-error">
        <button type="button" onclick={() => void live.load()}>{t.dashboardRetry}</button>
      </EmptyState>
    {:else}
      <EmptyState icon="clock" title={t.stoPageLoading} role="status" data-state="loading" />
    {/if}
  {:else}
    <div class="stack">
      {#if live.troubled}
        <Notice tone="warning" data-state={live.conn} data-testid="connection-notice">
          <p>{live.conn === 'reconnecting' ? t.connLost : t.connStale}</p>
          {#if lastUpdate}<p class="secondary">{fmt('connLastUpdate', { time: lastUpdate })}</p>{/if}
        </Notice>
      {/if}

      <div class="cards" class:two={s.mounts && s.mounts.length > 0}>
        <Card id="filesystems" title={t.stoFsHeading} icon="drive" stale={live.stale} sub={fmt('stoBootMedium', { medium })} data-testid="filesystems">
          {#if s.storage.length === 0}
            <EmptyState compact icon="info" title={t.stoNone} titleTestid="no-filesystems" />
          {:else}
            <ul class="list">
              {#each s.storage as d (d.mount_point)}
                {@const warning = capacityWarning(d)}
                <li data-testid="fs-{d.mount_point}">
                  <div class="row">
                    <div class="what">
                      <div class="head">
                        <h3 class="mount num truncate" title={d.mount_point}>{d.mount_point}</h3>
                        {#each storageMarks(d, root) as mark (mark)}
                          <Badge tone="information" data-testid="mark-{d.mount_point}">{mark}</Badge>
                        {/each}
                      </div>
                      <p class="hint num"><span data-testid="device-{d.mount_point}">{deviceText(d)}</span> · {d.fs_type}</p>
                    </div>
                    <div class="use">
                      <p class="num percent">{f.formatPercent(d.used_percent)}</p>
                      <Meter value={d.used_percent} level={meterLevel(d.used_percent)} label="{t.stoUsed} {d.mount_point}" />
                      <p class="hint num" data-testid="free-{d.mount_point}">{freeOf(d.available_bytes, d.total_bytes) ?? t.unavailableValue}</p>
                    </div>
                  </div>
                  {#if warning}
                    <p class="warn" data-tone={warning.tone} data-testid="warning-{d.mount_point}"><Icon name={warning.tone === 'critical' ? 'critical' : 'warning'} /><span>{warning.text}</span></p>
                  {/if}
                  <PluginObjectActions object="storage.filesystem" objectRef={d.mount_point} />
                </li>
              {/each}
            </ul>
          {/if}
        </Card>

        {#if s.mounts && s.mounts.length > 0}
          <Card id="mounts" title={t.stoOtherHeading} icon="drive" stale={live.stale} data-testid="mounts">
            <ul class="list">
              {#each s.mounts as m (m.mount_point)}
                <li data-testid="mount-{m.mount_point}">
                  <div class="head">
                    <h3 class="mount num truncate" title={m.mount_point}>{m.mount_point}</h3>
                    <Badge data-testid="kind-{m.mount_point}">{mountKindText(m.kind)}</Badge>
                  </div>
                  <p class="hint num">{joined([m.fs_type, freeOf(m.available_bytes, m.total_bytes)])}</p>
                  {#if mountKindNote(m.kind)}<p class="hint" data-testid="kind-note-{m.mount_point}">{mountKindNote(m.kind)}</p>{/if}
                </li>
              {/each}
            </ul>
          </Card>
        {/if}
      </div>
      <PluginParts point="section" page="storage" />
    </div>
  {/if}
</div>

<style>
  /* Two cards side by side on a laptop, one below the other on a phone. */
  .cards {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--grid-gap);
  }

  @media (min-width: 75rem) {
    .two {
      grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr);
      align-items: start;
    }
  }

  .list > li {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-1);
    padding-block: var(--space-2);
  }

  .list > li + li {
    border-top: 1px solid var(--color-border);
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-1) var(--space-5);
  }

  .what {
    flex: 1 1 14rem;
    min-width: 0;
  }

  .use {
    display: grid;
    flex: 0 1 18rem;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: 0 var(--space-3);
    min-width: 0;
  }

  .use .percent {
    grid-column: 2;
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    text-align: end;
    min-width: 2.75rem;
  }

  .use > :global(.meter) {
    grid-column: 1;
    grid-row: 1;
  }

  .use .hint {
    grid-column: 1 / -1;
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0 var(--space-2);
    min-width: 0;
  }

  .mount {
    font-size: var(--text-md);
    font-weight: var(--weight-semibold);
  }

  .hint {
    overflow-wrap: anywhere;
  }

  .warn {
    display: flex;
    gap: var(--space-2);
    font-size: var(--text-sm);
    color: var(--color-warning-fg);
  }

  .warn[data-tone='critical'] {
    color: var(--color-critical-fg);
  }

  .secondary {
    margin: 0;
    color: var(--color-text-secondary);
  }
</style>
