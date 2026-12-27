<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../../Badge.svelte';
  import EmptyState from '../../EmptyState.svelte';
  import Notice from '../../Notice.svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import Elements from './Elements.svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { fmt, t } from '../../../lib/i18n';
  import {
    fetchView,
    pluginErrorKey,
    pluginName,
    ptext,
    sendAction,
    type Elem,
    type Fetched,
    type PluginEntry,
    type ViewAnswer,
    type ViewQuery,
  } from '../../../lib/plugins.svelte';

  // One contribution of a plugin in its place: it asks for the view when it is
  // shown, renders the answer, and shows the states of contract table C-6 in
  // the core's words. The core page around it has rendered its own content
  // already; nothing here delays it, and a failure stays inside this part.
  interface Props {
    plugin: PluginEntry;
    query: ViewQuery;
    /** The heading level of a group inside (contract 10 rule 3). */
    level: number;
    /** The point an action of this view is sent at (the view of an object action is a page view). */
    actionPoint?: string;
    /** A dashboard card: the last answer stays with "Veraltet"; asked again at most every interval while the page is visible. */
    card?: boolean;
    refreshMs?: number;
  }
  let { plugin, query, level, actionPoint, card = false, refreshMs }: Props = $props();

  type Phase = 'loading' | 'ready' | 'error' | 'failed';
  let phase = $state<Phase>('loading');
  let answer = $state<ViewAnswer | null>(null);
  let errorKey = $state<string>('plgPartError');
  let cursor = $state<string | undefined>(undefined);
  let busy = $state(false);
  let result = $state<Elem[] | null>(null);
  let actionError = $state<string | null>(null);
  let confirming = $state<{ e: Elem; args: Record<string, string> } | null>(null);
  const prefix = $derived(`plg-${plugin.id}-${query.point.replace('.', '-')}-${query.view}`);
  const needsAdmin = $derived(plugin.contributions.some((c) => c.needs_admin));

  async function load(): Promise<void> {
    if (plugin.state === 'failed') {
      phase = 'failed';
      return;
    }
    if (!answer) phase = 'loading';
    const r = await fetchView({ ...query, cursor });
    if (r.ok) {
      answer = r.value;
      phase = 'ready';
      return;
    }
    errorKey = r.code === 'plugin_error' || r.code === 'plugin_failed' || r.code === 'shape' ? 'plgPartError' : pluginErrorKey(r.code);
    // A card keeps its last answer, marked "Veraltet" (C-6).
    phase = card && answer ? 'ready' : 'error';
    if (card && answer) answer = { ...answer, stale: true };
  }

  onMount(() => {
    void load();
    if (!refreshMs) return;
    const timer = setInterval(() => {
      if (document.visibilityState === 'visible' && !busy) void load();
    }, refreshMs);
    return () => clearInterval(timer);
  });

  function more(next: string): void {
    cursor = next;
    void load();
  }

  function act(e: Elem, args: Record<string, string>): void {
    if (e.confirm_key) {
      confirming = { e, args };
      return;
    }
    void run(e, args);
  }

  async function run(e: Elem, args: Record<string, string>): Promise<void> {
    confirming = null;
    if (!e.action) return;
    busy = true;
    actionError = null;
    result = null;
    const send = () =>
      sendAction({ id: plugin.id, point: actionPoint ?? query.point, name: e.action ?? '', object: '', ref: '', args });
    const r: Fetched<ViewAnswer> | null = needsAdmin ? await withAdmin(send, (x) => !x.ok && x.code === 'admin_required') : await send();
    busy = false;
    if (r === null) return; // the person cancelled the password dialog: nothing was sent
    if (r.ok) {
      result = r.value.elements;
      void load(); // the service dropped what it held of this plugin
    } else {
      actionError = r.code === 'plugin_error' || r.code === 'plugin_failed' || r.code === 'shape' ? t.plgActionFailed : t[pluginErrorKey(r.code)];
    }
  }
  let auth = $state<ReturnType<typeof AdminField>>();
</script>

<div class="part" data-state={phase} data-testid={prefix}>
  {#if phase === 'failed'}
    <EmptyState compact icon="warning" tone="warning" title={t.plgPartFailed} role="alert">
      <a href="#/plugins">{t.plgToPluginsPage}</a>
    </EmptyState>
  {:else if phase === 'loading'}
    <p role="status" class="secondary">{t.plgPartLoading}</p>
  {:else if phase === 'error'}
    <EmptyState compact icon="warning" tone="warning" title={card ? t.plgPartUnavailable : t[errorKey as 'plgPartError']} role="alert">
      <button type="button" onclick={() => void load()}>{t.plgRetry}</button>
    </EmptyState>
  {:else if answer}
    {#if answer.stale}<div><Badge tone="neutral">{t.staleBadge}</Badge></div>{/if}
    <Elements elems={answer.elements} {plugin} {level} {prefix} {busy} onaction={act} onmore={query.point === 'page' ? more : undefined} />
  {/if}
  <div class="result" role="status">
    {#if result}
      <Elements elems={result} {plugin} {level} prefix="{prefix}-result" {busy} onaction={act} />
    {/if}
  </div>
  {#if actionError}
    <Notice tone="critical" role="alert"><p>{actionError}</p></Notice>
  {/if}
</div>

{#if confirming}
  {@const c = confirming}
  <Dialog id="{prefix}-confirm" title={t.plgConfirmTitle} onclose={() => (confirming = null)}>
    <p>{ptext(plugin, c.e.label_key)}</p>
    <p class="secondary">{fmt('plgConfirmFrom', { name: pluginName(plugin) })} {ptext(plugin, c.e.confirm_key)}</p>
    {#if needsAdmin}<AdminField bind:this={auth} />{/if}
    <div class="buttons">
      <button type="button" class="primary" onclick={async () => (await auth?.confirm()) !== false && void run(c.e, c.args)}>{t.plgConfirmRun}</button>
      <button type="button" onclick={() => (confirming = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .part,
  .result {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
    min-width: 0;
  }

  .result:empty {
    display: none;
  }

  .secondary {
    color: var(--color-text-secondary);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-3);
  }
</style>
