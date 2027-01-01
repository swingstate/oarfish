<script lang="ts">
  import { onMount } from 'svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { driveTitle } from '../../../lib/driveNames.svelte';
  import Badge from '../../Badge.svelte';
  import { t } from '../../../lib/i18n';
  import { listFolders } from '../../../lib/ownContainer';

  // Chooses a folder of a drive for an own container (ADR 0023 D1a): from a
  // list, never typed. The drive itself cannot be chosen.
  interface Props {
    drive: string;
    path: string;
    /** The place of new folders from the settings; its drive is marked. */
    standard: string;
    errorText: (code: string) => string;
    onpick: (drive: string, path: string) => void;
  }
  let { drive, path, standard, errorText, onpick }: Props = $props();

  let names = $state<string[] | null>(null);
  let error = $state<string | null>(null);
  let alive = true;
  onMount(() => {
    void open(drive, path);
    return () => (alive = false);
  });

  async function open(d: string, p: string): Promise<void> {
    names = null;
    error = null;
    const r = await withAdmin(
      () => listFolders(d, p),
      (x) => !x.ok && x.code === 'admin_required',
    );
    if (!alive) return;
    onpick(d, p);
    if (r === null) names = [];
    else if (r.ok) names = r.value;
    else {
      names = [];
      error = errorText(r.code);
    }
  }
  const up = (): Promise<void> => (path === '' ? open('', '') : open(drive, path.split('/').slice(0, -1).join('/')));
</script>

<div class="pick" data-testid="own-pick">
  {#if drive === ''}
    <span class="strong">{t.ownPickDrive}</span>
  {:else}
    <dl>
      <dt>{t.ownPickDriveLabel}</dt>
      <dd>
        <span class="strong">{driveTitle(drive) ?? drive}</span>
        {#if drive === standard}<Badge tone="neutral">{t.ownPlaceDefault}</Badge>{/if}
      </dd>
      <dd><button type="button" onclick={() => void open('', '')} data-testid="own-pick-drive">{t.ownPickOtherDrive}</button></dd>
      <dt>{t.ownPickFolderLabel}</dt>
      <dd data-testid="own-pick-path">
        {#if path === ''}<span class="help">{t.ownPickNone}</span>{:else}<span class="strong">{path.split('/').join(' / ')}</span>{/if}
      </dd>
      <dd>{#if path !== ''}<button type="button" onclick={() => void up()} data-testid="own-pick-up">{t.ownPickUp}</button>{/if}</dd>
    </dl>
  {/if}
  {#if names === null}
    <p class="help">{t.ownPickLoading}</p>
  {:else if error}
    <p class="help" role="alert">{error}</p>
  {:else if names.length === 0}
    <p class="help">{drive === '' ? t.ownPickNoDrive : t.ownPickEmpty}</p>
  {:else}
    <ul>
      {#each names as name (name)}
        <li><button type="button" onclick={() => void (drive === '' ? open(name, '') : open(drive, path === '' ? name : `${path}/${name}`))}>{(drive === '' && driveTitle(name)) || name}</button></li>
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

  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--space-2) var(--space-3);
    margin: 0;
  }

  dt {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  dd {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    min-width: 0;
    margin: 0;
    overflow-wrap: anywhere;
  }

  .strong {
    font-weight: var(--weight-medium);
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

  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }
</style>
