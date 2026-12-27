<script lang="ts">
  import Badge from '../Badge.svelte';
  import Card from '../Card.svelte';
  import Dialog from '../Dialog.svelte';
  import FormMessage from '../FormMessage.svelte';
  import KeyValueList from '../KeyValueList.svelte';
  import Notice from '../Notice.svelte';
  import { formatBytes, formatDateTime } from '../../lib/format';
  import { fmt, has, t } from '../../lib/i18n';
  import { osGroupPackages, osListsOld, type OsGroup, type OsPackage, type OsUpdates } from '../../lib/os.svelte';
  import type { Tone } from '../../lib/ui';

  // The operating system (ADR 0014 S6): what can be updated, and the two ways
  // to install it. A new kernel has its own button, where the hardware starts the
  // previous one again by itself or, with some systems, without a way back
  // and saying so; everything else of the system is listed and not installed.
  let { os }: { os: OsUpdates } = $props();

  let asked = $state<OsGroup | null>(null);

  const plan = $derived(os.plan);
  const security = $derived(plan ? osGroupPackages(plan, 'security') : []);
  const all = $derived(plan ? osGroupPackages(plan, 'all') : []);
  const regular = $derived(plan?.packages.filter((p) => p.kind === 'regular') ?? []);
  const system = $derived(plan?.packages.filter((p) => p.kind === 'system') ?? []);
  const kernel = $derived(plan ? osGroupPackages(plan, 'kernel') : []);
  const boot = $derived(plan?.boot ?? '');
  const old = $derived(plan !== null && osListsOld(plan));
  const sum = (list: OsPackage[]): number => list.reduce((n, p) => n + p.bytes, 0);

  const badge = $derived.by<{ text: string; tone: Tone }>(() => {
    if (os.running) return { text: t.osWorking, tone: 'neutral' };
    if (!plan || old) return { text: t.osUnknown, tone: 'neutral' };
    if (all.length > 0) return { text: all.length === 1 ? t.osCountOne : fmt('osCount', { n: all.length }), tone: security.length > 0 ? 'warning' : 'information' };
    if (kernel.length > 0) return { text: t.osKernelBadge, tone: 'information' };
    return { text: t.osCurrent, tone: 'success' };
  });

  const phaseText = $derived.by(() => {
    const o = os.running?.operation;
    const key = 'osPhase.' + (o?.phase ?? '');
    return o && has(key) ? fmt('osStep', { step: o.step, steps: o.steps, what: fmt(key) }) : t.osWorking;
  });

  function confirm(): void {
    const group = asked;
    asked = null;
    if (group) void os.run('apply', group);
  }
</script>

{#snippet group(title: string, list: OsPackage[], note: string | null, testid: string)}
  {#if list.length > 0}
    <details data-testid={testid}>
      <summary>{title} <span class="count num">{list.length}</span></summary>
      {#if note}<p class="secondary">{note}</p>{/if}
      <ul>
        {#each list as p (p.name)}
          <li><span class="name">{p.name}</span> <span class="versions num">{p.from ? `${p.from} → ${p.to}` : p.to}</span></li>
        {/each}
      </ul>
    </details>
  {/if}
{/snippet}

<Card id="os" title={t.osTitle} icon="settings" data-testid="os-card">
  {#snippet aside()}{#if os.phase === 'ready' && os.reason === ''}<Badge tone={badge.tone} data-testid="os-state">{badge.text}</Badge>{/if}{/snippet}

  {#if os.phase === 'loading'}
    <p class="secondary" role="status">{t.osLoading}</p>
  {:else if os.phase === 'error'}
    <Notice tone="warning"><p>{t.osLoadError}</p></Notice>
    <div><button type="button" onclick={() => void os.load()}>{t.dashboardRetry}</button></div>
  {:else if os.reason !== ''}
    <p class="secondary" data-testid="os-unavailable">{os.reason === 'needs_component_set' ? t.osNeedsSet : t.osNoBroker}</p>
  {:else}
    {#if plan?.broken}
      <Notice tone="warning" data-testid="os-broken">
        <p>{t.osErrBroken}</p>
        <div><button type="button" disabled={os.busy} onclick={() => void os.run('repair')}>{t.osRepair}</button></div>
      </Notice>
    {/if}
    {#if boot === 'direct' && plan?.reboot}
      <Notice tone="warning" data-testid="os-kernel-direct"><p>{t.osDirectWaiting}</p></Notice>
    {/if}
    {#if boot === 'waiting'}
      <Notice tone="information" data-testid="os-kernel-waiting"><p>{t.osKernelWaiting}</p></Notice>
    {:else if boot === 'failed'}
      <Notice tone="warning" data-testid="os-kernel-failed"><p>{t.osKernelFailed}</p></Notice>
    {/if}
    {#if plan?.incomplete}
      <Notice tone="warning"><p>{t.osIncomplete}</p></Notice>
    {/if}

    {#if plan}
      <KeyValueList
        lined
        aligned
        items={[
          { label: t.osCheckedAt, value: formatDateTime(plan.refreshed_at) ?? t.updNever, testid: 'os-checked' },
          ...(all.length > 0 ? [{ label: t.updDownloadSize, value: formatBytes(sum(all)), mono: true }] : []),
          { label: t.osFree, value: formatBytes(plan.free_bytes), mono: true },
          { label: t.osReboot, value: plan.reboot ? t.osYes : t.osNo, testid: 'os-reboot' },
        ]}
      />
      <div>
        {@render group(t.osSecurity, security, null, 'os-security')}
        {@render group(t.osRegular, regular, null, 'os-regular')}
        {@render group(boot === 'direct' ? t.osSystem : t.osKernel, kernel, null, 'os-kernel')}
        {@render group(boot === 'ready' || boot === 'failed' ? t.osShownOnly : t.osSystem, system, boot === '' ? t.osSystemNoFallback : boot === 'waiting' ? null : t.osSystemNote, 'os-system')}
      </div>
      {#if plan.kept_back > 0}<p class="secondary">{fmt('osKeptBack', { n: plan.kept_back })}</p>{/if}
    {:else}
      <p class="secondary">{t.osNotYet}</p>
    {/if}

    {#if os.running}
      <p role="status" data-testid="os-progress">{phaseText}</p>
    {/if}
    {#if os.message}
      <FormMessage tone={os.message.tone} testid="os-message">{os.message.text}</FormMessage>
    {/if}

    <div class="actions">
      <button type="button" disabled={os.busy} onclick={() => void os.run('refresh')} data-testid="os-refresh">{t.osRefresh}</button>
      {#if security.length > 0 && security.length < all.length}
        <button type="button" disabled={os.busy || plan?.broken} onclick={() => (asked = 'security')} data-testid="os-apply-security">{t.osApplySecurity}</button>
      {/if}
      {#if kernel.length > 0}
        <button type="button" disabled={os.busy || plan?.broken} onclick={() => (asked = 'kernel')} data-testid="os-apply-kernel">{(boot === 'direct' ? t.osApplyKernelFirmware : t.osApplyKernel)}</button>
      {/if}
      {#if all.length > 0}
        <button type="button" class="primary" disabled={os.busy || plan?.broken} onclick={() => (asked = 'all')} data-testid="os-apply-all">{t.osApplyAll}</button>
      {/if}
    </div>
  {/if}
</Card>

{#if asked && plan}
  {@const list = asked === 'security' ? security : asked === 'kernel' ? kernel : all}
  <Dialog id="os-confirm" title={asked === 'security' ? t.osApplySecurity : asked === 'kernel' ? (boot === 'direct' ? t.osApplyKernelFirmware : t.osApplyKernel) : t.osApplyAll} onclose={() => (asked = null)}>
    <p>{fmt('osConfirm', { n: list.length, size: formatBytes(sum(list)) ?? '' })}</p>
    {#if asked === 'kernel'}
      <p>{boot === 'direct' ? t.osDirectConfirm : t.osKernelConfirm}</p>
      <p data-testid="os-kernel-risk">{boot === 'direct' ? t.osDirectRisk : t.osKernelRisk}</p>
    {:else}
      <p>{t.osNoRollback}</p>
    {/if}
    <div class="actions">
      <button type="button" class="primary" onclick={confirm} data-testid="os-confirm-submit">{t.osInstall}</button>
      <button type="button" onclick={() => (asked = null)}>{t.updCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .secondary {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  details {
    padding: var(--space-2) 0;
    border-bottom: 1px solid var(--color-border);
    font-size: var(--text-sm);
  }

  summary {
    cursor: pointer;
    font-weight: var(--weight-medium);
  }

  .count {
    color: var(--color-text-secondary);
  }

  /* A long list scrolls inside its group, so the card keeps its height. */
  ul {
    max-height: 14rem;
    overflow: auto;
    margin-top: var(--space-2);
  }

  li {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0 var(--space-3);
    overflow-wrap: anywhere;
  }

  .versions {
    color: var(--color-text-secondary);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
    justify-content: flex-end;
    margin-top: auto;
  }
</style>
