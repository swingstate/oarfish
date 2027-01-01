<script lang="ts">
  import { onMount } from 'svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { BACKUP_SUFFIX } from '../../../lib/backup';
  import { fetchListing, filesErrorText, joinPath, rootLabel, type Answer, type Listing } from '../../../lib/files.svelte';
  import { driveTitle, readDriveNames } from '../../../lib/driveNames.svelte';
  import { t } from '../../../lib/i18n';

  // A folder on a drive or a network share, or a backup file in one: chosen
  // from lists, never typed. The files of Oarfish read the folders, with their
  // rules (ADR 0022, B-5).
  interface Props {
    /** A file is chosen, not a folder. */
    files?: boolean;
    /** The chosen place; no root or no folder below it is no place yet. */
    onpick: (root: string, path: string) => void;
  }
  let { files = false, onpick }: Props = $props();

  // A backup goes to a drive; one may be read from wherever an earlier release
  // wrote it, too.
  const ROOTS = $derived(files ? ['home', 'media', 'mnt', 'srv'] : ['media', 'mnt']);

  let root = $state('');
  let path = $state('');
  let listing = $state<Listing | null>(null);
  let error = $state<string | null>(null);
  let picked = $state('');
  let turn = 0;
  onMount(() => {
    void readDriveNames();
    return () => void turn++;
  });

  const entries = $derived(
    (listing?.entries ?? []).filter((e) => e.kind === 'directory' || (files && e.kind === 'file' && e.name.endsWith(BACKUP_SUFFIX))),
  );

  async function open(r: string, p: string): Promise<void> {
    const mine = ++turn;
    root = r;
    path = p;
    picked = '';
    listing = null;
    error = null;
    onpick(files || p === '' ? '' : r, files || p === '' ? '' : p);
    if (r === '') return;
    const answer = await withAdmin<Answer<Listing>>(
      () => fetchListing(r, p, '', false),
      (x) => !x.ok && x.code === 'admin_required',
    );
    if (mine !== turn || answer === null) return;
    if (answer.ok) listing = answer.value;
    else error = filesErrorText(answer.code, answer.retryAfter);
  }

  function take(name: string): void {
    picked = name;
    onpick(root, joinPath(path, name));
  }

  const up = (): Promise<void> => (path === '' ? open('', '') : open(root, path.split('/').slice(0, -1).join('/')));
</script>

<div class="pick" data-testid="backup-place">
  <div class="at">
    <span class="path">{root === '' ? t.backupPlace : [rootLabel(root), ...(path ? path.split('/').map((part, i) => ((root === 'mnt' && i === 0 && driveTitle(part)) || part)) : [])].join(' / ')}</span>
    {#if root !== ''}<button type="button" onclick={() => void up()}>{t.appsBack}</button>{/if}
  </div>
  {#if root === ''}
    <ul>
      {#each ROOTS as id (id)}
        <li><button type="button" onclick={() => void open(id, '')}>{rootLabel(id)}</button></li>
      {/each}
    </ul>
  {:else if error}
    <p class="help" role="alert">{error}</p>
  {:else if listing === null}
    <p class="help">{t.ownPickLoading}</p>
  {:else if entries.length === 0}
    <p class="help">{files ? t.backupPlaceNoFile : t.ownPickEmpty}</p>
  {:else}
    <ul>
      {#each entries as e (e.name)}
        <li>
          {#if e.kind === 'directory'}
            <button type="button" onclick={() => void open(root, joinPath(path, e.name))}>{(root === 'mnt' && path === '' && driveTitle(e.name)) || `${e.name}/`}</button>
          {:else}
            <button type="button" aria-pressed={picked === e.name} onclick={() => take(e.name)}>{e.name}</button>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .pick {
    display: grid;
    gap: var(--space-2);
    padding: var(--space-3);
    background: var(--color-surface-muted);
    border-radius: var(--radius-md);
  }

  .at {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .path {
    min-width: 0;
    font-size: var(--text-sm);
    font-weight: var(--weight-medium);
    overflow-wrap: anywhere;
  }

  ul {
    display: grid;
    gap: var(--space-1);
    max-height: 10rem;
    margin: 0;
    padding: 0;
    overflow-y: auto;
    list-style: none;
  }

  li button {
    width: 100%;
    text-align: start;
    overflow-wrap: anywhere;
  }

  button[aria-pressed='true'] {
    font-weight: var(--weight-bold);
    border-color: var(--color-accent);
  }

  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }
</style>
