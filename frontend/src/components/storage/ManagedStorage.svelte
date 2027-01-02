<script lang="ts">
  import { untrack } from 'svelte';
  import { onMount } from 'svelte';
  import { withAdmin } from '../../lib/admin.svelte';
  import {
    arrayName,
    drivesErrorText, checkText,
    fetchHealth,
    fetchOperation,
    fetchOverview,
    liveArray,
    placeOfDrive,
    sizeText,
    startChange,
    usable,
    useOfDisk,
    type Answer,
    type Change,
    type Drive,
    type DriveArray,
    type DriveList,
    type Health,
    type Volume,
  } from '../../lib/drives';
  import { driveProblems, readViews, saveViews, viewOf, withView, type Problem, type View } from '../../lib/driveFaults';
  import { formatPercent } from '../../lib/format';
  import { fmt, has, msg, t } from '../../lib/i18n';
  import { showToast } from '../../lib/toast.svelte';
  import type { Snapshot } from '../../lib/metrics';
  import { capacityWarning } from '../../lib/storage';
  import type { Tone } from '../../lib/ui';
  import Badge from '../Badge.svelte';
  import Card from '../Card.svelte';
  import FormMessage from '../FormMessage.svelte';
  import Icon from '../Icon.svelte';
  import KeyValueList from '../KeyValueList.svelte';
  import PluginObjectActions from '../plugin/PluginObjectActions.svelte';
  import ArrayBlock from './ArrayBlock.svelte';
  import DriveAlert from './DriveAlert.svelte';
  import DriveRow from './DriveRow.svelte';
  import MountLink from './MountLink.svelte';
  import RowMenu, { type MenuItem } from './RowMenu.svelte';
  import StorageDialog, { type Ask } from './StorageDialog.svelte';

  // The managed part of the page Speicher (ADR 0018 ST-8). The drives are read
  // when the page opens, after a change and on reload; used space comes with
  // the live data. While nothing runs, nothing is asked again.
  interface Props {
    snapshot: Snapshot;
    stale: boolean;
    first: DriveList;
    operation: string;
  }
  let { snapshot, stale, first, operation }: Props = $props();

  // svelte-ignore state_referenced_locally
  let list = $state.raw<DriveList>(first);
  let health = $state.raw<Health[] | null>(null);
  let healthRead = $state(false);
  let tab = $state<'overview' | 'arrays'>('overview');
  let ask = $state.raw<Ask | null>(null);
  let reading = $state(false);
  // svelte-ignore state_referenced_locally
  let running = $state(operation);
  let step = $state('');
  let note = $state.raw<{ tone: Tone; text: string; seq: number } | null>(null);
  let seq = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let gone = false;
  const poll = 2000;

  onMount(() => {
    void readHealth(false);
    if (running) void follow(running);
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  });

  const say = (tone: Tone, text: string): void => {
    if (tone === 'success') showToast(text, 'storage-note');
    else note = { tone, text, seq: ++seq };
  };

  async function readHealth(fresh: boolean): Promise<void> {
    const r = await fetchHealth(fresh);
    if (r.ok) health = r.value;
    healthRead = true;
  }

  async function read(): Promise<void> {
    const r = await fetchOverview();
    if (r.ok && r.value.list) {
      list = r.value.list;
      if (r.value.operation && !running) void follow(r.value.operation);
    } else say('critical', !r.ok && r.code === 'rate_limited' ? drivesErrorText(r.code, r.retryAfter) : t.drvReadError);
  }

  async function reload(): Promise<void> {
    reading = true;
    note = null;
    await Promise.all([read(), readHealth(true)]);
    reading = false;
  }

  /** Asks for the step of a change until it ended, then reads the drives again. */
  async function follow(id: string): Promise<void> {
    running = id;
    const r = await fetchOperation(id);
    if (gone) return;
    if (r.ok && !r.value.done) {
      const o = r.value;
      step = [has(`drvPhase.${o.phase}`) ? msg(`drvPhase.${o.phase}`) : t.drvStarting, o.steps > 1 ? fmt('drvStep', { step: o.step, steps: o.steps }) : ''].filter(Boolean).join(' · ');
    } else if (r.ok || r.code === 'operation_not_found' || r.code === 'unauthenticated') {
      running = step = '';
      await read();
      if (r.ok && r.value.result === 'success') {
        say('success', t.drvDone);
        if (r.value.name === 'storage.tool_install') void readHealth(true);
      } else if (r.ok) say('critical', drivesErrorText(r.value.result ?? ''));
      else say('warning', t.drvLost);
      return;
    }
    timer = setTimeout(() => void follow(id), poll);
  }

  async function send(c: Change): Promise<Answer<string> | null> {
    const r = await withAdmin(
      () => startChange(c),
      (x) => !x.ok && x.code === 'admin_required',
    );
    if (r?.ok) {
      ask = null;
      note = null;
      step = t.drvStarting;
      void follow(r.value);
    } else if (r && (r.code === 'drive_changed' || r.code === 'drive_unknown')) void read();
    return r;
  }

  /** A change that asks nothing: it loses nothing. */
  async function now(c: Change): Promise<void> {
    const r = await send(c);
    if (r && !r.ok) say('critical', drivesErrorText(r.code, r.retryAfter));
  }
  const unmount = (v: Volume) => now({ action: 'unmount', id: v.id });

  // A data check runs on after the change that started it. When the live data
  // says it is over, the list is read again for what it found.
  let checking = false;
  $effect(() => {
    const runs = snapshot.arrays?.some((a) => a.sync === 'check') ?? false;
    if (checking && !runs) untrack(() => void read());
    checking = runs;
  });

  // The same when an array loses a drive while the page is open: the list then
  // has the kernel's lines about it.
  const arrayHealth = (s: Snapshot) => (s.arrays ?? []).map((a) => `${a.name} ${a.state === 'broken'} ${a.degraded}`).join();
  let seen = '';
  $effect(() => {
    const now = arrayHealth(snapshot);
    if (seen !== '' && seen !== now) untrack(() => void read());
    seen = now;
  });

  // ---- what the page shows ----
  const problems = $derived(driveProblems(list, snapshot));
  let views = $state.raw(readViews());
  function setView(p: Problem, view: View): void {
    views = withView(views, problems, p, view);
    saveViews(views);
  }
  // A failure that is over is forgotten, so that the next one is shown in full.
  $effect(() => {
    if (problems.length === 0) untrack(() => {
      if (Object.keys(views).length > 0) saveViews((views = {}));
    });
  });
  const by = (place: string) => list.drives.filter((d) => placeOfDrive(d) === place);
  const arrays = $derived(list.arrays.filter((a) => !a.system));
  // An array that does not run holds nothing one can use: it stands with what is not available.
  const started = $derived(arrays.filter((a) => a.active));
  const stopped = $derived(arrays.filter((a) => !a.active));
  const membersOf = (a: DriveArray) => list.drives.filter((d) => d.state === 'array' && (d.array === a.name || a.members.includes(d.name)));
  const singles = $derived(by('active').filter((d) => !arrays.some((a) => membersOf(a).includes(d))));
  const free = $derived(usable(list));
  const system = $derived(by('system'));
  const off = $derived(by('off').filter((d) => !stopped.some((a) => membersOf(a).includes(d))));
  const membersIn = (some: DriveArray[]) => some.reduce((n, a) => n + membersOf(a).length, 0);
  const offCount = $derived(membersIn(stopped) + off.length);
  const hasOff = $derived(stopped.length > 0 || off.length > 0);
  // With the system drive alone there is nothing to use, prepare or join.
  const alone = $derived(list.drives.length === system.length && arrays.length === 0 && list.more === 0);
  const healthOf = (d: Drive) => health?.find((h) => h.name === d.name);

  // What can hold data: the mounted file systems. The two drives of a RAID 1 count once.
  // A file system can stay mounted after its array stopped; it does not count.
  const usableSystems = $derived(snapshot.storage.filter((s) => !stopped.some((a) => a.name === s.disk)));
  const capacity = $derived(usableSystems.reduce((n, s) => n + s.total_bytes, 0));
  const used = $derived(usableSystems.reduce((n, s) => n + s.used_bytes, 0));
  const activeArrays = $derived(started.length);
  const warnings = $derived((health ?? []).filter((h) => h.warning).length);
  const smart = $derived(!healthRead ? '…' : !health || health.length === 0 ? t.drvSmartNone : warnings === 0 ? t.drvSmartAll : warnings === 1 ? t.drvSmartOne : fmt('drvSmartMany', { count: warnings }));
  /** A drive that only the system's program can ask is there. */
  const smartWanted = $derived(list.smart === 'missing' && list.drives.some((d) => (d.kind === 'sata' || d.kind === 'usb') && placeOfDrive(d) !== 'off'));
  const warningsOf = (name: string) => snapshot.storage.filter((s) => s.disk === name).map(capacityWarning).filter((w) => w !== null);

  function driveMenu(d: Drive): MenuItem[] {
    const many = d.volumes.length > 1;
    const suffix = (v: Volume) => (many ? ` · ${v.name}` : '');
    const items: MenuItem[] = [{ label: t.drvDetails, run: () => (ask = { kind: 'details', drive: d }), testid: 'do-details' }];
    if (d.state === 'array' || d.state === 'busy' || d.state === 'system') return items;
    for (const v of d.volumes) {
      if (!v.mount) items.push({ label: `${t.drvMount}${suffix(v)} …`, run: () => (ask = { kind: 'mount', volume: v }), disabled: running !== '', testid: 'do-mount' });
      else if (v.managed) items.push({ label: t.drvUnmount + suffix(v), run: () => void unmount(v), disabled: running !== '', testid: 'do-unmount' });
    }
    if (placeOfDrive(d) === 'free') items.push({ label: `${t.drvFormat} …`, run: () => (ask = { kind: 'format', drive: d }), disabled: running !== '', testid: 'do-format' });
    return items;
  }

  const tabs = [
    ['overview', 'drvTabOverview'],
    ['arrays', 'drvTabArrays'],
  ] as const;
  let tabButtons: HTMLButtonElement[] = $state([]);
  function onTabKey(e: KeyboardEvent, i: number): void {
    if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
    e.preventDefault();
    const to = 1 - i;
    tab = tabs[to]![0];
    tabButtons[to]?.focus();
  }
</script>

{#snippet count(n: number)}<span class="count"><Badge>{n}</Badge></span>{/snippet}

{#snippet rowOf(d: Drive, use = useOfDisk(d.name, snapshot))}
  {@const first = d.volumes.find((v) => !v.mount)}
  {@const mounted = d.state === 'array' || d.state === 'system' ? [] : d.volumes.filter((v) => v.mount)}
  <DriveRow drive={d} {arrays} health={healthOf(d)} {use}>
    {#snippet actions()}
      {#if placeOfDrive(d) === 'free'}
        {#if first}
          <button type="button" disabled={running !== ''} onclick={() => (ask = { kind: 'mount', volume: first })} data-testid="mount-{d.name}">{t.drvMount}</button>
        {:else}
          <button type="button" disabled={running !== ''} onclick={() => (ask = { kind: 'format', drive: d })} data-testid="format-{d.name}">{t.drvFormat}</button>
        {/if}
      {/if}
      <RowMenu label={fmt('drvMenu', { name: d.name })} items={driveMenu(d)} testid={d.name} />
    {/snippet}
    {#each mounted as v (v.id)}<p class="sub"><MountLink volume={v} /></p>{/each}
    {#if d.state !== 'array'}
      {#each warningsOf(d.name) as w}<p class="warn" data-tone={w.tone}><Icon name={w.tone === 'critical' ? 'critical' : 'warning'} /><span>{w.text}</span></p>{/each}
    {/if}
  </DriveRow>
{/snippet}

{#snippet groupOf(a: DriveArray, use = a.active ? useOfDisk(a.name, snapshot) : null)}
  <div class="group">
    <ArrayBlock array={a} live={liveArray(a.name, snapshot)} {use}>
      {#snippet actions()}<button type="button" onclick={() => (tab = 'arrays')}>{t.drvManageArray}</button>{/snippet}
    </ArrayBlock>
    {#if membersOf(a).length > 0}<ul>{#each membersOf(a) as d (d.name)}{@render rowOf(d, use)}{/each}</ul>{/if}
  </div>
{/snippet}

{#snippet newArray()}
  {#if free.length >= 2 || (arrays.length > 0 && list.raid === 'missing')}
    {#if list.raid === 'ready'}
      <button type="button" class="primary with-icon" disabled={running !== ''} onclick={() => (ask = { kind: 'create' })} data-testid="new-array"><Icon name="plus" />{t.drvNewArray}</button>
    {:else if list.raid === 'missing'}
      <button type="button" disabled={running !== ''} onclick={() => (ask = { kind: 'tool', tool: 'raid' })} data-testid="install-raid">{t.drvRaidInstall}</button>
    {/if}
  {/if}
{/snippet}

{#each problems as p (p.id)}
  <DriveAlert problem={p} view={viewOf(views, p)} onview={(v) => setView(p, v)} disabled={running !== ''} onreplace={() => p.replace && (ask = { kind: 'replace', array: p.replace })} />
{/each}

<div class="bar">
  <div class="tabs" role="tablist" aria-label={t.drvTabs}>
    {#each tabs as [id, label], i (id)}
      <button type="button" role="tab" id="sto-tab-{id}" aria-selected={tab === id} aria-controls="sto-panel" tabindex={tab === id ? 0 : -1} bind:this={tabButtons[i]} onclick={() => (tab = id)} onkeydown={(e) => onTabKey(e, i)} data-testid="tab-{id}">{msg(label)}</button>
    {/each}
  </div>
  <button type="button" class="with-icon" disabled={reading || running !== ''} onclick={reload} data-testid="reload"><Icon name="update" />{t.drvReload}</button>
</div>

{#if running}
  <FormMessage tone="information" testid="operation">{step || t.drvStarting}</FormMessage>
{:else if note}
  {#key note.seq}<FormMessage tone={note.tone} testid="storage-note">{note.text}</FormMessage>{/key}
{/if}

<div id="sto-panel" class="stack" role="tabpanel" aria-labelledby="sto-tab-{tab}">
  {#if tab === 'overview'}
    <div class="tiles">
      <Card id="capacity" title={t.drvCapacity} tile data-testid="tile-capacity"><p class="big num">{sizeText(capacity)}</p></Card>
      <Card id="used" title={t.drvUsed} tile {stale} data-testid="tile-used"><p class="big num">{sizeText(used)}</p></Card>
      <Card id="arrays-count" title={t.drvTabArrays} tile data-testid="tile-arrays"><p class="big">{activeArrays === 0 ? t.drvArraysNone : fmt('drvArraysCount', { count: activeArrays })}</p></Card>
      <Card id="smart" title="SMART" tile data-testid="tile-smart">
        <p class="big" class:bad={warnings > 0}>{smart}</p>
        {#if smartWanted}<button type="button" class="link" disabled={running !== ''} onclick={() => (ask = { kind: 'tool', tool: 'smart' })} data-testid="install-smart">{t.drvSmartInstall}</button>{/if}
      </Card>
    </div>
    <div class="cols" class:one={!hasOff}>
      {#if !alone}
        <Card id="active" title={t.drvActive} {stale} data-testid="active">
          {#snippet aside()}{@render count(membersIn(started) + singles.length)}{/snippet}
          {#each started as a (a.name)}{@render groupOf(a)}{/each}
          {#if singles.length > 0}
            {#if started.length > 0}<p class="sub">{t.drvSingles}</p>{/if}
            <ul>{#each singles as d (d.name)}{@render rowOf(d)}{/each}</ul>
          {:else if started.length === 0}
            <p class="sub">{t.drvActiveNone}</p>
          {/if}
        </Card>
        <Card id="free" title={t.drvFree} data-testid="free">
          {#snippet aside()}{@render count(free.length)}{@render newArray()}{/snippet}
          {#if free.length > 0}
            <ul>{#each free as d (d.name)}{@render rowOf(d)}{/each}</ul>
          {:else}
            <p class="sub">{t.drvFreeNone}</p>
          {/if}
          {#if free.length >= 2 && list.raid === 'unsupported'}<p class="sub" data-testid="no-raid">{t.drvRaidUnsupported}</p>{/if}
        </Card>
      {/if}
      <Card id="system" title={t.drvSystem} {stale} data-testid="system">
        {#snippet aside()}{@render count(system.length)}{/snippet}
        <ul>{#each system as d (d.name)}{@render rowOf(d)}{/each}</ul>
      </Card>
      {#if hasOff}
        <Card id="off" title={t.drvOff} data-testid="off">
          {#snippet aside()}{@render count(offCount)}{/snippet}
          {#each stopped as a (a.name)}{@render groupOf(a)}{/each}
          {#if off.length > 0}<ul>{#each off as d (d.name)}{@render rowOf(d, null)}{/each}</ul>{/if}
        </Card>
      {/if}
    </div>
    {#if list.more > 0}<p class="sub">{fmt('drvMore', { count: list.more })}</p>{/if}
  {:else}
    <div class="new">{@render newArray()}</div>
    {#each arrays as a (a.name)}
      {@const use = useOfDisk(a.name, snapshot)}
      {@const live = liveArray(a.name, snapshot)}
      {@const v = a.volume}
      {@const sync = live?.sync ?? ''}
      {@const missing = (live?.degraded ?? a.degraded) > 0}
      <Card id="card-{a.name}" title={arrayName(a)} plain {stale} data-testid="manage-{a.name}">
        <ArrayBlock array={a} {live} {use}>
          {#snippet actions()}{/snippet}
        </ArrayBlock>
        <KeyValueList
          lined
          items={[
            { label: t.drvUsed, value: use ? sizeText(use.used) : null, mono: true },
            { label: t.drvFreeSpace, value: use ? sizeText(use.free) : null, mono: true },
            { label: t.drvSize, value: sizeText(a.size), mono: true },
            { label: t.drvMembers, value: a.members.join(', ') || null, mono: true },
            ...(live?.sync_percent != null && sync !== 'check' ? [{ label: t.drvArraySync, value: formatPercent(live.sync_percent), mono: true }] : []),
            ...(a.managed && sync !== 'check' ? [{ label: t.drvLastCheck, value: checkText(a) }] : []),
          ]}
        />
        <div class="actions" data-testid="actions-{a.name}">
          {#if v && !v.mount}<button type="button" disabled={running !== ''} onclick={() => (ask = { kind: 'mount', volume: v })} data-testid="mount-{a.name}">{t.drvMount}</button>{/if}
          {#if v?.mount && v.managed}<button type="button" disabled={running !== ''} onclick={() => void unmount(v)} data-testid="unmount-{a.name}">{t.drvUnmount}</button>{/if}
          {#if a.managed}
            {#if sync === 'check'}
              <button type="button" disabled={running !== ''} onclick={() => void now({ action: 'array_check_stop', id: a.id })} data-testid="check-stop-{a.name}">{t.drvCheckStop}</button>
            {:else}
              <button type="button" disabled={running !== '' || sync !== '' || missing || !a.active} onclick={() => void now({ action: 'array_check', id: a.id })} data-testid="check-{a.name}">{t.drvCheck}</button>
            {/if}
            {#if missing && a.active}<button type="button" class="primary" disabled={running !== ''} onclick={() => (ask = { kind: 'replace', array: a })} data-testid="replace-{a.name}">{t.drvReplace} …</button>{/if}
            <button type="button" disabled={running !== '' || !a.active} onclick={() => (ask = { kind: 'reformat', array: a })} data-testid="reformat-{a.name}">{t.drvReformat} …</button>
            <button type="button" disabled={running !== ''} onclick={() => (ask = { kind: 'dissolve', array: a })} data-testid="dissolve-{a.name}">{t.drvDissolve} …</button>
          {/if}
        </div>
      </Card>
    {:else}
      <p class="sub" data-testid="no-arrays">{list.raid === 'unsupported' ? t.drvRaidUnsupported : t.drvArraysEmpty}</p>
    {/each}
  {/if}
</div>

{#each snapshot.storage as s (s.mount_point)}<PluginObjectActions object="storage.filesystem" objectRef={s.mount_point} />{/each}

{#if ask}
  {#key ask}<StorageDialog {ask} {list} health={ask.kind === 'details' ? healthOf(ask.drive) : undefined} {send} onclose={() => (ask = null)} />{/key}
{/if}

<style>
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    margin-top: var(--space-3);
  }
  ul {
    min-width: 0;
  }
  .count {
    margin-inline-end: auto;
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }
  .tabs {
    display: flex;
    gap: var(--space-1);
    padding: 3px;
    background: var(--color-surface-muted);
    border-radius: var(--radius-full);
  }
  .tabs button {
    background: transparent;
    border-color: transparent;
    border-radius: var(--radius-full);
    color: var(--color-text-secondary);
  }
  .tabs button[aria-selected='true'] {
    color: var(--color-text);
    font-weight: var(--weight-semibold);
    background: var(--color-surface);
    box-shadow: var(--shadow-card);
  }
  .with-icon {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 9.5rem), 1fr));
    gap: var(--grid-gap);
  }
  .big {
    font-size: var(--text-xl);
    font-weight: var(--weight-bold);
  }
  .bad {
    color: var(--color-critical-fg);
  }
  .link {
    justify-self: start;
    align-self: flex-start;
    padding: 0;
    color: var(--color-accent);
    text-align: start;
    background: transparent;
    border: 0;
  }
  .cols {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--grid-gap);
  }
  .group + .group,
  .group + .sub {
    padding-top: var(--space-2);
    border-top: 1px solid var(--color-border);
  }
  .group + ul,
  .group > ul {
    border-top: 1px solid var(--color-border);
  }
  .new {
    display: flex;
    justify-content: flex-end;
  }
  .new:empty {
    display: none;
  }
  .sub {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }
  .warn {
    display: flex;
    gap: var(--space-2);
    font-size: var(--text-sm);
    color: var(--color-warning-fg);
  }
  .warn[data-tone='critical'] {
    color: var(--color-critical-fg);
  }
  @media (min-width: 64rem) {
    .cols {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    /* Without "Nicht verfügbar" the card of the system takes its own row. */
    .cols.one > :global(:last-child) {
      grid-column: 1 / -1;
    }
  }
  @media (forced-colors: active) {
    .tabs button[aria-selected='true'] {
      border-color: Highlight;
    }
  }
</style>
