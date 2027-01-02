<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../../Badge.svelte';
  import Card from '../../Card.svelte';
  import EmptyState from '../../EmptyState.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import Notice from '../../Notice.svelte';
  import PageHeader from '../../PageHeader.svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import GrantDialog from './GrantDialog.svelte';
  import PluginCostLine from './PluginCostLine.svelte';
  import { fetchUsage, type Usage } from '../../../lib/usage';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { sectionHref } from '../../../lib/connectivity';
  import { loadFilesAvailable } from '../../../lib/files.svelte';
  import { fmt, has, msg, t } from '../../../lib/i18n';
  import { showToast } from '../../../lib/toast.svelte';
  import {
    fetchPluginDetail,
    loadPlugins,
    managePlugin,
    pluginErrorKey,
    pluginName,
    pluginsOverview,
    ptext,
    publisherText,
    type ManageOp,
    type ManageResult,
    type PluginDetail,
    type PluginEntry,
  } from '../../../lib/plugins.svelte';
  import type { KeyValueItem, Tone } from '../../../lib/ui';

  // The page "Erweiterungen" (specification 7.2, 7.3; ADR 0015 P6; G8.3). It
  // reads the broker's registry when it opens (fresh=1) and shows each plugin
  // that fits this device with its state and the core's reason. Every change
  // goes through the administration mode; the dialogs and all their texts are
  // the core's. With the emergency switch set, or without the broker, the page
  // says so and offers no change (fail closed).
  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let details = $state<Record<string, PluginDetail>>({});
  let busy = $state<string | null>(null);
  let message = $state<{ id: string; text: string; tone: Tone } | null>(null);
  let dialog = $state<{ kind: 'install' | 'approve'; detail: PluginDetail } | { kind: 'remove'; plugin: PluginEntry } | null>(null);
  let deleteData = $state(true);

  const overview = $derived(pluginsOverview());
  const usable = $derived(overview?.system === 'ok');

  async function load(): Promise<void> {
    if (!overview) phase = 'loading';
    const o = await loadPlugins(true);
    if (!o) {
      phase = 'error';
      return;
    }
    phase = 'ready';
    // The menu entry Dateien follows its plugin.
    if (o.plugins.some((p) => p.id === 'files')) void loadFilesAvailable();
    for (const p of o.plugins) void loadDetail(p.id);
  }

  async function loadDetail(id: string): Promise<void> {
    const r = await fetchPluginDetail(id);
    if (r.ok) details[id] = r.value;
  }

  // The live values: a second reading follows, because the processor share
  // needs two.
  let usage = $state<Usage | null>(null);
  onMount(() => {
    void load();
    let again: ReturnType<typeof setTimeout> | undefined;
    let alive = true;
    const read = async (): Promise<void> => {
      const u = await fetchUsage();
      if (alive && u) usage = u;
    };
    void read().then(() => {
      if (alive) again = setTimeout(() => void read(), 3000);
    });
    return () => {
      alive = false;
      clearTimeout(again);
    };
  });

  const stateTone = (s: string): Tone =>
    s === 'active' ? 'success' : s === 'failed' || s === 'incompatible' ? 'critical' : s === 'needs_approval' ? 'warning' : 'neutral';

  function stateText(s: string): string {
    return has('plgState.' + s) ? msg('plgState.' + s) : s;
  }

  /** Done, or what is left of the shares of Files. */
  function doneText(r: ManageResult): { text: string; tone: Tone } {
    if (r.shares && !r.shares.known) return { text: t.plgSharesUnknown, tone: 'warning' };
    if (r.shares && r.shares.connected.length > 0) return { text: fmt('plgSharesLeft', { names: r.shares.connected.join(', ') }), tone: 'warning' };
    return { text: t.plgDone, tone: 'success' };
  }

  async function run(p: PluginEntry, op: ManageOp): Promise<void> {
    busy = p.id;
    message = null;
    const send = () => managePlugin(p.id, op);
    const r = op === 'retry' ? await send() : await withAdmin(send, (x) => !x.ok && x.code === 'admin_required');
    busy = null;
    dialog = null;
    if (r === null) return; // cancelled: nothing was sent
    const said: { text: string; tone: Tone } = r.ok ? doneText(r.value) : { text: t[pluginErrorKey(r.code)], tone: 'critical' };
    if (said.tone === 'success') showToast(said.text);
    else message = { id: p.id, ...said };
    await load();
  }

  async function openDialog(p: PluginEntry, kind: 'install' | 'approve'): Promise<void> {
    const r = await fetchPluginDetail(p.id);
    if (!r.ok) {
      message = { id: p.id, text: t[pluginErrorKey(r.code)], tone: 'critical' };
      return;
    }
    details[p.id] = r.value;
    dialog = { kind, detail: r.value };
  }

  /** The line under the name: who made it and its version. */
  const origin = (p: PluginEntry) => [publisherText(details[p.id]), p.version].filter(Boolean).join(' · ');

  function facts(p: PluginEntry): KeyValueItem[] {
    const d = details[p.id];
    const rows: KeyValueItem[] = [];
    if (p.failures > 0) rows.push({ label: t.plgFailures, value: String(p.failures), mono: true });
    // diagnostic.probe: only on the plugin's own entry (D-C124 item 3).
    if (p.state === 'active' && d?.diagnostic_provided) {
      rows.push({ label: t.plgDiagnostic, value: d.diagnostic?.state === 'ready' ? t.plgDiagnosticReady : t.plgDiagnosticNone });
    }
    return rows;
  }
  /** Where "Öffnen" leads: the plugin's own pages, else its part of the page Netzwerk. */
  function openTargets(p: PluginEntry): string[] {
    const pages = p.contributions.filter((c) => c.point === 'page').map((c) => (p.id === 'files' ? '#/files' : p.id === 'monitor' ? '#/activity/monitoring' : `#/x/${p.id}/${c.view}`));
    if (pages.length > 0) return pages;
    return p.contributions.some((c) => c.point === 'section' && c.page === 'network') ? [sectionHref(p.id)] : [];
  }
  let auth = $state<ReturnType<typeof AdminField>>();
</script>

<div class="page">
  <PageHeader title={t.navPlugins} />
  {#if overview && overview.system === 'disabled'}
    <EmptyState icon="warning" tone="warning" title={t.plgDisabled} description={t.plgDisabledHint} role="alert" titleTestid="plg-disabled" />
  {:else if overview && overview.system !== 'ok'}
    <EmptyState icon="warning" tone="warning" title={t.plgUnreachable} description={t.plgUnreachableHint} role="alert" titleTestid="plg-unreachable" />
  {/if}

  {#if phase === 'loading'}
    <p role="status">{t.plgLoading}</p>
  {:else if phase === 'error'}
    <EmptyState icon="warning" tone="warning" title={t.plgLoadError} role="alert">
      <button type="button" onclick={() => void load()}>{t.plgReload}</button>
    </EmptyState>
  {:else if overview}
    {#if overview.plugins.length === 0}
      <EmptyState title={t.plgNone} titleTestid="plg-none" />
    {:else}
      <h2 class="visually-hidden">{t.plgListHeading}</h2>
      <div class="list">
        {#each overview.plugins as p (p.id)}
          <Card id="plg-entry-{p.id}" title={pluginName(p)} icon="puzzle" sub={origin(p)} data-testid="plg-entry-{p.id}">
            {#snippet aside()}<Badge tone={stateTone(p.state)} data-testid="plg-state-{p.id}">{stateText(p.state)}</Badge>{/snippet}
            <div class="text">
              <p>{ptext(p, p.summary_key)}</p>
              {#if p.state === 'unavailable' && p.reason_detail && has('plgReasonDetail.' + p.reason_detail)}
                <p data-testid="plg-reason-{p.id}">{fmt('plgNotOffered', { reason: msg('plgReasonDetail.' + p.reason_detail) })}</p>
              {:else if p.reason && has('plgReason.' + p.reason)}
                <p data-testid="plg-reason-{p.id}">{msg('plgReason.' + p.reason)}</p>
              {/if}
            </div>
            {#if p.state === 'active'}<PluginCostLine id={p.id} {usage} />{/if}
            {#if facts(p).length > 0}<KeyValueList lined items={facts(p)} />{/if}
            {#if message && message.id === p.id}
              <Notice tone={message.tone} role={message.tone === 'critical' ? 'alert' : 'status'}><p>{message.text}</p></Notice>
            {/if}
            {#if usable && p.state !== 'unavailable'}
              <div class="buttons">
                {#if p.state === 'available'}
                  <button type="button" class="primary" disabled={busy !== null} onclick={() => void openDialog(p, 'install')} data-testid="plg-install">{t.plgInstall}</button>
                {/if}
                {#if p.state === 'needs_approval'}
                  <button type="button" class="primary" disabled={busy !== null} onclick={() => void openDialog(p, 'approve')} data-testid="plg-approve">{t.plgApprove}</button>
                {/if}
                {#if p.state === 'installed'}
                  <button type="button" class="primary" disabled={busy !== null} onclick={() => void run(p, 'activate')} data-testid="plg-activate">{t.plgActivate}</button>
                {/if}
                {#if p.state === 'failed'}
                  <button type="button" class="primary" disabled={busy !== null} onclick={() => void run(p, 'retry')} data-testid="plg-retry">{t.plgRetry}</button>
                {/if}
                {#if p.state === 'active' || p.state === 'needs_approval' || p.state === 'failed'}
                  <button type="button" disabled={busy !== null} onclick={() => void run(p, 'deactivate')} data-testid="plg-deactivate">{t.plgDeactivate}</button>
                {/if}
                {#if p.state === 'active'}
                  {#each openTargets(p) as href (href)}
                    <a class="open-button" {href} aria-label={fmt('plgOpenPageOf', { name: pluginName(p) })}>{t.plgOpenPage}</a>
                  {/each}
                {/if}
                {#if p.state !== 'available'}
                  <button type="button" disabled={busy !== null} onclick={() => ((deleteData = true), (dialog = { kind: 'remove', plugin: p }))} data-testid="plg-remove">{t.plgRemove}</button>
                {/if}
              </div>
            {/if}
          </Card>
        {/each}
      </div>
      <p class="hint">{t.plgIntro}</p>
    {/if}
  {/if}
</div>

{#if dialog && dialog.kind !== 'remove'}
  {@const { kind, detail } = dialog}
  <GrantDialog {kind} {detail} busy={busy !== null} onconfirm={() => void run(detail.plugin, kind)} onclose={() => (dialog = null)} />
{:else if dialog && dialog.kind === 'remove'}
  {@const p = dialog.plugin}
  <Dialog id="plg-remove" title={fmt('plgRemoveTitle', { name: pluginName(p) })} busy={busy !== null} onclose={() => (dialog = null)}>
    <p>{t.plgRemoveText}</p>
    <label class="check">
      <input type="checkbox" bind:checked={deleteData} aria-describedby="plg-remove-help" data-testid="plg-remove-data" />
      <span>{t.plgRemoveData}</span>
    </label>
    <p class="hint" id="plg-remove-help">{t.plgRemoveDataHelp}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy !== null} onclick={async () => (await auth?.confirm()) !== false && void run(p, deleteData ? 'remove' : 'remove_keep')} data-testid="plg-remove-confirm">{t.plgConfirmRemove}</button>
      <button type="button" disabled={busy !== null} onclick={() => (dialog = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
  }

  /* Three cards in a row on a laptop, one on a phone. */
  .list {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 20rem), 1fr));
    gap: var(--grid-gap);
  }

  /* The buttons of neighbouring cards stand on one line. */
  .list :global(.card > .body) {
    flex: 1;
    grid-template-rows: 1fr;
    align-content: end;
  }

  .text {
    display: grid;
    align-content: start;
    gap: var(--space-1);
    font-size: var(--text-sm);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .check {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: var(--target-min);
    font-weight: var(--weight-medium);
  }

</style>
