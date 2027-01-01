<script lang="ts">
  // The storage part of Monitoring (ADR 0031 M11, D-C202): grouped by the
  // hardware, each drive or array with the folders that live on it, so that a
  // full or failing drive names what it takes with it. The SMART values of each
  // drive open in a dialog. It reads the routes of the page Speicher and one
  // metrics snapshot; nothing here changes anything.
  import Dialog from '../../Dialog.svelte';
  import Icon from '../../Icon.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import { arrayName, detailItems, driveLine, fetchHealth, fetchOverview, levelText, kindText, sizeText, type Drive, type DriveArray, type DriveList, type Health } from '../../../lib/drives';
  import { fmt, t } from '../../../lib/i18n';
  import { fetchMetrics, type Snapshot } from '../../../lib/metrics';
  import type { MonitorHistory } from '../../../lib/monitor.svelte';

  interface Props {
    history: MonitorHistory | null;
    /** Changes after a check or a reload; the drives are then read again. */
    stamp: unknown;
    /** The mount points of the disk check, for when nothing else can be read. */
    volumes: [string, number][];
    /** The share from which a folder is filling up. */
    limit: number;
  }
  let { history, stamp, volumes, limit }: Props = $props();

  let list = $state.raw<DriveList | null>(null);
  let health = $state.raw<Health[]>([]);
  let snapshot = $state.raw<Snapshot | null>(null);
  let open = $state.raw<Drive | null>(null);

  $effect(() => {
    void stamp;
    void fetchOverview().then((r) => {
      if (r.ok) list = r.value.list;
    });
    void fetchHealth(false).then((r) => {
      if (r.ok) health = r.value;
    });
    void fetchMetrics().then((r) => {
      if (r.ok) snapshot = r.metrics;
    });
  });

  interface Folder {
    mount: string;
    percent: number | null;
    full: boolean;
  }
  interface Group {
    id: string;
    title: string;
    folders: Folder[];
    drives: Drive[];
    /** What is wrong, with the folders it takes with it; empty when nothing is. */
    problem: string;
  }

  const folder = (mount: string, percent: number | null): Folder => ({ mount, percent, full: percent !== null && percent >= limit });
  const healthOf = (name: string): Health | undefined => health.find((h) => h.name === name);
  const ailing = (d: Drive): boolean => d.state === 'failed' || healthOf(d.name)?.warning === true;

  /** The folders of one disk: from the live data, else the mounts the last look knows. */
  function foldersOf(disk: string, known: string[]): Folder[] {
    const live = (snapshot?.storage ?? []).filter((s) => s.disk === disk);
    if (live.length > 0) return live.map((s) => folder(s.mount_point, s.used_percent));
    return known.filter(Boolean).map((m) => folder(m, volumes.find(([v]) => v === m)?.[1] ?? null));
  }

  function told(problem: string, folders: Folder[]): string {
    if (!problem) return '';
    return `${problem} ${folders.length > 0 ? fmt('monAffected', { folders: folders.map((f) => f.mount).join(', ') }) : t.monAffectedNone}`;
  }

  function arrayGroup(a: DriveArray, drives: Drive[]): Group {
    const folders = foldersOf(a.name, [a.volume?.mount ?? '']);
    const members = drives.filter((d) => d.array === a.name || a.members.includes(d.name));
    const degraded = (snapshot?.arrays?.find((x) => x.name === a.name)?.degraded ?? a.degraded) > 0 || !a.active;
    const bad = members.filter(ailing).map((d) => d.name);
    const problem = degraded ? t.monArrayBroken : bad.length > 0 ? fmt('monDriveBad', { drives: bad.join(', ') }) : '';
    return { id: a.name, title: `${arrayName(a)} · ${levelText(a.level)} · ${sizeText(a.size)}`, folders, drives: members, problem: told(problem, folders) };
  }

  const groups = $derived.by<Group[]>(() => {
    if (!list) {
      // Without the list of drives: the disks of the live data, by name.
      const live = snapshot?.storage ?? [];
      const disks = [...new Set(live.map((s) => s.disk ?? ''))];
      if (live.length === 0) return volumes.length > 0 ? [{ id: 'all', title: '', folders: volumes.map(([m, p]) => folder(m, p)), drives: [], problem: '' }] : [];
      return disks.map((d) => ({ id: d || 'other', title: d, folders: live.filter((s) => (s.disk ?? '') === d).map((s) => folder(s.mount_point, s.used_percent)), drives: [], problem: '' }));
    }
    const drives = list.drives;
    const arrays = list.arrays.map((a) => arrayGroup(a, drives));
    const inArray = new Set(arrays.flatMap((g) => g.drives.map((d) => d.name)));
    const single = drives
      .filter((d) => !inArray.has(d.name))
      .map((d) => {
        const folders = foldersOf(d.name, d.volumes.map((v) => v.mount));
        const problem = ailing(d) ? fmt('monDriveBad', { drives: d.name }) : '';
        return { id: d.name, title: [d.name, kindText(d), d.size > 0 ? sizeText(d.size) : ''].filter(Boolean).join(' · '), folders, drives: [d], problem: told(problem, folders) };
      });
    return [...arrays, ...single];
  });

  const fullIn = (mount: string): string => {
    const days = history?.full_in_days[mount];
    return days === undefined ? '' : fmt('monFullIn', { n: days });
  };
</script>

<ul class="groups">
  {#each groups as g (g.id)}
    <li class="group" class:bad={g.problem !== '' || g.folders.some((f) => f.full)} data-testid="mon-drive-{g.id}">
      {#if g.title}
        <div class="head">
          <h3>{g.title}</h3>
          {#if g.drives.length === 1 && g.id === g.drives[0]?.name}
            <span class="secondary">{driveLine(g.drives[0], healthOf(g.id)).split(' · ').slice(2).join(' · ')}</span>
            <button type="button" class="smart" aria-label={fmt('monSmartFor', { name: g.id })} title={t.monSmart} onclick={() => (open = g.drives[0] ?? null)}><Icon name="search" /></button>
          {/if}
        </div>
      {/if}
      {#if g.problem}<p class="problem">{g.problem}</p>{/if}
      <ul class="folders">
        {#each g.folders as f (f.mount)}
          <li class:full={f.full}>
            <span class="mount num">{f.mount}</span>
            {#if f.percent !== null}
              <meter min="0" max="100" high={limit} value={f.percent} aria-label={f.mount}></meter>
              <span class="num">{fmt('monPercent', { n: Math.round(f.percent) })}</span>
            {/if}
            {#if f.full || fullIn(f.mount)}
              <span class="note">{[f.full ? t.monFillingUp : '', fullIn(f.mount)].filter(Boolean).join(', ')}</span>
            {/if}
          </li>
        {:else}
          <li class="secondary">{t.monNoFolders}</li>
        {/each}
      </ul>
      {#if g.drives.length > 0 && g.id !== g.drives[0]?.name}
        <ul class="members">
          {#each g.drives as d (d.name)}
            <li>
              <span>{d.name}</span>
              <span class="secondary">{driveLine(d, healthOf(d.name))}</span>
              <button type="button" class="smart" aria-label={fmt('monSmartFor', { name: d.name })} title={t.monSmart} onclick={() => (open = d)}><Icon name="search" /></button>
            </li>
          {/each}
        </ul>
      {/if}
    </li>
  {/each}
</ul>

{#if open}
  <Dialog id="mon-smart" title={fmt('monSmartTitle', { name: open.name })} onclose={() => (open = null)}>
    <KeyValueList lined items={detailItems(open, healthOf(open.name))} />
    {#if !healthOf(open.name)}<p class="secondary">{t.monSmartNone}</p>{/if}
    <div class="buttons"><button type="button" onclick={() => (open = null)}>{t.monClose}</button></div>
  </Dialog>
{/if}

<style>
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .group {
    border-top: 1px solid var(--color-border);
    padding-block: var(--space-1);
  }
  .group.bad {
    border-inline-start: 3px solid var(--color-critical-fg);
    padding-inline-start: var(--space-2);
  }
  .head,
  .folders li,
  .members li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0 var(--space-2);
  }
  h3 {
    margin: 0;
    font-size: var(--text-md);
    font-weight: var(--weight-semibold);
  }
  .smart {
    display: inline-grid;
    flex: none;
    place-items: center;
    width: 1.75rem;
    height: 1.75rem;
    min-height: 0;
    padding: 0;
    border-radius: 50%;
    margin-inline-start: auto;
  }
  @media (pointer: coarse) {
    .smart {
      width: var(--target-touch);
      height: var(--target-touch);
    }
  }
  .folders,
  .members {
    padding-inline-start: var(--space-3);
  }
  .mount {
    flex: 0 1 11rem;
    overflow-wrap: anywhere;
  }
  meter {
    width: 8rem;
    max-width: 100%;
  }
  .note,
  .problem,
  .full .mount {
    color: var(--color-critical-fg);
  }
  .note,
  .problem,
  .secondary,
  .members li {
    font-size: var(--text-sm);
  }
  .problem {
    margin: 0;
  }
  .secondary {
    color: var(--color-text-secondary);
  }
  .buttons {
    display: flex;
    justify-content: flex-end;
    margin-top: var(--space-3);
  }
</style>
