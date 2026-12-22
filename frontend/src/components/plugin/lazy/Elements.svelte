<script lang="ts">
  import Badge from '../../Badge.svelte';
  import EmptyState from '../../EmptyState.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import Meter from '../../Meter.svelte';
  import Notice from '../../Notice.svelte';
  import Dialog from '../../Dialog.svelte';
  import Elements from './Elements.svelte';
  import Form from './Form.svelte';
  import { fmt, msg, t } from '../../../lib/i18n';
  import { corePath, internalHref, pluginName, ptext, type Elem, type PluginEntry } from '../../../lib/plugins.svelte';
  import type { MeterLevel, Tone } from '../../../lib/ui';

  // The renderer of contract table C-4 (G8.3). Every element is drawn with a
  // component of the core; nothing a plugin sends is markup: data, values and
  // cells are text nodes, keys are looked up in the plugin's own texts, links
  // are only link_internal (a core page or a view of the same plugin) and
  // link_external through the dialog "Sie verlassen Oarfish". The service has
  // checked every answer against the contract before it reaches the page.
  interface Props {
    elems: Elem[];
    plugin: PluginEntry;
    /** The heading level of a group here: the core sets it (contract 10 rule 3). */
    level: number;
    /** Unique per contribution, for the ids of form fields. */
    prefix: string;
    busy?: boolean;
    onaction: (e: Elem, args: Record<string, string>) => void;
    onmore?: (cursor: string) => void;
  }
  let { elems, plugin, level, prefix, busy = false, onaction, onmore }: Props = $props();

  const tones: readonly string[] = ['neutral', 'success', 'information', 'warning', 'critical'];
  const tone = (s: string | undefined): Tone => (tones.includes(s ?? '') ? (s as Tone) : 'neutral');
  const levels: readonly string[] = ['ok', 'relevant', 'critical'];
  const meterLevel = (s: string | undefined): MeterLevel => (levels.includes(s ?? '') ? (s as MeterLevel) : 'ok');
  const pt = (key: string | undefined, params?: Record<string, string>) => ptext(plugin, key, params);
  const heading = $derived('h' + Math.min(Math.max(level, 2), 6));

  // link_external: the dialog of the core (contract 4.4).
  let leaving = $state<Elem | null>(null);
  // value_copy: which value was copied last.
  let copied = $state<string | null>(null);

  async function copy(e: Elem, i: number): Promise<void> {
    try {
      await navigator.clipboard.writeText(e.copy ?? '');
      copied = prefix + i;
    } catch {
      copied = null;
    }
  }

  /** The status elements that follow each other from this place on. */
  function statusRun(from: number): Elem[] {
    const end = elems.findIndex((x, n) => n > from && x.type !== 'status');
    return elems.slice(from, end < 0 ? undefined : end);
  }

  function href(e: Elem): string | null {
    return internalHref(plugin.id, e, corePath);
  }
</script>

{#each elems as e, i (i)}
  {#if e.type === 'text'}
    <p class="text">{e.text_key ? pt(e.text_key, e.params) : (e.data ?? '')}</p>
  {:else if e.type === 'status'}
    <!-- Badges that follow each other stand in one line. -->
    {#if elems[i - 1]?.type !== 'status'}
      <div class="badges">
        {#each statusRun(i) as b, bi (bi)}<Badge tone={tone(b.tone)}>{pt(b.label_key)}</Badge>{/each}
      </div>
    {/if}
  {:else if e.type === 'key_value'}
    <KeyValueList
      lined
      items={(e.rows ?? []).map((r) => ({
        label: pt(r.label_key),
        value: r.value_key ? pt(r.value_key) : (r.value ?? null),
        note: r.note_key ? pt(r.note_key) : null,
        mono: r.mono ?? false,
      }))}
    />
  {:else if e.type === 'table'}
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            {#each e.columns ?? [] as c, ci (ci)}<th scope="col">{pt(c)}</th>{/each}
            {#if (e.table_rows ?? []).some((r) => r.link || (r.actions ?? []).length > 0)}<th scope="col"><span class="visually-hidden">{t.plgMoreActions}</span></th>{/if}
          </tr>
        </thead>
        <tbody>
          {#each e.table_rows ?? [] as r, ri (ri)}
            <tr>
              {#each r.cells as cell, ci (ci)}
                <td data-label={pt((e.columns ?? [])[ci])}>
                  {#if cell.status}<Badge tone={tone(cell.status.tone)}>{pt(cell.status.label_key)}</Badge>{:else if cell.key}{pt(cell.key)}{:else}{cell.data ?? ''}{/if}
                </td>
              {/each}
              {#if r.link || (r.actions ?? []).length > 0}
                <td class="row-actions">
                  {#if r.link && href(r.link)}<a href={href(r.link)}>{pt(r.link.label_key)}</a>{/if}
                  {#each r.actions ?? [] as a, ai (ai)}
                    <button type="button" class:critical={a.tone === 'critical'} disabled={busy} onclick={() => onaction(a, {})}>{pt(a.label_key)}</button>
                  {/each}
                </td>
              {/if}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if e.cursor && onmore}
      <div><button type="button" disabled={busy} onclick={() => onmore?.(e.cursor ?? '')}>{t.plgLoadMore}</button></div>
    {/if}
  {:else if e.type === 'meter'}
    <div class="meter">
      <Meter value={typeof e.value === 'number' ? e.value * 100 : null} label={pt(e.label_key)} level={meterLevel(e.level)} />
      <p><span>{pt(e.label_key)}</span>: <span class="num">{e.value_text ?? ''}</span></p>
    </div>
  {:else if e.type === 'notice'}
    <Notice tone={tone(e.tone)}><p>{pt(e.text_key, e.params)}</p></Notice>
  {:else if e.type === 'empty'}
    <EmptyState compact title={pt(e.title_key)} description={e.description_key ? pt(e.description_key) : undefined}>
      {#if e.button}
        {@const b = e.button}
        <button type="button" disabled={busy} onclick={() => onaction(b, {})}>{pt(b.label_key)}</button>
      {/if}
    </EmptyState>
  {:else if e.type === 'group'}
    <section class="group">
      <svelte:element this={heading} class="group-title">{pt(e.title_key)}</svelte:element>
      <Elements elems={e.children ?? []} {plugin} level={level + 1} prefix="{prefix}-g{i}" {busy} {onaction} {onmore} />
    </section>
  {:else if e.type === 'action'}
    <div><button type="button" class:critical={e.tone === 'critical'} disabled={busy} onclick={() => onaction(e, {})}>{pt(e.label_key)}</button></div>
  {:else if e.type === 'form'}
    <Form {e} {plugin} prefix="{prefix}-f{i}" {busy} {onaction} />
  {:else if e.type === 'plan'}
    <section class="plan">
      <svelte:element this={heading} class="group-title">{t.plgPlanTitle}</svelte:element>
      <ul>
        {#each e.lines ?? [] as l, li (li)}
          <li><span class="kind">{msg('plgPlanKind.' + l.kind)}</span>: {pt(l.text_key)} <code>{l.data}</code></li>
        {/each}
      </ul>
    </section>
  {:else if e.type === 'progress'}
    <div class="progress">
      <progress aria-label={pt(e.phase_key) || t.plgPartLoading}></progress>
      <p>{pt(e.phase_key)}</p>
    </div>
  {:else if e.type === 'output'}
    <pre class="output">{e.data ?? ''}</pre>
  {:else if e.type === 'value_copy'}
    <div class="copy">
      <span>{pt(e.label_key)}</span>
      <code class="num">{e.copy ?? ''}</code>
      <button type="button" onclick={() => void copy(e, i)} aria-label="{t.plgCopy}: {pt(e.label_key)}">{copied === prefix + i ? t.plgCopied : t.plgCopy}</button>
    </div>
  {:else if e.type === 'link_external'}
    <div><button type="button" class="link" onclick={() => (leaving = e)}>{pt(e.label_key)}</button></div>
  {:else if e.type === 'link_internal'}
    {@const h = href(e)}
    {#if h}<p class="text"><a href={h}>{pt(e.label_key)}</a></p>{/if}
  {/if}
{/each}

{#if leaving}
  {@const target = leaving}
  <Dialog id="{prefix}-leave" title={t.plgLeaveTitle} onclose={() => (leaving = null)}>
    <p>{fmt('plgLeaveText', { name: pluginName(plugin) })}</p>
    <p><code class="address">{target.url ?? ''}</code></p>
    <p class="help">{t.plgLeaveHint}</p>
    <div class="buttons">
      <a class="button primary" href={target.url} target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer" onclick={() => (leaving = null)}>{t.plgLeaveOpen}</a>
      <button type="button" onclick={() => (leaving = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .text,
  .copy,
  .address {
    overflow-wrap: anywhere;
  }

  .text,
  .copy {
    font-size: var(--text-sm);
  }

  .badges {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .group,
  .plan,
  .meter,
  .progress {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    min-width: 0;
  }

  .group-title {
    font-size: var(--text-md);
    font-weight: var(--weight-semibold);
  }

  .table-wrap {
    overflow-x: auto;
  }

  table {
    width: 100%;
    border-collapse: collapse;
  }

  th,
  td {
    padding: var(--space-2);
    text-align: start;
    vertical-align: top;
    border-bottom: 1px solid var(--color-border);
    overflow-wrap: anywhere;
  }

  .row-actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  /* A table becomes a list on a narrow screen (C-4). */
  @media (max-width: 40rem) {
    table,
    thead,
    tbody,
    tr,
    th,
    td {
      display: block;
    }
    thead {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
    }
    tr {
      padding-block: var(--space-2);
      border-bottom: 1px solid var(--color-border);
    }
    td {
      border: 0;
      padding-block: var(--space-1);
    }
    td[data-label]::before {
      content: attr(data-label) ': ';
      color: var(--color-text-secondary);
    }
  }

  .output {
    max-height: 20rem;
    overflow: auto;
    padding: var(--space-3);
    font-family: var(--font-mono);
    font-size: var(--text-sm);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    background: var(--color-surface-muted);
    border-radius: var(--radius-md);
  }

  .copy {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .kind {
    font-weight: var(--weight-medium);
  }

  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  button.critical {
    color: var(--color-critical-fg);
    border-color: var(--color-critical-border);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-3);
  }

  a.button {
    display: inline-flex;
    align-items: center;
    min-height: var(--target-min);
    padding: var(--space-2) var(--space-4);
    font-weight: var(--weight-medium);
    color: var(--color-accent-fg);
    background: var(--color-accent);
    border: 1px solid var(--color-accent);
    border-radius: var(--radius-md);
    text-decoration: none;
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  @media (forced-colors: active) {
    a.button {
      border-color: CanvasText;
    }
  }
</style>
