<script lang="ts">
  import { onMount } from 'svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import FormMessage from '../../FormMessage.svelte';
  import { appsFolder } from '../../../lib/appTemplates';
  import { driveTitles } from '../../../lib/driveNames.svelte';
  import { unreadableMounts } from '../../../lib/driveFaults';
  import { fetchOverview, type DriveList } from '../../../lib/drives';
  import { fmt, t } from '../../../lib/i18n';
  import { formatBytes } from '../../../lib/format';
  import { fetchMetrics, type Snapshot } from '../../../lib/metrics';

  // Where the data of new apps goes (ADR 0019 A10): the system drive or a drive
  // that is mounted below /mnt and holds owners. A drive that is not set up is
  // set up on the page Speicher. The folder has a fixed name and is shown.
  interface Props {
    id: string;
    /** The choice so far; null while nothing is chosen. */
    place: string | null;
    busy?: boolean;
    /** Why the last try was refused. */
    error?: string | null;
    onchoose: (place: string) => void;
    onclose: () => void;
  }
  let { id, place, busy = false, error = null, onchoose, onclose }: Props = $props();

  let drives = $state<DriveList | null>(null);
  let storage = $state<Snapshot['storage']>();
  // Drives that are mounted and do not answer; they are named, not offered.
  let dead = $state<Set<string>>(new Set());
  let read = $state(false);
  let picked = $state<string | null>(null);
  let auth = $state<ReturnType<typeof AdminField>>();

  onMount(async () => {
    const [r, m] = await Promise.all([fetchOverview(), fetchMetrics()]);
    if (r.ok) drives = r.value.list;
    if (m.ok) storage = m.metrics.storage;
    if (drives) dead = unreadableMounts(drives, m.ok ? m.metrics : null);
    read = true;
  });

  const at = (mount: string) => storage?.find((x) => x.mount_point === mount);
  function room(mount: string): string | null {
    const s = at(mount);
    return s?.total_bytes && s.available_bytes !== null ? fmt('appsPlaceRoom', { free: formatBytes(s.available_bytes) ?? '', size: formatBytes(s.total_bytes) ?? '' }) : null;
  }

  const titles = $derived(drives ? driveTitles(drives) : {});
  const volumes = $derived(
    (drives ? [...drives.drives.flatMap((d) => d.volumes), ...drives.arrays.flatMap((a) => (a.volume ? [a.volume] : []))] : [])
      .filter((v) => /^\/mnt\/[a-z][a-z0-9]{0,10}$/.test(v.mount) && ['ext4', 'xfs', 'btrfs'].includes(v.fs) && !v.read_only)
      .map((v) => ({ name: v.mount.slice(5), title: titles[v.mount.slice(5)] ?? v.mount.slice(5), room: room(v.mount) ?? formatBytes(v.size) ?? '', dead: dead.has(v.mount) })),
  );
  // Without a choice the first drive is proposed, else the system card.
  const usable = $derived(volumes.filter((v) => !v.dead));
  const value = $derived(picked ?? (volumes.some((v) => v.dead && v.name === place) ? null : place) ?? usable[0]?.name ?? '');
  const choices = $derived([...volumes, { name: '', title: at('/')?.disk?.startsWith('mmcblk') ? t.appsPlaceCard : t.appsPlaceSystem, room: room('/') ?? '', dead: false }]);
</script>

<Dialog {id} title={t.appsPlace} {busy} {onclose}>
  <p class="secondary">{t.appsPlaceText}</p>
  {#if read}
    <fieldset>
      <legend class="visually-hidden">{t.appsPlace}</legend>
      {#each choices as c (c.name)}
        <label class:dead={c.dead}>
          <input type="radio" name="apps-place" checked={value === c.name} disabled={c.dead || busy} onchange={() => (picked = c.name)} data-testid="apps-place-{c.name || 'system'}" />
          <span class="what">
            <span class="name">{c.title}</span>
            <span class="path">{appsFolder(c.name)}</span>
          </span>
          <span class="secondary room">{c.dead ? t.appsPlaceDead : c.room}</span>
        </label>
      {/each}
    </fieldset>
    {#if volumes.length === 0}
      <p class="secondary" data-testid="apps-place-none">{t.appsPlaceNoDrive}</p>
    {/if}
    <p><a href="#/storage">{t.appsPlaceSetup}</a></p>
    <AdminField bind:this={auth} />
    {#if error}<FormMessage tone="critical" testid="apps-place-error">{error}</FormMessage>{/if}
    <div class="buttons">
      <button type="button" class="primary" disabled={busy || value === place} onclick={async () => (await auth?.confirm()) !== false && onchoose(value)} data-testid="apps-place-save">{t.appsPlaceSave}</button>
      <button type="button" disabled={busy} onclick={onclose}>{t.plgCancel}</button>
    </div>
  {:else}
    <p class="secondary" role="status">{t.filesLoading}</p>
  {/if}
</Dialog>

<style>
  fieldset {
    display: grid;
    gap: var(--space-2);
    border: 0;
    margin: 0;
    padding: 0;
  }

  label {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-3);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  input {
    accent-color: var(--color-accent);
  }

  label:has(input:checked) {
    border-color: var(--color-accent);
  }

  .dead {
    opacity: 0.6;
  }

  .what {
    display: grid;
  }

  .name {
    font-weight: var(--weight-medium);
  }

  .path {
    font-family: var(--font-mono);
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    justify-content: end;
    gap: var(--space-2);
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }

  @media (max-width: 30rem) {
    label {
      grid-template-columns: auto minmax(0, 1fr);
      row-gap: 0;
    }

    .room {
      grid-column: 2;
    }
  }
</style>
