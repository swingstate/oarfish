<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Badge from '../Badge.svelte';
  import Card from '../Card.svelte';
  import EmptyState from '../EmptyState.svelte';
  import FormMessage from '../FormMessage.svelte';
  import Notice from '../Notice.svelte';
  import PluginObjectActions from '../plugin/PluginObjectActions.svelte';
  import { withAdmin } from '../../lib/admin.svelte';
  import { formatBytes, formatDateTime, formatPercent } from '../../lib/format';
  import { groupOf, serviceGroups, type ServiceGroup } from '../../lib/serviceGroups';
  import { fetchUsage, type Usage } from '../../lib/usage';
  import { pluginCost } from '../../lib/pluginUsage';
  import { fmt, t } from '../../lib/i18n';
  import type { Tone } from '../../lib/ui';
  import {
    fetchAction,
    fetchServices,
    serviceActions,
    transitionCount,
    submitAction,
    type ServiceAction,
    type ServiceRow,
    type ServicesList,
  } from '../../lib/services';
  import { criticalNote, errorText, kindText, resultText, startModeText, stateText } from '../../lib/serviceErrors';

  /** Tells the page how many services failed, for the mark at the tab. */
  let { onfailed }: { onfailed?: (failed: number) => void } = $props();

  // ADR 0011 B2, B4, A9; docs/UI.md, "Activity page". The list is read on
  // opening, on "Aktualisieren" and once after an action ends. While the start
  // modes are pending it is read again 3 s after each answer, at most 10 times
  // in a row; nothing else refreshes it. The last action is read every 2 s only
  // while one runs; the component's cleanup stops both. The rows and their
  // buttons are a convenience: the broker decides again, and every refusal has
  // its own sentence.
  const pollMs = 2000;
  const pendingMs = 3000;
  const pendingReads = 10;
  const pageSize = 100;

  type StateFilter = 'running' | 'all' | 'failed' | 'inactive';
  const stateFilters: StateFilter[] = ['all', 'running', 'failed', 'inactive'];
  const usageMs = 3000;

  let phase = $state<'loading' | 'error' | 'systemd' | 'ready'>('loading');
  let list = $state<ServicesList | null>(null);
  let refreshing = $state(false);
  let loadMessage = $state<{ text: string; seq: number } | null>(null);

  let query = $state('');
  let stateFilter = $state<StateFilter>('running');
  // The groups a person opened or closed; the others follow their default.
  let folded = $state<Partial<Record<ServiceGroup, boolean>>>({});
  let usage = $state<Usage | null>(null);
  let usageTimer: ReturnType<typeof setTimeout> | undefined;
  let limit = $state(pageSize);

  // One panel at a time; the row's button gets the focus back when it closes.
  let openRow = $state<string | null>(null);
  let panel: HTMLElement | undefined = $state();
  const rowButtons: Record<string, HTMLButtonElement | undefined> = $state({});

  // The action that runs, and the one polite live region for it.
  let running = $state<{ unit: string; action: string } | null>(null);
  let submitting = $state(false);
  let live = $state('');

  let alive = true;
  let pollTimer: ReturnType<typeof setTimeout> | undefined;
  let pendingTimer: ReturnType<typeof setTimeout> | undefined;
  let pendingLeft = pendingReads;
  let seq = 0;

  // ---- the list ------------------------------------------------------------------

  // auto: a re-read while the start modes are pending. Any other read starts
  // the count of those re-reads again.
  async function load(auto = false): Promise<void> {
    clearTimeout(pendingTimer);
    if (!auto) pendingLeft = pendingReads;
    if (list === null) phase = 'loading';
    refreshing = true;
    const r = await fetchServices();
    refreshing = false;
    if (!alive || (!r.ok && r.kind === 'session')) return;
    if (r.ok) {
      list = r.list;
      onfailed?.(r.list.counts.failed);
      phase = 'ready';
      loadMessage = null;
      if (r.list.start_modes === 'pending' && pendingLeft > 0) {
        pendingLeft--;
        pendingTimer = setTimeout(() => void load(true), pendingMs);
      }
      return;
    }
    if (r.kind === 'systemd') {
      list = null;
      phase = 'systemd';
      return;
    }
    if (list === null) {
      phase = 'error';
      return;
    }
    // A refresh failed: the last list stays, the message area says so.
    loadMessage = { text: t.actLoadError, seq: ++seq };
  }

  // ---- the live values -------------------------------------------------------------

  // Read every 3 s while the page is seen. While a panel is open the values
  // stand still, so that no row moves under the pointer.
  async function readUsage(): Promise<void> {
    if (!document.hidden && openRow === null) {
      const u = await fetchUsage();
      if (!alive) return;
      if (openRow === null) usage = u;
    }
    if (alive) usageTimer = setTimeout(() => void readUsage(), usageMs);
  }

  // ---- the action ------------------------------------------------------------------

  const actionWord = (a: string) => (a === 'start' ? t.actStart : a === 'stop' ? t.actStop : a === 'restart' ? t.actRestart : t.unknownValue);
  const effectText = (a: ServiceAction) => t[`actEffect.${a}`];

  function schedule(): void {
    clearTimeout(pollTimer);
    if (alive && running) pollTimer = setTimeout(() => void poll(), pollMs);
  }

  async function poll(): Promise<void> {
    const r = await fetchAction();
    if (!alive || (!r.ok && r.kind === 'session')) return;
    const a = r.ok ? r.state.action : null;
    if (a && a.step === 'done') {
      running = null;
      live = `${fmt('actResultFor', { action: actionWord(a.action), name: a.unit })} ${resultText(a.code, a.state, a.retry_after_s)}`;
      await load();
      return;
    }
    // Still running, or the answer could not be read this time: ask again.
    schedule();
  }

  async function act(row: ServiceRow, action: ServiceAction): Promise<void> {
    // The buttons are disabled then; this guards the same rule in code.
    if (submitting || running || !list?.broker_available) return;
    submitting = true;
    await closePanel();
    // The click is the one click of the action; it needs the administration
    // mode, and when that is not open the password dialog of the mode opens
    // once and the action goes on (ADR 0014 S3).
    const r = await withAdmin(
      () => submitAction(row.name, action),
      (x) => !x.ok && x.kind === 'error' && x.code === 'admin_required',
    );
    submitting = false;
    if (r === null) return; // cancelled in the dialog of the mode: nothing was sent
    if (!alive || (!r.ok && r.kind === 'session')) return;
    if (r.ok) {
      running = { unit: row.name, action };
      live = fmt('actRunning', { action: actionWord(action), name: row.name });
      schedule();
      return;
    }
    const prefix = fmt('actResultFor', { action: actionWord(action), name: row.name });
    if (r.kind === 'error') live = `${prefix} ${errorText(r.code, undefined, r.retryAfter)}`;
    else if (r.kind === 'network') live = `${prefix} ${t.errorNetwork}`;
    else if (r.kind === 'systemd') live = `${prefix} ${t.actSystemdMissing}`;
    else live = `${prefix} ${t.errorGeneric}`;
    // The broker's socket may be gone, or the list may be old: read it again once.
    if (r.kind === 'error' && r.code !== 'busy') await load();
  }

  // ---- the panel ---------------------------------------------------------------------

  async function openPanel(name: string): Promise<void> {
    openRow = name;
    await tick();
    panel?.focus();
  }

  async function closePanel(): Promise<void> {
    const name = openRow;
    openRow = null;
    await tick();
    if (name) rowButtons[name]?.focus();
  }

  function togglePanel(name: string): void {
    void (openRow === name ? closePanel() : openPanel(name));
  }

  function onKey(event: KeyboardEvent): void {
    if (event.key === 'Escape' && openRow) {
      event.preventDefault();
      void closePanel();
    }
  }

  onMount(() => {
    void load();
    void readUsage();
    // An action that runs already (started before the page was opened) is shown and followed.
    void fetchAction().then((r) => {
      if (!alive || !r.ok || r.state.action?.step !== 'running' || running) return;
      const a = r.state.action;
      running = { unit: a.unit, action: a.action };
      live = fmt('actRunning', { action: actionWord(a.action), name: a.unit });
      schedule();
    });
    return () => {
      alive = false;
      clearTimeout(pollTimer);
      clearTimeout(pendingTimer);
      clearTimeout(usageTimer);
    };
  });

  // ---- what the list shows ---------------------------------------------------------------

  const stateTone = (s: string): Tone =>
    s === 'active' ? 'success' : s === 'failed' ? 'critical' : s === 'maintenance' ? 'warning' : ['activating', 'deactivating', 'reloading', 'refreshing'].includes(s) ? 'information' : 'neutral';

  // What the extensions that can be measured alone take (ADR 0031 M12).
  const pluginCosts = $derived(
    (
      [
        ['containers', t.costContainers, !!usage?.containers?.length],
        ['tailscale', 'Tailscale', !!usage?.units.some((u) => u.name === 'tailscaled.service')],
      ] as const
    ).flatMap(([id, name, there]) => {
      const cost = there ? pluginCost(id, usage) : null;
      return cost && cost !== 'part' && cost.memory !== null ? [`${name} ${cost.estimated ? t.costAbout + ' ' : ''}${bytesText(cost.memory)}`] : [];
    }),
  );
  const used = $derived(new Map(usage?.units.map((u) => [u.name, u]) ?? []));
  const memoryOf = (name: string) => used.get(name)?.memory_bytes ?? null;

  const filtered = $derived.by(() => {
    if (!list) return [];
    const q = query.trim().toLowerCase();
    return list.services.filter(
      (r) =>
        (stateFilter === 'all' ||
          (stateFilter === 'failed' ? r.active_state === 'failed' : stateFilter === 'inactive' ? r.active_state === 'inactive' : r.active_state !== 'inactive')) &&
        (q === '' || r.name.toLowerCase().includes(q) || r.description.toLowerCase().includes(q)),
    );
  });

  // The groups with their rows, the largest memory first. Oarfish and the
  // network are open at first; so is a group with a failed service, and every
  // group while the person searches or looks for failures.
  const groups = $derived.by(() =>
    serviceGroups
      .map((id) => {
        const rows = filtered.filter((r) => groupOf(r) === id).sort((a, b) => (memoryOf(b.name) ?? -1) - (memoryOf(a.name) ?? -1));
        const sum = (key: 'cpu_percent' | 'memory_bytes') => {
          const values = rows.map((r) => used.get(r.name)?.[key] ?? null).filter((v) => v !== null);
          return values.length === 0 ? null : values.reduce((x, y) => x + y, 0);
        };
        const initially = id === 'oarfish' || id === 'network' || rows.some((r) => r.active_state === 'failed');
        const open = query.trim() !== '' || stateFilter === 'failed' || stateFilter === 'inactive' || (folded[id] ?? initially);
        return { id, rows, open, cpu: sum('cpu_percent'), memory: sum('memory_bytes') };
      })
      .filter((g) => g.rows.length > 0),
  );
  const openCount = $derived(groups.reduce((n, g) => n + (g.open ? g.rows.length : 0), 0));
  // At most `limit` rows are drawn, over all open groups.
  const drawn = $derived.by(() => {
    let left = limit;
    return groups.map((g) => {
      const rows = g.open ? g.rows.slice(0, Math.max(0, left)) : [];
      left -= rows.length;
      return { ...g, visible: rows };
    });
  });
  const shown = $derived(Math.min(limit, openCount));
  const largest = $derived(Math.max(1, ...(usage?.units.map((u) => u.memory_bytes ?? 0) ?? [])));
  const largestGroup = $derived(Math.max(1, ...groups.map((g) => g.memory ?? 0)));
  const percentText = (v: number | null | undefined) => (v === null || v === undefined ? '–' : (formatPercent(v) ?? '–'));
  const bytesText = (v: number | null | undefined) => (v === null || v === undefined ? '–' : (formatBytes(v) ?? '–'));

  // The count line adds up: rows in another state than active, failed or
  // inactive are named as their own group when there are any.
  const countsText = $derived.by(() => {
    if (!list) return '';
    const transition = transitionCount(list.counts);
    return transition === 0 ? fmt('actCounts', { ...list.counts }) : fmt('actCountsTransition', { ...list.counts, transition });
  });
  const offered = (r: ServiceRow) => serviceActions.filter((a) => r.actions.includes(a));
  const actionsLocked = $derived(!list?.broker_available || submitting || running !== null);
</script>

<svelte:window onkeydown={onKey} />

<div data-testid="activity-services">
  {#if phase === 'loading'}
    <EmptyState icon="clock" title={t.actLoading} role="status" data-state="loading" />
  {:else if phase === 'systemd'}
    <EmptyState icon="info" title={t.actSystemdMissing} description={t.actSystemdMissingHint} role="status" data-state="systemd" />
  {:else if phase === 'error' || list === null}
    <EmptyState icon="warning" tone="warning" title={t.actLoadError} description={t.actLoadErrorHint} role="alert" data-state="load-error">
      <button type="button" onclick={() => void load()}>{t.dashboardRetry}</button>
    </EmptyState>
  {:else}
    <div class="stack">
      {#if !list.broker_available}
        <Notice tone="warning" data-testid="act-broker-missing">
          <p>{t['svcErr.unavailable']}</p>
        </Notice>
      {/if}

      <Card id="services" title={t.actServicesHeading} plain>
        <p role="status" class="live" data-testid="act-live">{live}</p>
        {#if loadMessage}
          {#key loadMessage.seq}<FormMessage tone="critical" testid="act-load-message">{loadMessage.text}</FormMessage>{/key}
        {/if}

        <div class="filters">
          <label class="visually-hidden" for="act-query">{t.actFilterLabel}</label>
          <input
            id="act-query"
            type="search"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            placeholder="{t.actFilterLabel} …"
            bind:value={query}
            oninput={() => (limit = pageSize)}
            data-testid="act-query"
          />
          <fieldset class="states">
            <legend class="visually-hidden">{t.actStateFilterLabel}</legend>
            {#each stateFilters as f (f)}
              <label class="choice">
                <input type="radio" name="act-state" value={f} bind:group={stateFilter} onchange={() => (limit = pageSize)} />
                {f === 'failed' ? fmt('actFilterFailed', { count: list.counts.failed }) : t[`actFilter.${f}`]}
              </label>
            {/each}
          </fieldset>
          {#if usage}
            <p class="totals" data-testid="act-totals">
              <span>{t.cpuHeading} <strong class="num">{percentText(usage.cpu_percent)}</strong></span>
              <span>{t.memHeading} <strong class="num">{bytesText(usage.memory_used_bytes)}</strong> {fmt('ofTotal', { total: bytesText(usage.memory_total_bytes) })}</span>
              {#if pluginCosts.length > 0}<span data-testid="act-plugin-costs">{t.costPlugins} {pluginCosts.join(' · ')}</span>{/if}
            </p>
          {/if}
          <button type="button" class="refresh" onclick={() => void load()} disabled={refreshing} data-testid="act-refresh">{refreshing ? t.actRefreshing : t.actRefresh}</button>
        </div>
        {#if list.start_modes === 'pending'}
          <p class="hint" data-testid="act-modes-pending">{t.actModesPending}</p>
        {:else if list.start_modes !== 'known'}
          <p class="hint" data-testid="act-modes-unavailable">{t.actModesUnavailable}</p>
        {/if}

        {#if list.services.length === 0}
          <p class="fill" data-testid="act-empty">{t.actNoServices}</p>
        {:else if filtered.length === 0}
          <p class="fill" data-testid="act-no-match">{t.actNoMatch}</p>
        {:else}
          <!-- One plain list: a head per group, one line per service. The column heads are for the eye; each row names its own values. -->
          <div class="scroll fill">
          <div class="columns overline" aria-hidden="true">
            <span>{t.actColName}</span><span>{t.actStateFilterLabel}</span><span>{t.actStartMode}</span><span class="end-col">{t.cpuHeading}</span><span class="end-col">{t.memHeading}</span>
          </div>
          <ul class="services" data-testid="act-rows">
            {#each drawn as g (g.id)}
              <li class="group" data-testid="act-group-{g.id}">
                <button type="button" aria-expanded={g.open} data-group={g.id} onclick={() => (folded[g.id] = !g.open)}>
                  <span class="chevron" aria-hidden="true">{g.open ? '▾' : '▸'}</span>
                  {t[`actGroup.${g.id}`]} <span class="hint">{g.rows.length}</span>
                </button>
                <span class="cpu num">{percentText(g.cpu)}</span>
                <span class="mem">
                  <span class="bar" aria-hidden="true"><svg viewBox="0 0 100 4" preserveAspectRatio="none"><rect width={(100 * (g.memory ?? 0)) / largestGroup} height="4" /></svg></span>
                  <span class="num">{bytesText(g.memory)}</span>
                </span>
              </li>
            {#each g.visible as r (r.name)}
              <li class="row" data-testid="act-row" data-name={r.name}>
                <div class="who">
                  <code class="name">{r.name}</code>
                  <span class="hint desc">{r.description || t.actNoDescription}</span>
                  {#if r.critical !== '' || r.denied || r.restart_only}
                    <span class="marks hint">
                      {#if r.critical !== ''}<span data-testid="act-critical">{fmt('actCriticalRow', { kind: kindText(r.critical) })}</span>{/if}
                      {#if r.denied}
                        <span data-testid="act-denied">{t.actDeniedRow}<span class="sr">. {t.actDeniedNote}</span></span>
                      {:else if r.restart_only}
                        <span data-testid="act-restart-only">{t.actRestartOnlyRow}<span class="sr">. {t.actRestartOnlyNote}</span></span>
                      {/if}
                    </span>
                  {/if}
                </div>
                <div class="state"><Badge tone={stateTone(r.active_state)} data-testid="act-state">{stateText(r.active_state)}</Badge></div>
                <p class="mode" data-testid="act-mode"><span class="prefix">{t.actStartMode}:{' '}</span>{startModeText(r.start_mode)}</p>
                <p class="cpu num" data-testid="act-cpu"><span class="prefix">{t.cpuHeading}:{' '}</span>{percentText(used.get(r.name)?.cpu_percent)}</p>
                <div class="mem" data-testid="act-mem">
                  <span class="bar" aria-hidden="true"><svg viewBox="0 0 100 4" preserveAspectRatio="none"><rect width={(100 * (memoryOf(r.name) ?? 0)) / largest} height="4" /></svg></span>
                  <span class="num"><span class="prefix">{t.memHeading}:{' '}</span>{bytesText(memoryOf(r.name))}</span>
                </div>
                <div class="action">
                  {#if !r.denied && offered(r).length > 0}
                    <button
                      type="button"
                      bind:this={rowButtons[r.name]}
                      onclick={() => togglePanel(r.name)}
                      aria-expanded={openRow === r.name}
                      aria-controls={openRow === r.name ? 'act-panel' : undefined}
                      aria-label={fmt('actActionsFor', { name: r.name })}
                      class="dots"
                      data-testid="act-actions">⋯</button
                    >
                  {/if}
                </div>
                {#if openRow === r.name}
                  {@const note = criticalNote(r.critical)}
                  <section class="panel" id="act-panel" tabindex="-1" bind:this={panel} aria-labelledby="act-panel-heading" data-testid="act-panel">
                    <h3 id="act-panel-heading">{fmt('actActionsFor', { name: r.name })}</h3>
                    {#if r.restart_only}<p>{t.actRestartOnlyNote}</p>{/if}
                    {#if note}<Notice tone="warning" data-testid="act-critical-note"><p>{note}</p></Notice>{/if}
                    {#if !list.broker_available}<p data-testid="act-panel-unavailable">{t['svcErr.unavailable']}</p>{/if}
                    {#each offered(r) as a (a)}
                      <div class="choice-row">
                        <p>{effectText(a)}</p>
                        <div>
                          <button type="button" class="primary" disabled={actionsLocked} onclick={() => void act(r, a)} data-testid="act-do-{a}">{actionWord(a)}</button>
                        </div>
                      </div>
                    {/each}
                    <div><button type="button" onclick={() => void closePanel()} data-testid="act-close">{t.actClose}</button></div>
                  </section>
                {/if}
                <PluginObjectActions object="service" objectRef={r.name} />
              </li>
            {/each}
            {/each}
          </ul>
          {#if shown < openCount}
            <div class="more"><button type="button" onclick={() => (limit += pageSize)} data-testid="act-more">{t.actShowMore}</button></div>
          {/if}
          </div>
        {/if}
        <div class="foot hint">
          {#if openCount > 0}<p data-testid="act-shown">{fmt('actShown', { shown, total: openCount })}</p>{/if}
          <p data-testid="act-counts">{countsText}</p>
          {#if usage}<p data-testid="act-memory-basis">{t.actMemoryBasis}</p>{/if}
          {#if usage?.memory_estimated}<p data-testid="act-estimated">{t.actMemoryEstimated}</p>{/if}
          <p class="end" data-testid="act-read-at">{fmt('actReadAt', { time: formatDateTime(list.read_at) ?? t.unknownValue })}</p>
        </div>
      </Card>
    </div>
  {/if}
</div>

<style>
  .live:empty {
    display: none;
  }

  .filters {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
  }

  .filters > input {
    flex: 0 1 15rem;
    min-width: 0;
    min-height: 2rem;
  }

  .refresh,
  .foot .end {
    margin-inline-start: auto;
  }

  /* The state filter: native radio inputs drawn as one segmented control. */
  .states {
    display: flex;
    flex-wrap: wrap;
    gap: 2px;
    min-width: 0;
    margin: 0;
    padding: 3px;
    background: var(--color-surface-muted);
    border: 0;
    border-radius: 1.125rem;
  }

  .choice {
    position: relative;
    display: inline-flex;
    align-items: center;
    min-height: 1.75rem;
    padding: 0 var(--space-3);
    font-size: var(--text-sm);
    font-weight: var(--weight-medium);
    color: var(--color-text-secondary);
    border: 1px solid transparent;
    border-radius: var(--radius-full);
    cursor: pointer;
  }

  .choice:has(input:checked) {
    font-weight: var(--weight-semibold);
    color: var(--color-text);
    background: var(--color-surface);
    border-color: var(--color-border-strong);
  }

  .choice:has(input:focus-visible) {
    outline: 2px solid var(--color-focus-ring);
    outline-offset: 2px;
  }

  .choice input {
    position: absolute;
    inset: 0;
    margin: 0;
    opacity: 0;
    cursor: inherit;
  }

  /* The frame of the hidden words in the rows; without it they stretch the page. */
  .scroll {
    position: relative;
  }

  .services {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .totals {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--space-4);
    margin-inline-start: auto;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .totals strong {
    color: var(--color-text);
  }

  .totals + .refresh {
    margin-inline-start: 0;
  }

  .columns,
  .row,
  .group {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 5.5rem 6.5rem 3.5rem minmax(0, 10rem) 2rem;
    column-gap: var(--space-3);
    align-items: center;
  }

  .columns {
    position: sticky;
    inset-block-start: 0;
    z-index: 1;
    padding: var(--space-1) var(--space-2);
    background: var(--color-surface);
    border-block: 1px solid var(--color-border);
  }

  .end-col,
  .cpu {
    text-align: end;
  }

  .row {
    padding: 0.0625rem var(--space-2);
    border-bottom: 1px solid var(--color-border);
    font-size: var(--text-sm);
    line-height: var(--leading-snug);
  }

  .group {
    position: relative;
    margin-top: var(--space-1);
    padding: 0 var(--space-2);
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
    border-radius: var(--radius-sm);
  }

  .group button {
    display: flex;
    align-items: center;
    grid-column: 1 / 4;
    justify-content: flex-start;
    gap: var(--space-2);
    min-height: var(--target-min);
    padding: 0;
    color: inherit;
    font-weight: inherit;
    background: transparent;
    border: 0;
  }

  /* The whole head line folds the group and reacts to the pointer as one, not just the part under the name. */
  .group button::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: var(--radius-sm);
  }

  .group button:hover:not(:disabled) {
    background: transparent;
  }

  .group:hover {
    box-shadow: inset 0 0 0 1px var(--color-accent-subtle-fg);
  }

  .who {
    display: flex;
    align-items: baseline;
    gap: var(--space-3);
    min-width: 0;
    padding-inline-start: var(--space-4);
    white-space: nowrap;
  }

  .desc {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .mode {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .mem {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .mem > .num {
    flex: none;
    min-width: 5.5rem;
    text-align: end;
  }

  .bar {
    flex: 1;
    min-width: 0;
    height: 0.3125rem;
    background: var(--color-surface-muted);
    border-radius: var(--radius-full);
    overflow: hidden;
  }

  .bar svg {
    display: block;
    width: 100%;
    height: 100%;
    fill: var(--color-accent);
  }

  .name {
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
  }

  .marks {
    display: flex;
    gap: 0 var(--space-3);
  }

  .action .dots {
    min-height: var(--target-min);
    min-width: var(--target-min);
    padding: 0;
    background: transparent;
    border-color: transparent;
  }

  .action {
    justify-self: end;
  }

  .more {
    padding-block: var(--space-3);
  }

  .foot {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--space-4);
  }

  /* The panel and what a plugin adds take the whole row. */
  .row > :global(:nth-child(n + 7)) {
    grid-column: 1 / -1;
  }

  /* Read by a screen reader, not drawn. */
  .sr,
  .prefix {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  /* Narrow: the name on its own line, below it the values and the button. */
  @media (max-width: 59.999rem) {
    .columns {
      display: none;
    }

    .row {
      display: flex;
      flex-wrap: wrap;
      row-gap: var(--space-1);
      padding-block: var(--space-1);
    }

    .mem > .num {
      min-width: 0;
    }

    .action {
      margin-inline-start: auto;
    }

    .who {
      flex: 0 0 100%;
      flex-wrap: wrap;
      padding-inline-start: 0;
      white-space: normal;
      overflow-wrap: anywhere;
    }

    .group {
      grid-template-columns: minmax(0, 1fr) auto auto;
    }

    .group button {
      grid-column: 1;
    }

    .bar {
      display: none;
    }

    .row > :global(:nth-child(n + 7)) {
      flex: 0 0 100%;
      order: 2;
    }

    .prefix {
      position: static;
      width: auto;
      height: auto;
      clip-path: none;
    }
  }

  .panel {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    margin-block: var(--space-2);
    padding: var(--space-3) var(--space-4);
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  .panel h3 {
    font-size: var(--text-md);
    overflow-wrap: anywhere;
  }

  .choice-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-1) var(--space-4);
  }

  .choice-row p {
    flex: 1 1 16rem;
  }

  @media (forced-colors: active) {
    .panel,
    .row,
    .columns {
      border-color: CanvasText;
    }

    .choice:has(input:checked) {
      border-color: Highlight;
    }
  }


  /* Phone: touch targets of at least 44 CSS px, and 1rem text in the filter
     field so that iOS does not zoom the page on focus (tokens.css). */
  @media (max-width: 39.999rem) {
    .filters > input {
      min-height: var(--target-touch);
      font-size: 1rem;
    }

    .choice {
      min-height: var(--target-touch);
    }

    /* The radio covers the whole label including its 1 px border, so that the
       target is the full 44 CSS px and not 2 px less. */
    .choice input {
      inset: -1px;
    }
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    .filters > input {
      flex: 1 1 100%;
    }

    .states {
      display: grid;
      grid-auto-flow: column;
      grid-auto-columns: minmax(max-content, 1fr);
      width: 100%;
      overflow-x: auto;
    }

    .choice {
      justify-content: center;
      padding: 0 var(--space-2);
      white-space: nowrap;
    }

    .totals {
      margin-inline-start: 0;
      font-size: var(--text-xs);
    }

    /* A service is two lines: name and state, then what it is and its memory. */
    .row {
      grid-template-columns: minmax(0, 1fr) auto auto 2.75rem;
      grid-template-areas: 'who who state action' 'who who mem action';
      column-gap: var(--space-2);
      padding: var(--space-2) 0;
    }

    .row .who {
      grid-area: who;
      display: grid;
      gap: 0;
      padding: 0;
    }

    .row .state {
      grid-area: state;
      justify-self: end;
    }

    .row .mem {
      grid-area: mem;
      justify-self: end;
      font-size: var(--text-xs);
      color: var(--color-text-secondary);
    }

    .row .action {
      grid-area: action;
    }

    .row .mode,
    .row .cpu,
    .row .mem .bar {
      display: none;
    }

    .row .marks {
      display: none;
    }

    .row > :global(:nth-child(n + 7)) {
      grid-row: auto;
    }
  }
</style>
