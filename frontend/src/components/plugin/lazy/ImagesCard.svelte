<script lang="ts">
  import { untrack } from 'svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { appName } from '../../../lib/appTemplates';
  import { formatBytes } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import { fetchContainerImages, removeContainerImage, type Container, type ContainerImage, type PluginEntry } from '../../../lib/plugins.svelte';
  import { systemPlaceText } from '../../../lib/systemDrive.svelte';
  import Badge from '../../Badge.svelte';
  import Card from '../../Card.svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import Notice from '../../Notice.svelte';

  // The images Podman keeps (ADR 0019 A19): who uses each, what it takes. An
  // image nothing needs can be deleted; updating one is updating its app.
  interface Props {
    plugin: PluginEntry;
    rows: Container[];
    errorText: (code: string) => string;
    /** Set while apps can be updated. */
    onupdate?: (row: Container) => void;
  }
  let { plugin, rows, errorText, onupdate }: Props = $props();

  // Podman's store in the home of the engine's user, the same on every hardware.
  const folder = '/var/lib/oarfish-containers/.local/share/containers/storage';

  let images = $state<ContainerImage[] | null>(null);
  let removing = $state<ContainerImage | null>(null);
  let busy = $state(false);
  let error = $state<string | null>(null);
  // A list that cannot be read is said quietly in the card, not as an alert.
  let unread = $state<string | null>(null);

  async function load(): Promise<void> {
    const r = await fetchContainerImages(plugin.id);
    unread = r.ok ? null : errorText(r.code);
    if (r.ok) images = r.value;
  }

  // Read again when an app came, went or changed its version.
  const versions = $derived(rows.map((r) => `${r.id} ${r.previous ?? ''}`).sort().join());
  $effect(() => {
    void versions;
    untrack(() => void load());
  });

  const users = (image: ContainerImage): Container[] => rows.filter((r) => (image.used ?? []).some((id) => id === r.id || id === r.part_id || r.part_ids?.includes(id)));
  // The repository without its registry, for example "library/nginx:latest".
  const shortName = (image: ContainerImage): string => (image.name ? image.name.replace(/^[^/]+\.[^/]+\//, '') : image.id.slice(0, 12));
  const size = (image: ContainerImage): string => formatBytes(image.size_kib * 1024) ?? '–';

  async function remove(): Promise<void> {
    const id = removing!.id;
    busy = true;
    error = null;
    const r = await withAdmin(
      () => removeContainerImage(plugin.id, id),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    removing = null;
    if (r !== null && !r.ok) error = errorText(r.code);
    await load();
  }
  let auth = $state<ReturnType<typeof AdminField>>();
</script>

<Card id="apps-images" wide title={t.appsImages} sub={fmt('appsImagesAt', { place: systemPlaceText() })}>
  <p class="folder"><code>{folder}</code></p>
  {#if images === null}
    <p class="secondary" role="status">{unread ?? t.appsImagesReading}</p>
  {:else if images.length === 0}
    <p class="secondary">{t.appsImagesNone}</p>
  {:else}
    <ul>
      {#each images as image (image.id)}
        {@const apps = users(image)}
        {@const update = apps.find((r) => r.update || r.own)}
        <li data-testid="image-row">
          <span class="what">
            <span class="name">{shortName(image)}</span>
            <span class="secondary">{[image.version, size(image)].filter(Boolean).join(' · ')}</span>
          </span>
          {#each apps as app (app.id)}<Badge tone="information">{appName(app)}</Badge>{/each}
          {#if image.kept}<Badge tone="neutral">{t.appsPrevious}</Badge>{:else if !image.used?.length}<Badge tone="warning">{t.appsImageUnused}</Badge>{/if}
          <span class="buttons">
            {#if update && onupdate}
              <button type="button" onclick={() => onupdate(update)} data-testid="image-update">{t.appsUpdate}</button>
            {/if}
            {#if !image.kept && !image.used?.length}
              <button type="button" disabled={busy} onclick={() => (removing = image)} data-testid="image-remove">{t.appsImageDelete}</button>
            {/if}
          </span>
        </li>
      {/each}
    </ul>
  {/if}
  {#if error}<Notice tone="critical" role="alert"><p>{error}</p></Notice>{/if}
</Card>

{#if removing}
  <Dialog id="image-remove-{plugin.id}" title={t.appsImageDelete} {busy} onclose={() => (removing = null)}>
    <p>{fmt('appsImageDeleteText', { name: shortName(removing), size: size(removing) })}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void remove()} data-testid="image-remove-confirm">{t.appsImageDelete}</button>
      <button type="button" disabled={busy} onclick={() => (removing = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
    padding: var(--space-2) 0;
  }

  li + li {
    border-top: 1px solid var(--color-border);
  }

  .what {
    display: flex;
    flex: 1 1 16rem;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-1) var(--space-3);
    min-width: 0;
  }

  .name {
    font-weight: var(--weight-semibold);
    overflow-wrap: anywhere;
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .folder {
    margin: 0;
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
