<script lang="ts">
  import { appTemplate, imageSource, knownTemplate } from '../../../lib/appTemplates';
  import { formatBytes, formatDateTime, formatPercent } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import type { Container, ContainerSize } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';
  import ActionRow from '../../ActionRow.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import Switch from '../../Switch.svelte';

  // The first tab of the window of an app: where it is, what it takes, what it
  // is made from, and its versions.
  interface Props {
    engine: string;
    row: Container;
    size: ContainerSize | null;
    measuring: boolean;
    address: string | null;
    checked?: string;
    searching: boolean;
    searched: string | null;
    onsearch?: () => void;
    onupdate?: () => void;
    onauto?: (on: boolean) => void;
    onprevious?: (step: 'update_back' | 'update_forget', size: string | null) => void;
  }
  let { engine, row, size, measuring, address, checked, searching, searched, onsearch, onupdate, onauto, onprevious }: Props = $props();

  // Oarfish measures the containers of Podman only.
  const measured = $derived(engine === 'podman');
  const template = $derived(knownTemplate(row.template));
  const app = $derived(template ? appTemplate(template) : null);
  const bytes = (kib: number | undefined): string | null => (kib === undefined ? null : (formatBytes(kib * 1024) ?? null));
  const waiting = $derived(measuring ? t.appsMeasuring : undefined);
  const keepsData = $derived(measured && (app ? app.data : size?.folder !== undefined));

  const about = $derived<KeyValueItem[]>([
    { label: t.appsAddress, value: address, placeholder: t.appsNone, mono: true },
    ...(keepsData
      ? [
          { label: t.appsPlace, value: size?.folder ?? null, placeholder: waiting, mono: true, testid: 'apps-folder' },
          { label: t.appsDetailData, value: bytes(size?.data_kib), placeholder: waiting, mono: true },
        ]
      : app
        ? [{ label: t.appsPlace, value: t.appsDataNone }]
        : []),
    ...(row.memory_kib !== undefined ? [{ label: t.appsMemoryNow, value: bytes(row.memory_kib), mono: true }] : []),
    ...(row.cpu_percent !== undefined ? [{ label: t.appsCpuNow, value: formatPercent(row.cpu_percent), mono: true }] : []),
  ]);

  // One line per image: an app can be made of several. The digest is left out.
  const images = $derived<KeyValueItem[]>([
    ...(app ? app.images : [row.image.replace(/@sha256:[0-9a-f]+$/, '')]).map((image) => {
      const named = /^[^/]+\.[^/]+\//.test(image);
      return { label: named ? image.slice(image.indexOf('/') + 1) : image, value: named ? imageSource(image) : '' };
    }),
    ...(measured
      ? [
          { label: t.appsVersion, value: size?.version || null, placeholder: waiting ?? t.appsVersionNone, mono: true },
          { label: t.appsImageSize, value: bytes(size?.image_kib ?? size?.app_kib), placeholder: waiting, mono: true },
        ]
      : []),
  ]);

  const before = $derived(bytes(size?.previous_kib));
  // "Current" only from a list that was really checked.
  const checkedAt = $derived(checked ? formatDateTime(checked) : null);
  const updateText = $derived(row.update ? t.appsUpdateThere : row.current && checkedAt ? fmt('appsUpdateNone', { time: checkedAt }) : checkedAt ? fmt('appsListChecked', { time: checkedAt }) : t.appsUpdateUnknown);
  const updates = $derived(measured && !!row.template && !row.own);
</script>

<div class="columns">
  <section>
    <h3 class="overline">{t.appsApp}</h3>
    <KeyValueList lined items={about} />
  </section>
  <section>
    <h3 class="overline">{t.appsImageHeading}</h3>
    <KeyValueList lined items={images} />
  </section>
</div>
{#if row.template === 'safebucket'}
  <p class="help" data-testid="apps-safebucket-large">{t.appsSafebucketLarge}</p>
{/if}
{#if updates || (row.own && onupdate) || row.previous}
  <section>
    <h3 class="overline">{t.appsUpdatesHeading}</h3>
    {#if updates}
      <div class="line">
        <p><span class="title">{t.appsVersion}</span><span class="help" data-testid="apps-update-state" role={searched ? 'status' : undefined}>{searched ?? updateText}</span></p>
        <span class="steps">
          {#if onsearch}<button type="button" disabled={searching} onclick={onsearch} data-testid="apps-details-search">{searching ? t.monRunning : t.monRunNow}</button>{/if}
          {#if row.update && onupdate}<button type="button" class="primary" onclick={onupdate} data-testid="apps-details-update">{t.appsUpdate}</button>{/if}
        </span>
      </div>
    {:else if row.own && onupdate}
      <ActionRow title={t.appsVersion} text={t.ownUpdateHint}>
        <button type="button" onclick={onupdate} data-testid="apps-details-update">{t.appsUpdate}</button>
      </ActionRow>
    {/if}
    {#if updates && onauto}
      <div class="line">
        <p>
          <span class="title">{t.appsAuto}</span>
          <span class="help">{t.appsAutoText} <a href="#/activity/monitoring">{t.appsAutoSchedule}</a></span>
          {#if row.held}<span class="help" data-testid="apps-auto-held">{t.appsAutoHeld}</span>{/if}
        </p>
        <Switch bare label={t.appsAuto} checked={!!row.auto} onchange={onauto} testid="apps-auto" />
      </div>
    {/if}
    {#if row.previous}
      <ActionRow title={t.appsPrevious} text={before ? fmt('appsPreviousSizeMost', { size: before }) : waiting}>
        {#if onprevious}
          <button type="button" onclick={() => onprevious('update_forget', before)} data-testid="apps-forget">{t.appsForget}</button>
          <button type="button" onclick={() => onprevious('update_back', before)} data-testid="apps-back">{t.appsGoBack}</button>
        {/if}
      </ActionRow>
    {/if}
  </section>
{/if}

<style>
  .columns {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-4) var(--space-6);
    align-items: start;
  }

  @media (min-width: 48rem) {
    .columns {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    }
  }

  .overline {
    padding-bottom: var(--space-1);
    border-bottom: 1px solid var(--color-border);
  }

  /* The heading has the line already. */
  section > .overline + :global(.action-row) {
    border-top: 0;
  }

  .line {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-4);
    padding: var(--space-2) 0;
  }

  .line + .line {
    border-top: 1px solid var(--color-border);
  }

  .line p {
    display: grid;
    min-width: 0;
  }

  .title {
    font-weight: var(--weight-semibold);
  }

  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .steps {
    display: flex;
    flex: none;
    gap: var(--space-2);
  }

  @media (max-width: 39.999rem) {
    section :global(.action-row) {
      flex-wrap: wrap;
    }

    section :global(.action-row .control) {
      flex-wrap: wrap;
      max-width: 100%;
    }
  }
</style>
