<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../Badge.svelte';
  import Card from '../Card.svelte';
  import EmptyState from '../EmptyState.svelte';
  import { formatDateTime } from '../../lib/format';
  import { msg, t } from '../../lib/i18n';
  import { fetchJournal, journalPriorities, journalWindows, type JournalEntry, type JournalPriority, type JournalWindow } from '../../lib/journal';
  import { fetchServices } from '../../lib/services';

  // The journal (ORB-LOG-001, ORB-LOG-002; ADR 0027). Read on opening, on a
  // change of a filter and on "Aktualisieren"; it does not follow along.
  // Drawn at first and added per "Mehr anzeigen"; one answer holds up to 200.
  const page = 50;
  let shown = $state(page);
  let since = $state<JournalWindow>('1h');
  let priority = $state<JournalPriority>('all');
  let unit = $state('');
  let search = $state('');
  let units = $state<string[]>([]);
  let entries = $state<JournalEntry[]>([]);
  let next = $state('');
  let error = $state('');
  let loading = $state(true);
  // Only the answer to the latest question is shown.
  let asked = 0;
  let typing: ReturnType<typeof setTimeout> | undefined;

  async function load(more = false): Promise<void> {
    clearTimeout(typing);
    const mine = ++asked;
    loading = true;
    error = '';
    const r = await fetchJournal({ since, priority, unit, search, before: more ? next : '' });
    if (mine !== asked) return;
    loading = false;
    if (!r.ok) {
      error = r.code;
      if (!more) entries = [];
      return;
    }
    entries = more ? [...entries, ...r.entries] : r.entries;
    shown = more ? shown : page;
    next = r.next;
  }

  async function showMore(): Promise<void> {
    shown += page;
    if (shown > entries.length && next) await load(true);
  }

  function onSearch(): void {
    clearTimeout(typing);
    typing = setTimeout(() => void load(), 600);
  }

  onMount(() => {
    void load();
    void fetchServices().then((r) => {
      if (r.ok) units = r.list.services.map((s) => s.name).sort((a, b) => a.localeCompare(b));
    });
    return () => clearTimeout(typing);
  });

  const level = (p: number) => (p <= 3 ? 'error' : p === 4 ? 'warning' : p === 5 ? 'notice' : 'info');
  const tone = (p: number) => (p <= 3 ? 'critical' : p === 4 ? 'warning' : 'neutral');
  const errorText = $derived(textOf(error));

  function textOf(code: string): string {
    if (code === '') return '';
    if (code === 'journal_unavailable') return t.actLogUnavailable;
    if (code === 'rate_limited' || code === 'busy') return t.actLogWait;
    return t.actLogError;
  }
</script>

<div data-testid="activity-journal">
  <Card id="journal" title={t.actTabJournal} plain>
    <div class="bar">
      <label class="visually-hidden" for="log-since">{t.actLogSince}</label>
      <select id="log-since" bind:value={since} onchange={() => void load()} data-testid="log-since">
        {#each journalWindows as w (w)}<option value={w}>{msg(`actLogWindow.${w}`)}</option>{/each}
      </select>
      <label class="visually-hidden" for="log-level">{t.actLogLevel}</label>
      <select id="log-level" bind:value={priority} onchange={() => void load()} data-testid="log-level">
        {#each journalPriorities as p (p)}<option value={p}>{msg(`actLogPriority.${p}`)}</option>{/each}
      </select>
      <label class="visually-hidden" for="log-unit">{t.actLogSource}</label>
      <select id="log-unit" bind:value={unit} onchange={() => void load()} data-testid="log-unit">
        <option value="">{t.actLogAllSources}</option>
        <option value="kernel">{t.actLogKernel}</option>
        {#each units as u (u)}<option value={u}>{u}</option>{/each}
      </select>
      <input type="search" bind:value={search} oninput={onSearch} maxlength="100" autocomplete="off" spellcheck="false" aria-label={t.actLogSearch} placeholder={t.actLogSearch} data-testid="log-search" />
      <button type="button" onclick={() => void load()} disabled={loading} data-testid="log-reload">{t.actLogReload}</button>
    </div>

    {#if errorText}
      <EmptyState icon="warning" tone="warning" title={errorText} role="alert" />
    {/if}
    <div class="fill">
    {#if entries.length === 0}
      {#if loading}
        <p role="status">{t.actLogLoading}</p>
      {:else if !errorText}
        <p data-testid="log-empty">{next ? t.actLogNoneYet : t.actLogNone}</p>
      {/if}
    {:else}
      <ul class="lines">
        {#each entries.slice(0, shown) as e, i (i)}
          <li data-testid="log-row">
            <details>
              <summary>
                <span class="num">{formatDateTime(new Date(e.time).toISOString()) ?? t.unknownValue}</span>
                <Badge tone={tone(e.priority)}>{msg(`actLogRow.${level(e.priority)}`)}</Badge>
                <code class="unit">{e.unit}</code>
                <span class="message">{e.message}</span>
              </summary>
              <pre>{e.message}</pre>
              <p class="hint">{#if e.pid}PID {e.pid}{/if}{#if e.masked}{e.pid ? ' · ' : ''}{t.actLogMasked}{/if}</p>
            </details>
          </li>
        {/each}
      </ul>
    {/if}
    </div>
    <div class="foot">
      <p class="hint">{t.actLogNote}</p>
      {#if entries.length > shown || next}<button type="button" onclick={() => void showMore()} disabled={loading} data-testid="log-more">{t.actShowMore}</button>{/if}
    </div>
  </Card>
</div>

<style>
  .bar {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .bar input {
    flex: 1 1 14rem;
  }

  .lines {
    margin: var(--space-2) 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-sm);
  }

  li {
    border-top: 1px solid var(--color-border);
  }

  details > summary {
    display: grid;
    grid-template-columns: auto 10rem 5.5rem 13rem minmax(0, 1fr);
    gap: var(--space-2);
    align-items: center;
    padding: 0.2rem 0;
    cursor: pointer;
  }

  .unit,
  .message {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .num {
    white-space: nowrap;
  }

  pre {
    margin: var(--space-1) 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  @media (max-width: 48rem) {
    details > summary {
      grid-template-columns: auto auto auto minmax(0, 1fr);
    }

    .message {
      grid-column: 1 / -1;
    }
  }
</style>
