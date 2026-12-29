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
  let removingAll = $state(false);
  let busy = $state(false);
  // Images are deleted one request after the other; this is the one running.
  let step = $state<{ n: number; total: number; name: string } | null>(null);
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

  // Split images into used (referenced by an app or kept as previous) and unused.
  const usedImages = $derived((images ?? []).filter((img) => (img.used?.length ?? 0) > 0 || img.kept));
  const unusedImages = $derived((images ?? []).filter((img) => (img.used?.length ?? 0) === 0 && !img.kept));
  const unusedSize = $derived(unusedImages.reduce((sum, img) => sum + img.size_kib, 0) * 1024);
  const unusedSizeText = $derived(formatBytes(unusedSize) ?? '–');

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

  async function removeAll(): Promise<void> {
    busy = true;
    error = null;
    let failed = 0;
    // The list as it stood at the yes, so that the count does not move.
    const chosen = [...unusedImages];
    for (const [i, img] of chosen.entries()) {
      step = { n: i + 1, total: chosen.length, name: shortName(img) };
      const r = await withAdmin(
        () => removeContainerImage(plugin.id, img.id),
        (x) => !x.ok && x.code === 'admin_required',
      );
      if (r !== null && !r.ok) failed++;
    }
    busy = false;
    step = null;
    removingAll = false;
    if (failed > 0) error = fmt('appsImagesDeleteAllFailed', { count: String(failed) });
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
    {#if usedImages.length > 0}
      <h3 class="section-title">{t.appsImagesUsed}</h3>
      <ul>
        {#each usedImages as image (image.id)}
          {@const apps = users(image)}
          {@const update = apps.find((r) => r.update || r.own)}
          <li data-testid="image-row">
            <span class="what">
              <span class="name">{shortName(image)}</span>
              <span class="secondary">{[image.version, size(image)].filter(Boolean).join(' · ')}</span>
            </span>
            {#each apps as app (app.id)}<Badge tone="information">{appName(app)}</Badge>{/each}
            {#if image.kept}<Badge tone="neutral">{t.appsPrevious}</Badge>{/if}
            <span class="buttons">
              {#if update && onupdate}
                <button type="button" onclick={() => onupdate(update)} data-testid="image-update">{t.appsUpdate}</button>
              {/if}
            </span>
          </li>
        {/each}
      </ul>
    {/if}
    {#if unusedImages.length > 0}
      <div class="unused-header">
        <h3 class="section-title">{t.appsImagesUnusedSection}</h3>
        <button type="button" class="delete-all" disabled={busy} onclick={() => (removingAll = true)} data-testid="images-delete-all">
          {t.appsImagesDeleteAll}
        </button>
      </div>
      <ul>
        {#each unusedImages as image (image.id)}
          <li data-testid="image-row-unused">
            <span class="what">
              <span class="name">{shortName(image)}</span>
              <span class="secondary">{[image.version, size(image)].filter(Boolean).join(' · ')}</span>
            </span>
            <span class="buttons">
              <button type="button" disabled={busy} onclick={() => (removing = image)} data-testid="image-remove">{t.appsImageDelete}</button>
            </span>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
  {#if error}<Notice tone="critical" role="alert"><p>{error}</p></Notice>{/if}
</Card>

{#if removing}
  <Dialog id="image-remove-{plugin.id}" title={t.appsImageDelete} {busy} onclose={() => (removing = null)}>
    <p>{fmt('appsImageDeleteText', { name: shortName(removing), size: size(removing) })}</p>
    <AdminField bind:this={auth} />
    {#if busy}
      <div class="progress" role="status">
        <progress aria-label={t.appsImageDeleting}></progress>
        <p class="secondary">{t.appsImageDeleting}</p>
      </div>
    {/if}
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void remove()} data-testid="image-remove-confirm">{t.appsImageDelete}</button>
      <button type="button" disabled={busy} onclick={() => (removing = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if removingAll}
  <Dialog id="images-remove-all-{plugin.id}" title={t.appsImagesDeleteAll} {busy} onclose={() => (removingAll = false)}>
    <p>{fmt('appsImagesDeleteAllText', { count: String(step?.total ?? unusedImages.length), size: unusedSizeText })}</p>
    <AdminField bind:this={auth} />
    {#if step}
      <div class="progress" role="status" data-testid="images-progress">
        <progress max={step.total} value={step.n - 1} aria-label={t.appsImageDeleting}></progress>
        <p>{fmt('appsImagesDeleteStep', { n: String(step.n), total: String(step.total), name: step.name })}</p>
        <p class="secondary">{t.appsImagesKeepOpen}</p>
      </div>
    {/if}
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void removeAll()} data-testid="images-delete-all-confirm">{t.appsImagesDeleteAll}</button>
      <button type="button" disabled={busy} onclick={() => (removingAll = false)}>{t.plgCancel}</button>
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

  .progress {
    display: grid;
    gap: var(--space-1);
    overflow-wrap: anywhere;
  }

  .progress progress {
    width: 100%;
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

  .section-title {
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--color-text-secondary);
    margin: var(--space-4) 0 var(--space-2);
  }

  .section-title:first-of-type {
    margin-top: var(--space-2);
  }

  .unused-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    margin: var(--space-4) 0 var(--space-2);
  }

  .unused-header .section-title {
    margin: 0;
  }

  .delete-all {
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
    background: transparent;
    border: 1px solid var(--color-critical-border);
    padding: var(--space-1) var(--space-3);
    border-radius: var(--radius-sm);
    cursor: pointer;
  }

  .delete-all:hover:not(:disabled) {
    background: var(--color-critical-bg);
  }

  .delete-all:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
</style>
