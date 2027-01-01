<script lang="ts">
  import { onMount } from 'svelte';
  import { appName, appTemplate, imageSource, knownTemplate } from '../../../lib/appTemplates';
  import { formatBytes, formatDateTime } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import { testedText } from '../../../lib/appTested';
  import { fetchContainerSizes, type Container, type ContainerSize, type VerifiedApps } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';
  import Badge from '../../Badge.svelte';
  import Dialog from '../../Dialog.svelte';
  import AppContent from './AppContent.svelte';
  import KeyValueList from '../../KeyValueList.svelte';

  // Where an app keeps its data, what it takes and where it came from. The steps
  // stand in the list, but for those on the version before the last update.
  interface Props {
    id: string;
    plugin: string;
    engine: string;
    row: Container;
    /** Which apps were tested on this hardware. */
    verified?: VerifiedApps;
    address: (port: number, template?: string) => string;
    /** Set when the person may go back to the version before the last update. */
    onprevious?: (step: 'update_back' | 'update_forget', size: string | null) => void;
    onclose: () => void;
    /** When the app list was last checked. */
    checked?: string;
    /** The list is being checked; what the last look said. */
    searching?: boolean;
    searched?: string | null;
    onsearch?: () => void;
    /** Set when the person may update now. */
    onupdate?: () => void;
    /** Set when automatic updates can be switched on or off. */
    onauto?: (on: boolean) => void;
  }
  let { id, plugin, engine, row, verified, address, onprevious, onclose, checked, searching = false, searched = null, onsearch, onupdate, onauto }: Props = $props();

  // Oarfish measures the containers of Podman only.
  const measured = $derived(engine === 'podman');
  let size = $state<ContainerSize | null>(null);
  let measuring = $state(true);
  onMount(() => {
    if (!measured) return;
    void fetchContainerSizes(plugin).then((r) => {
      if (r.ok) size = r.value.find((s) => s.id === row.id) ?? null;
      measuring = false;
    });
  });

  const template = $derived(knownTemplate(row.template));
  const app = $derived(template ? appTemplate(template) : null);
  const bytes = (kib: number | undefined): string | null => (kib === undefined ? null : (formatBytes(kib * 1024) ?? null));
  const waiting = $derived(measuring ? t.appsMeasuring : undefined);
  const keepsData = $derived(app ? app.data : size?.folder !== undefined);

  const about = $derived<KeyValueItem[]>([
    ...(row.port ? [{ label: t.appsAddress, value: address(row.port, row.template), mono: true }] : []),
    ...(app && !app.data ? [{ label: t.appsPlace, value: t.appsDataNone }] : []),
    ...(measured && keepsData ? [{ label: t.appsPlace, value: size?.folder ?? null, placeholder: waiting, mono: true, testid: 'apps-folder' }] : []),
    ...(measured && keepsData ? [{ label: t.appsDetailData, value: bytes(size?.data_kib), placeholder: waiting, mono: true }] : []),
    ...(app ? [{ label: t.appsMemory, value: fmt('appsMemoryMost', { n: app.memoryMiB }) }] : []),
  ]);
  const before = $derived(bytes(size?.previous_kib));
  // "Current" only from a list that was really checked.
  const checkedAt = $derived(checked ? formatDateTime(checked) : null);
  const updateText = $derived(row.update ? t.appsUpdateThere : row.current && checkedAt ? fmt('appsUpdateNone', { time: checkedAt }) : checkedAt ? fmt('appsListChecked', { time: checkedAt }) : t.appsUpdateUnknown);
  const updates = $derived(measured && !!row.template && !row.own);
  // The mark holds for the listed version only, so an older one is not asked for.
  const listed = $derived(row.current ? row.template : undefined);
  const images = $derived<KeyValueItem[]>(
    // The template also names the second container; the digest is left out.
    (app ? app.images : [row.image.replace(/@sha256:[0-9a-f]+$/, '')]).flatMap((image) => {
      const named = /^[^/]+\.[^/]+\//.test(image);
      return [
        { label: t.appsImage, value: named ? image.slice(image.indexOf('/') + 1) : image, mono: true },
        ...(named ? [{ label: t.appsSource, value: imageSource(image) }] : []),
      ];
    }),
  );
  // What was measured of the image: the version its maker wrote into it.
  const facts = $derived<KeyValueItem[]>(
    measured
      ? [
          { label: t.appsVersion, value: size?.version || null, placeholder: waiting ?? t.appsVersionNone, mono: true },
          { label: t.appsImageSize, value: bytes(size?.image_kib ?? size?.app_kib), placeholder: waiting, mono: true },
        ]
      : [],
  );
</script>

<Dialog {id} title={appName(row)} {onclose} wide>
  {#if verified && row.template}
    <p class="help" data-testid="apps-tested">{#if listed && verified.apps[listed]}<Badge tone="success">{t.appsVerified}</Badge>{/if} {testedText(verified, listed)}</p>
  {/if}
  <div class="columns">
    <div>
      {#if about.length > 0}<KeyValueList lined items={about} />{/if}
      {#if row.template === 'safebucket'}
        <p class="help" data-testid="apps-safebucket-large">{t.appsSafebucketLarge}</p>
      {/if}
      {#if updates}
        <h3 class="overline">{t.appsUpdatesHeading}</h3>
        <p data-testid="apps-update-state">{updateText}</p>
        {#if searched}<p class="help" role="status">{searched}</p>{/if}
        {#if onupdate || onsearch}
          <div class="steps">
            {#if row.update && onupdate}<button type="button" class="primary" onclick={onupdate} data-testid="apps-details-update">{t.appsUpdate}</button>{/if}
            {#if onsearch}<button type="button" disabled={searching} onclick={onsearch} data-testid="apps-details-search">{searching ? t.monRunning : t.monRunNow}</button>{/if}
          </div>
        {/if}
        {#if onauto}
          <label class="auto">
            <input type="checkbox" checked={!!row.auto} onclick={(e) => { e.preventDefault(); onauto?.(!row.auto); }} data-testid="apps-auto" />
            <span>{t.appsAuto}</span>
          </label>
          <p class="help">{t.appsAutoText} <a href="#/activity/monitoring">{t.appsAutoSchedule}</a></p>
          {#if row.held}<p class="help" data-testid="apps-auto-held">{t.appsAutoHeld}</p>{/if}
        {/if}
      {/if}
    </div>
    <div>
      <h3 class="overline">{t.appsImageHeading}</h3>
      <KeyValueList lined items={[...images, ...facts]} />
      {#if row.previous}
        <h3 class="overline">{t.appsPrevious}</h3>
        <KeyValueList lined items={[{ label: t.appsPreviousSize, value: before && fmt('appsPreviousMost', { size: before }), placeholder: waiting, mono: true }]} />
        {#if onprevious}
          <div class="steps">
            <button type="button" onclick={() => onprevious('update_back', before)} data-testid="apps-back">{t.appsGoBack}</button>
            <button type="button" onclick={() => onprevious('update_forget', before)} data-testid="apps-forget">{t.appsForget}</button>
          </div>
        {/if}
      {/if}
    </div>
  </div>
  <AppContent {plugin} {engine} container={row.id} />
  <div class="buttons">
    {#if row.port && row.state === 'running'}
      <a class="open-button" href={address(row.port, row.template)} target="_blank" rel="noopener noreferrer" data-testid="apps-details-open">{t.appsOpen}</a>
    {/if}
    <button type="button" onclick={onclose} data-testid="apps-details-close">{t.appsDetailClose}</button>
  </div>
</Dialog>

<style>
  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .overline {
    margin-top: var(--space-3);
  }

  .columns {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 0 var(--space-4);
    align-items: start;
  }

  @media (min-width: 48rem) {
    .columns {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    }
  }

  .auto {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    margin-top: var(--space-3);
  }

  .steps {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-top: var(--space-3);
  }

  .buttons {
    display: flex;
    justify-content: end;
    gap: var(--space-2);
  }
</style>
