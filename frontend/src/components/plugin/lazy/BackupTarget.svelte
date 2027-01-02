<script lang="ts">
  import { onMount } from 'svelte';
  import { BACKUP_FOLDER } from '../../../lib/backupPlace';
  import { driveText, readDriveNames } from '../../../lib/driveNames.svelte';
  import { fetchMounts, type Mounts } from '../../../lib/fileStorage';
  import { joinPath, placeText } from '../../../lib/files.svelte';
  import { loadUserLink, ownPlace } from '../../../lib/hardwareUser.svelte';
  import { fmt, t } from '../../../lib/i18n';
  import FormField from '../../FormField.svelte';
  import BackupPlace from './BackupPlace.svelte';

  // The drive and the name of the folder a backup is written to (ADR 0022,
  // B-5): the system drive, a drive or a share below /mnt, or any folder of a
  // removable or further drive.
  interface Props {
    busy?: boolean;
    folder: string;
    /** No root is no place yet; a null path is the own folder on the system drive. */
    onpick: (root: string, path: string | null) => void;
  }
  let { busy = false, folder = $bindable(), onpick }: Props = $props();
  folder ||= BACKUP_FOLDER;

  const SYSTEM = ':system';
  const OTHER = ':other';

  let mounts = $state<Mounts | null>(null);
  let read = $state(false);
  let home = $state<string | null>(null);
  let picked = $state('');
  let other = $state({ root: '', path: '' });

  onMount(async () => {
    const [m] = await Promise.all([fetchMounts(), loadUserLink(), readDriveNames()]);
    mounts = m;
    home = ownPlace()?.path ?? null;
    read = true;
    choose(drives[0] ?? SYSTEM);
  });

  const names = (list: { mount_point: string }[]): string[] => list.flatMap((m) => /^\/mnt\/([^/]+)$/.exec(m.mount_point)?.[1] ?? []);
  const drives = $derived(names(mounts?.storage ?? []));
  const shares = $derived(names(mounts?.other ?? []).filter((n) => !drives.includes(n)));
  const card = $derived(mounts?.storage.find((s) => s.mount_point === '/')?.disk?.startsWith('mmcblk') ?? false);

  function choose(value: string): void {
    picked = value;
    // The folder list starts anew when it is shown again, so nothing chosen in
    // it before may stay in force.
    if (value !== OTHER) other = { root: '', path: '' };
    if (value === SYSTEM) onpick('home', null);
    else if (value === OTHER) onpick(other.path === '' ? '' : other.root, other.path);
    else onpick('mnt', value);
  }

  const goesTo = $derived.by(() => {
    const name = folder.trim();
    if (picked === SYSTEM) return home === null ? `${t.backupHomeFolder}/${name}` : placeText('home', joinPath(home, name));
    if (picked === OTHER) return other.path === '' ? '' : placeText(other.root, joinPath(other.path, name));
    return placeText('mnt', joinPath(picked, name));
  });
</script>

{#if read}
  <div class="target" data-testid="backup-target">
    <div class="field">
      <label for="backup-drive">{t.backupDrive}</label>
      <span class="choose">
        <select id="backup-drive" value={picked} disabled={busy} onchange={(e) => choose(e.currentTarget.value)}>
          {#each drives as name (name)}<option value={name}>{driveText(name)}</option>{/each}
          <option value={SYSTEM}>{card ? t.appsPlaceCard : t.appsPlaceSystem}</option>
          {#each shares as name (name)}<option value={name}>{fmt('backupShare', { name })}</option>{/each}
          <option value={OTHER}>{t.backupOtherFolder}</option>
        </select>
      </span>
    </div>
    <FormField id="backup-folder" label={t.backupFolderName} autocomplete="off" disabled={busy} bind:value={folder} />
  </div>
  {#if picked === OTHER}
    <BackupPlace onpick={(root, path) => ((other = { root, path }), choose(OTHER))} />
  {/if}
  {#if goesTo}<p class="note">{fmt('backupGoesTo', { place: goesTo })}</p>{/if}
  {#if picked === SYSTEM}<p class="note">{card ? t.backupCardHint : t.backupSystemHint}</p>{/if}
{/if}

<style>
  .target {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr));
    gap: var(--space-2);
  }

  .field {
    display: grid;
    gap: var(--space-1);
    align-content: start;
  }

  label {
    font-weight: var(--weight-medium);
  }

  /* Safari keeps its own small control unless the look is switched off; the
     field then has the size of the folder name beside it. The chevron is drawn
     here. */
  .choose {
    position: relative;
    display: grid;
  }

  .choose::after {
    content: '';
    position: absolute;
    inset-block-start: 50%;
    inset-inline-end: var(--space-4);
    width: 0.4em;
    height: 0.4em;
    border-right: 2px solid currentColor;
    border-bottom: 2px solid currentColor;
    transform: translateY(-75%) rotate(45deg);
    pointer-events: none;
  }

  select {
    appearance: none;
    width: 100%;
    min-height: 2.5rem;
    padding: var(--space-2) var(--space-7) var(--space-2) var(--space-3);
    font: inherit;
    text-overflow: ellipsis;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  select:disabled {
    color: var(--color-text-disabled);
    background: var(--color-surface-muted);
  }

  /* Phone, as the fields (FormField). */
  @media (max-width: 39.999rem) {
    select {
      min-height: var(--target-touch);
      font-size: 1rem;
    }
  }

  .note {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }
</style>
