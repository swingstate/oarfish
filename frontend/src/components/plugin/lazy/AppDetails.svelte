<script lang="ts">
  import { onMount } from 'svelte';
  import { appTemplate, imageSource, knownTemplate } from '../../../lib/appTemplates';
  import { formatBytes } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import { fetchContainerSizes, type Container, type ContainerSize } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';
  import Dialog from '../../Dialog.svelte';
  import KeyValueList from '../../KeyValueList.svelte';

  // Where an app keeps its data, what it takes and where it came from. It only
  // reads; the steps stand in the list.
  interface Props {
    id: string;
    plugin: string;
    engine: string;
    row: Container;
    address: (port: number, template?: string) => string;
    onclose: () => void;
  }
  let { id, plugin, engine, row, address, onclose }: Props = $props();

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
    ...(measured ? [{ label: t.appsDetailApp, value: bytes(size?.app_kib), placeholder: waiting, mono: true }] : []),
    ...(measured && keepsData ? [{ label: t.appsDetailData, value: bytes(size?.data_kib), placeholder: waiting, mono: true }] : []),
    ...(app ? [{ label: t.appsMemory, value: fmt('appsMemoryMost', { n: app.memoryMiB }) }] : []),
  ]);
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
</script>

<Dialog {id} title={app?.name ?? row.own ?? (row.name || row.id.slice(0, 12))} {onclose} medium>
  {#if about.length > 0}<KeyValueList lined items={about} />{/if}
  <h3 class="overline">{t.appsImageHeading}</h3>
  <KeyValueList lined items={images} />
  <div class="buttons"><button type="button" onclick={onclose} data-testid="apps-details-close">{t.appsDetailClose}</button></div>
</Dialog>

<style>
  .overline {
    margin-top: var(--space-3);
  }

  .buttons {
    display: flex;
    justify-content: end;
  }
</style>
