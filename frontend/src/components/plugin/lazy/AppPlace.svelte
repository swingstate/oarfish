<script lang="ts">
  import { onMount } from 'svelte';
  import Card from '../../Card.svelte';
  import { fetchOverview, type DriveList } from '../../../lib/drives';
  import { fmt, t } from '../../../lib/i18n';
  import { formatBytes } from '../../../lib/format';

  // Where the data of new apps goes (ADR 0019 A10): the system card or a drive
  // that is mounted below /mnt and holds owners. A drive that is not set up is
  // set up on the page Speicher.
  interface Props {
    /** The choice so far; null while nothing is chosen. */
    place: string | null;
    busy?: boolean;
    onchoose: (place: string) => void;
    oncancel?: () => void;
  }
  let { place, busy = false, onchoose, oncancel }: Props = $props();

  let drives = $state<DriveList | null>(null);
  let read = $state(false);
  let picked = $state<string | null>(null);

  onMount(async () => {
    const r = await fetchOverview();
    if (r.ok) drives = r.value.list;
    read = true;
  });

  const volumes = $derived(
    (drives ? [...drives.drives.flatMap((d) => d.volumes), ...drives.arrays.flatMap((a) => (a.volume ? [a.volume] : []))] : [])
      .filter((v) => /^\/mnt\/[a-z][a-z0-9]{0,10}$/.test(v.mount) && ['ext4', 'xfs', 'btrfs'].includes(v.fs) && !v.read_only)
      .map((v) => ({ name: v.mount.slice(5), size: v.size })),
  );
  // Without a choice the first drive is proposed, else the system card.
  const value = $derived(picked ?? place ?? volumes[0]?.name ?? '');
</script>

<Card id="apps-place" title={t.appsPlace}>
  {#if read}
    <fieldset>
      <legend class="secondary">{t.appsPlaceText}</legend>
      {#each volumes as v (v.name)}
        <label><input type="radio" name="apps-place" checked={value === v.name} onchange={() => (picked = v.name)} data-testid="apps-place-{v.name}" /> {fmt('appsPlaceDrive', { name: v.name, size: formatBytes(v.size) ?? '' })}</label>
      {/each}
      <label><input type="radio" name="apps-place" checked={value === ''} onchange={() => (picked = '')} data-testid="apps-place-system" /> {t.appsPlaceSystem}</label>
    </fieldset>
    {#if volumes.length === 0}
      <p data-testid="apps-place-none">{t.appsPlaceNoDrive}</p>
    {/if}
    <p><a href="#/storage">{t.appsPlaceSetup}</a></p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={() => onchoose(value)} data-testid="apps-place-save">{t.appsPlaceSave}</button>
      {#if oncancel}
        <button type="button" disabled={busy} onclick={oncancel}>{t.plgCancel}</button>
      {/if}
    </div>
  {/if}
</Card>

<style>
  fieldset {
    display: grid;
    gap: var(--space-2);
    border: 0;
    margin: 0;
    padding: 0;
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
