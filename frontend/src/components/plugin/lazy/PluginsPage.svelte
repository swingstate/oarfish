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

  const publisherText = (d: PluginDetail | undefined) => (d?.publisher ? (has('plgPublisher.' + d.publisher) ? msg('plgPublisher.' + d.publisher) : d.publisher) : '');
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

  const hostRef: Record<string, string> = { firewall_backend: 'hostFirewall.', network_backend: 'hostBackend.', manager: 'hostManager.' };

  /** A fact of the host in plain words. An active unit only means that its service runs: a firewall may still be off. */
  function hostFact(f: PluginDetail['host_facts'][number]): string {
    const key = (hostRef[f.kind] ?? '') + f.ref;
    const state = has('plgHostState.' + f.state) ? msg('plgHostState.' + f.state) : f.state;
    return fmt('hostNamed', { name: hostRef[f.kind] && has(key) ? msg(key) : f.ref, state });
  }

  /** What the install and approval dialog says besides the capabilities (specification 7.3). */
  function dialogItems(d: PluginDetail): KeyValueItem[] {
    // The extension itself brings no package; its software follows in a step of its own.
    const later = d.capabilities.some((c) => c.id.startsWith('package.install:'));
    const name = pluginName(d.plugin);
    const codes = (list: string[], none: string) => (list.length > 0 ? list.join(', ') : none);
    return [
      { label: t.plgDialogPlatforms, value: [...d.platforms.arch, ...d.platforms.os_adapters.map((a) => (has('adapter.' + a) ? msg('adapter.' + a) : a))].join(', ') },
      { label: t.plgDialogPackages, value: codes(d.packages, later ? fmt('plgDialogLaterPackages', { name }) : t.plgDialogNoPackages) },
      { label: t.plgDialogEffects, value: codes(d.effects, later ? fmt('plgDialogLaterEffects', { name }) : t.plgDialogNoEffects) },
      {
        label: t.plgDialogHost,
        value: d.host_read !== 'known' ? t.plgDialogHostUnknown : d.host_facts.length === 0 ? t.plgDialogNoHost : d.host_facts.map(hostFact).join(', '),
        testid: 'plg-dialog-host',
      },
      { label: t.plgDialogData, value: fmt('plgDialogDataLine', { size: formatBytes(d.state_max_bytes ?? 0) ?? '' }) },
      { label: t.plgDialogRemoval, value: d.keeps_packages && (later || d.packages.length > 0) ? `${t.plgDialogRemovalLine} ${t.plgDialogRemovalPackages}` : t.plgDialogRemovalLine },
    ];
  }

  const capText = (id: string) => (has('plgCap.' + id) ? msg('plgCap.' + id) : id);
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
                  {#each p.contributions.filter((c) => c.point === 'page') as c (c.view)}
                    <a class="button" href="#/x/{p.id}/{c.view}" aria-label={fmt('plgOpenPageOf', { name: pluginName(p) })}>{t.plgOpenPage}</a>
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
  {@const d = dialog.detail}
  {@const p = d.plugin}
  {@const op = dialog.kind}
  <Dialog id="plg-{op}" title={fmt(op === 'install' ? 'plgDialogInstall' : 'plgDialogApprove', { name: pluginName(p) })} busy={busy !== null} onclose={() => (dialog = null)}>
    <div>
      <p>{ptext(p, p.summary_key)}</p>
      <p class="hint" data-testid="plg-dialog-origin">{t.plgPublisher}: {publisherText(d) || t.unavailableValue} · {t.plgVersion} {p.version ?? t.unavailableValue}</p>
    </div>
    <section>
      <h3 class="overline">{t.plgDialogCaps}</h3>
      <ul data-testid="plg-dialog-caps">
        {#each d.capabilities as c (c.id)}
          <li>
            <p>{capText(c.id)}</p>
            <p class="hint">{fmt('plgDialogReason', { reason: ptext(p, c.reason_key) })}</p>
          </li>
        {/each}
      </ul>
    </section>
    <KeyValueList lined aligned items={dialogItems(d)} />
    <p class="hint">{t.plgDialogAdmin}</p>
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
    <p class="hint" id="plg-remove-help">{t.plgRemoveDataHelp}</p>
    <p class="hint">{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy !== null} onclick={() => void run(p, deleteData ? 'remove' : 'remove_keep')} data-testid="plg-remove-confirm">{t.plgConfirmRemove}</button>
      <button type="button" disabled={busy !== null} onclick={() => (dialog = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .page,
  section {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
  }

  .page {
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

  ul {
    display: grid;
    gap: var(--space-1);
    padding-inline-start: var(--space-4);
    font-size: var(--text-sm);
    list-style: disc;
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
