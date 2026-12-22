<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../../Badge.svelte';
  import Card from '../../Card.svelte';
  import EmptyState from '../../EmptyState.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import Notice from '../../Notice.svelte';
  import PageHeader from '../../PageHeader.svelte';
  import Dialog from '../../Dialog.svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { formatBytes } from '../../../lib/format';
  import { fmt, has, msg, t } from '../../../lib/i18n';
  import {
    fetchPluginDetail,
    loadPlugins,
    managePlugin,
    pluginErrorKey,
    pluginName,
    pluginsOverview,
    ptext,
    type ManageOp,
    type PluginDetail,
    type PluginEntry,
  } from '../../../lib/plugins.svelte';
  import type { Tone } from '../../../lib/ui';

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
    for (const p of o.plugins) void loadDetail(p.id);
  }

  async function loadDetail(id: string): Promise<void> {
    const r = await fetchPluginDetail(id);
    if (r.ok) details[id] = r.value;
  }

  onMount(() => void load());

  const stateTone = (s: string): Tone =>
    s === 'active' ? 'success' : s === 'failed' || s === 'incompatible' ? 'critical' : s === 'needs_approval' ? 'warning' : 'neutral';

  function stateText(s: string): string {
    return has('plgState.' + s) ? msg('plgState.' + s) : s;
  }

  async function run(p: PluginEntry, op: ManageOp): Promise<void> {
    busy = p.id;
    message = null;
    const send = () => managePlugin(p.id, op);
    const r = op === 'retry' ? await send() : await withAdmin(send, (x) => !x.ok && x.code === 'admin_required');
    busy = null;
    dialog = null;
    if (r === null) return; // cancelled: nothing was sent
    message = r.ok ? { id: p.id, text: t.plgDone, tone: 'success' } : { id: p.id, text: t[pluginErrorKey(r.code)], tone: 'critical' };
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

  function facts(p: PluginEntry): { label: string; value: string | null; mono?: boolean }[] {
    const d = details[p.id];
    const rows: { label: string; value: string | null; mono?: boolean }[] = [
      { label: t.plgVersion, value: p.version ?? null, mono: true },
      { label: t.plgPublisher, value: d?.publisher ? (has('plgPublisher.' + d.publisher) ? msg('plgPublisher.' + d.publisher) : d.publisher) : null },
    ];
    if (p.state === 'active' || p.state === 'failed' || p.failures > 0) rows.push({ label: t.plgFailures, value: String(p.failures), mono: true });
    // diagnostic.probe: only on the plugin's own entry (D-C124 item 3).
    if (p.state === 'active' && d?.diagnostic_provided) {
      rows.push({ label: t.plgDiagnostic, value: d.diagnostic?.state === 'ready' ? t.plgDiagnosticReady : t.plgDiagnosticNone });
    }
    return rows;
  }

  const capText = (id: string) => (has('plgCap.' + id) ? msg('plgCap.' + id) : id);
</script>

<div class="page">
  <PageHeader title={t.navPlugins} />
  <p class="secondary">{t.plgIntro}</p>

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
          <Card id="plg-entry-{p.id}" title={pluginName(p)} icon="chip" wide data-testid="plg-entry-{p.id}">
            <p>{ptext(p, p.summary_key)}</p>
            <div class="state">
              <Badge tone={stateTone(p.state)} data-testid="plg-state-{p.id}">{stateText(p.state)}</Badge>
              {#if p.state === 'unavailable' && p.reason_detail && has('plgReasonDetail.' + p.reason_detail)}
                <p data-testid="plg-reason-{p.id}">{fmt('plgNotOffered', { reason: msg('plgReasonDetail.' + p.reason_detail) })}</p>
              {:else if p.reason && has('plgReason.' + p.reason)}
                <p data-testid="plg-reason-{p.id}">{msg('plgReason.' + p.reason)}</p>
              {/if}
            </div>
            <KeyValueList items={facts(p)} />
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
                {#if p.state !== 'available'}
                  <button type="button" disabled={busy !== null} onclick={() => ((deleteData = true), (dialog = { kind: 'remove', plugin: p }))} data-testid="plg-remove">{t.plgRemove}</button>
                {/if}
              </div>
            {/if}
            {#if p.state === 'active'}
              {#each p.contributions.filter((c) => c.point === 'page') as c (c.view)}
                <p><a href="#/x/{p.id}/{c.view}" aria-label={fmt('plgOpenPageOf', { name: pluginName(p) })}>{t.plgOpenPage}</a></p>
              {/each}
            {/if}
          </Card>
        {/each}
      </div>
    {/if}
  {/if}
</div>

{#if dialog && dialog.kind !== 'remove'}
  {@const d = dialog.detail}
  {@const p = d.plugin}
  {@const op = dialog.kind}
  <Dialog id="plg-{op}" title={fmt(op === 'install' ? 'plgDialogInstall' : 'plgDialogApprove', { name: pluginName(p) })} busy={busy !== null} onclose={() => (dialog = null)}>
    <section>
      <h3>{t.plgDialogPurpose}</h3>
      <p>{ptext(p, p.summary_key)}</p>
      <KeyValueList
        items={[
          { label: t.plgPublisher, value: d.publisher ? (has('plgPublisher.' + d.publisher) ? msg('plgPublisher.' + d.publisher) : d.publisher) : null },
          { label: t.plgVersion, value: p.version ?? null, mono: true },
          { label: t.plgDialogPlatforms, value: [...d.platforms.arch, ...d.platforms.os_adapters.map((a) => (has('adapter.' + a) ? msg('adapter.' + a) : a))].join(', ') },
        ]}
      />
    </section>
    <section>
      <h3>{t.plgDialogCaps}</h3>
      <ul data-testid="plg-dialog-caps">
        {#each d.capabilities as c (c.id)}
          <li>
            <p>{capText(c.id)}</p>
            <p class="secondary">{fmt('plgDialogReason', { reason: ptext(p, c.reason_key) })}</p>
          </li>
        {/each}
      </ul>
    </section>
    <section>
      <h3>{t.plgDialogPackages}</h3>
      {#if d.packages.length === 0}<p>{t.plgDialogNoPackages}</p>{:else}<ul>{#each d.packages as pk (pk)}<li><code>{pk}</code></li>{/each}</ul>{/if}
    </section>
    <section>
      <h3>{t.plgDialogEffects}</h3>
      {#if d.effects.length === 0}<p>{t.plgDialogNoEffects}</p>{:else}<ul>{#each d.effects as ef (ef)}<li><code>{ef}</code></li>{/each}</ul>{/if}
    </section>
    <section>
      <h3>{t.plgDialogHost}</h3>
      {#if d.host_read !== 'known'}
        <p>{t.plgDialogHostUnknown}</p>
      {:else if d.host_facts.length === 0}
        <p data-testid="plg-dialog-nohost">{t.plgDialogNoHost}</p>
      {:else}
        <ul>{#each d.host_facts as f (f.preflight)}<li><code>{f.kind}/{f.ref}</code>: {f.state}</li>{/each}</ul>
      {/if}
    </section>
    <section>
      <h3>{t.plgDialogData}</h3>
      <p>{fmt('plgDialogDataLine', { size: formatBytes(d.state_max_bytes ?? 0) ?? '' })}</p>
      <h3>{t.plgDialogRemoval}</h3>
      <p>{t.plgDialogRemovalLine}</p>
      {#if d.keeps_packages && d.packages.length > 0}<p>{t.plgDialogRemovalPackages}</p>{/if}
    </section>
    <p>{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy !== null} onclick={() => void run(p, op)} data-testid="plg-dialog-confirm">{op === 'install' ? t.plgConfirmInstall : t.plgConfirmApprove}</button>
      <button type="button" disabled={busy !== null} onclick={() => (dialog = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{:else if dialog && dialog.kind === 'remove'}
  {@const p = dialog.plugin}
  <Dialog id="plg-remove" title={fmt('plgRemoveTitle', { name: pluginName(p) })} busy={busy !== null} onclose={() => (dialog = null)}>
    <p>{t.plgRemoveText}</p>
    <label class="check">
      <input type="checkbox" bind:checked={deleteData} aria-describedby="plg-remove-help" data-testid="plg-remove-data" />
      <span>{t.plgRemoveData}</span>
    </label>
    <p class="secondary" id="plg-remove-help">{t.plgRemoveDataHelp}</p>
    <p>{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy !== null} onclick={() => void run(p, deleteData ? 'remove' : 'remove_keep')} data-testid="plg-remove-confirm">{t.plgConfirmRemove}</button>
      <button type="button" disabled={busy !== null} onclick={() => (dialog = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .page,
  .list,
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
  }

  .page {
    gap: var(--space-4);
  }

  h3 {
    font-size: var(--text-md);
    font-weight: var(--weight-semibold);
  }

  ul {
    display: grid;
    gap: var(--space-2);
    padding-inline-start: var(--space-4);
    list-style: disc;
  }

  .state,
  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
  }

  .check {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: var(--target-min);
    font-weight: var(--weight-medium);
  }

  .secondary {
    color: var(--color-text-secondary);
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
</style>
