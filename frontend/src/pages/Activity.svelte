<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import Card from '../components/Card.svelte';
  import EmptyState from '../components/EmptyState.svelte';
  import FormMessage from '../components/FormMessage.svelte';
  import Notice from '../components/Notice.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PluginObjectActions from '../components/plugin/PluginObjectActions.svelte';
  import ActivityPower from './ActivityPower.svelte';
  import { withAdmin } from '../lib/admin.svelte';
  import { formatDateTime } from '../lib/format';
  import { fmt, t } from '../lib/i18n';
  import type { Tone } from '../lib/ui';
  import {
    fetchAction,
    fetchServices,
    serviceActions,
    stateGroup,
    transitionCount,
    submitAction,
    type ServiceAction,
    type ServiceRow,
    type ServicesList,
  } from '../lib/services';
  import { criticalNote, errorText, kindText, resultText, startModeText, stateText } from '../lib/serviceErrors';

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

  type StateFilter = 'all' | 'active' | 'failed' | 'inactive' | 'transition';
  const stateFilters: StateFilter[] = ['all', 'active', 'failed', 'inactive', 'transition'];

  let phase = $state<'loading' | 'error' | 'systemd' | 'ready'>('loading');
  let list = $state<ServicesList | null>(null);
  let refreshing = $state(false);
  let loadMessage = $state<{ text: string; seq: number } | null>(null);

  let query = $state('');
  let stateFilter = $state<StateFilter>('all');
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
    };
  });

  // ---- what the list shows ---------------------------------------------------------------

  const stateTone = (s: string): Tone =>
    s === 'active' ? 'success' : s === 'failed' ? 'critical' : s === 'maintenance' ? 'warning' : ['activating', 'deactivating', 'reloading', 'refreshing'].includes(s) ? 'information' : 'neutral';

  const filtered = $derived.by(() => {
    if (!list) return [];
    const q = query.trim().toLowerCase();
    return list.services.filter(
      (r) =>
        (stateFilter === 'all' || stateGroup(r.active_state) === stateFilter) &&
        (q === '' || r.name.toLowerCase().includes(q) || r.description.toLowerCase().includes(q)),
    );
  });
  const visible = $derived(filtered.slice(0, limit));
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

<div data-testid="activity">
  <PageHeader title={t.activityTitle} />
  <!-- Reboot and shutdown (G7.5): independent of the service list, so it is there also without systemd or after a load error. -->
  <ActivityPower />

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
                {t[`actFilter.${f}`]}
              </label>
            {/each}
          </fieldset>
          <button type="button" class="refresh" onclick={() => void load()} disabled={refreshing} data-testid="act-refresh">{refreshing ? t.actRefreshing : t.actRefresh}</button>
        </div>
        {#if list.start_modes === 'pending'}
          <p class="hint" data-testid="act-modes-pending">{t.actModesPending}</p>
        {:else if list.start_modes !== 'known'}
          <p class="hint" data-testid="act-modes-unavailable">{t.actModesUnavailable}</p>
        {/if}

        {#if list.services.length === 0}
          <p data-testid="act-empty">{t.actNoServices}</p>
        {:else if filtered.length === 0}
          <p data-testid="act-no-match">{t.actNoMatch}</p>
        {:else}
          <!-- A plain list, one line per service. The column heads are for the eye; each row names its own values. -->
          <div class="scroll">
          <div class="columns overline" aria-hidden="true">
            <span>{t.actColName}</span><span>{t.actStateFilterLabel}</span><span>{t.actStartMode}</span><span>{t.actColNote}</span>
          </div>
          <ul class="services" data-testid="act-rows">
            {#each visible as r (r.name)}
              <li class="row" data-testid="act-row" data-name={r.name}>
                <div class="who">
                  <code class="name">{r.name}</code>
                  <p class="hint">{r.description || t.actNoDescription}</p>
                </div>
                <div class="state"><Badge tone={stateTone(r.active_state)} data-testid="act-state">{stateText(r.active_state)}</Badge></div>
                <p class="mode" data-testid="act-mode"><span class="prefix">{t.actStartMode}:{' '}</span>{startModeText(r.start_mode)}</p>
                <div class="notes">
                  {#if r.critical !== '' || r.denied || r.restart_only}
                    <p class="marks hint">
                      {#if r.critical !== ''}<span data-testid="act-critical">{fmt('actCriticalRow', { kind: kindText(r.critical) })}</span>{/if}
                      {#if r.denied}
                        <span data-testid="act-denied">{t.actDeniedRow}<span class="sr">. {t.actDeniedNote}</span></span>
                      {:else if r.restart_only}
                        <span data-testid="act-restart-only">{t.actRestartOnlyRow}<span class="sr">. {t.actRestartOnlyNote}</span></span>
                      {/if}
                    </p>
                  {/if}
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
                      data-testid="act-actions">{t.actActions}</button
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
          </ul>
          {#if visible.length < filtered.length}
            <div class="more"><button type="button" onclick={() => (limit += pageSize)} data-testid="act-more">{t.actShowMore}</button></div>
          {/if}
          </div>
        {/if}
        <div class="foot hint">
          {#if filtered.length > 0}<p data-testid="act-shown">{fmt('actShown', { shown: visible.length, total: filtered.length })}</p>{/if}
          <p data-testid="act-counts">{countsText}</p>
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
    flex: 0 1 17.5rem;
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

  .columns,
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1.5fr) 7.5rem 8.5rem minmax(0, 1fr) 6rem;
    column-gap: var(--space-4);
    align-items: center;
  }

  .columns {
    position: sticky;
    inset-block-start: 0;
    z-index: 1;
    padding-block: var(--space-2);
    background: var(--color-surface);
    border-block: 1px solid var(--color-border);
  }

  .row {
    padding: 0.375rem 0;
    border-bottom: 1px solid var(--color-border);
    font-size: var(--text-sm);
    line-height: var(--leading-snug);
  }

  .who,
  .mode,
  .notes {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .name {
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    overflow-wrap: anywhere;
  }

  .marks {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--space-3);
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
  .row > :global(:nth-child(n + 6)) {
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

  /* On a laptop the list scrolls inside its card, so the filter and the page stay in view. */
  @media (min-width: 60rem) and (min-height: 38rem) {
    .scroll {
      max-height: calc(100vh - 16.75rem);
      overflow-y: auto;
    }
  }

  /* Narrow: the name on its own line, below it state, start mode and the button. */
  @media (max-width: 59.999rem) {
    .columns {
      display: none;
    }

    .row {
      grid-template-columns: auto minmax(0, 1fr) auto;
      row-gap: var(--space-1);
    }

    .who,
    .notes {
      grid-column: 1 / -1;
    }

    .notes {
      order: 1;
    }

    .notes:empty {
      display: none;
    }

    .row > :global(:nth-child(n + 6)) {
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
</style>
