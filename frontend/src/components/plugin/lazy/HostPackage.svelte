<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import ActionRow from '../../ActionRow.svelte';
  import Notice from '../../Notice.svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { fmt, has, t } from '../../../lib/i18n';
  import {
    fetchControl,
    fetchHostObject,
    fetchPackageOperation,
    pluginErrorKey,
    pluginName,
    sendControl,
    startPackage,
    type HostObject,
    type PackageOperation,
    type PackagePlan,
    type PluginEntry,
  } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';

  // The core's own installation and removal beside a plugin's section (ADR
  // 0016 T2, T9). The core offers them, asks in its own dialog and follows the
  // operation; the plugin takes no part and cannot word or open any of it.
  // Nothing is asked for while no operation runs.
  interface Props {
    plugin: PluginEntry;
    onchanged: () => void;
    /** The time between two questions for the step; tests use a short one. */
    pollMs?: number;
    /** Lines without the explaining sentence, both removals in one line. */
    compact?: boolean;
  }
  let { plugin, onchanged, pollMs = 2000, compact = false }: Props = $props();

  let object = $state<HostObject | null>(null);
  let planned = $state<PackagePlan | null>(null);
  let removing = $state(false);
  let switching = $state(false);
  // The removal asked for: of what Oarfish installed, or everything.
  let purging = $state(false);
  // Signed in: the dialog of the removal first offers the sign-out (T9).
  let signedIn = $state(false);
  let signedOut = $state(false);
  let signOutError = $state<string | null>(null);
  let busy = $state(false);
  let running = $state(false);
  let step = $state<PackageOperation | null>(null);
  let error = $state<string | null>(null);
  let done = $state<string | null>(null);
  // The containers plugin installs an engine: its name stands in the texts, not the plugin's.
  const name = $derived(plugin.id === 'containers' ? 'Podman' : pluginName(plugin));

  let timer: ReturnType<typeof setTimeout> | undefined;
  let alive = true;
  onDestroy(() => {
    alive = false;
    clearTimeout(timer);
  });

  const phaseKeys: Record<string, string> = {
    checking: 'pkgPhaseChecking',
    refreshing: 'pkgPhaseRefreshing',
    planning: 'pkgPhasePlanning',
    installing: 'pkgPhaseInstalling',
    removing: 'pkgPhaseRemoving',
    writing: 'pkgPhaseWriting',
    verifying: 'pkgPhaseVerifying',
  };
  const phase = $derived(fmt(phaseKeys[step?.phase ?? ''] ?? 'pkgPhaseStart', { object: name }));

  // A code with no sentence of its own is named, so that it can be reported.
  const errorText = (code: string): string =>
    has('hostErr.' + code) ? fmt('hostErr.' + code, { object: name }) : pluginErrorKey(code) === 'plgErrUnknown' ? `${t.plgErrUnknown} (${code})` : t[pluginErrorKey(code)];
  const megabytes = (bytes: number): number => Math.round(bytes / 1e5) / 10;

  /** What the installation does, one fact per row (ADR 0016 T2, T5, T8; specification 7.3). */
  const planItems = $derived.by((): KeyValueItem[] => {
    if (!planned) return [];
    const p = planned;
    const text = (key: string) => fmt(key, { object: name });
    if (plugin.id === 'containers') {
      return [
        { label: t.pkgRowSource, value: fmt('pkgEngineSource', { distribution: p.distribution }) },
        { label: t.pkgPackages, value: p.packages.map((x) => fmt(x.upgrade ? 'pkgUpgrade' : 'pkgNew', { name: x.name, version: x.version })).join(', '), testid: 'pkg-packages' },
        { label: t.pkgRowSize, value: fmt('pkgSizes', { download: megabytes(p.download_bytes), installed: megabytes(p.installed_kib * 1024), free: megabytes(p.free_bytes) }) },
        { label: t.pkgRowUser, value: text('pkgEngineUser') },
        { label: t.pkgRowService, value: text('pkgEngineAutostart') },
        { label: t.pkgRowNetwork, value: text('pkgEngineSystem') },
      ];
    }
    return [
      { label: t.pkgRowSource, value: fmt('pkgSource', { distribution: p.distribution }) },
      { label: t.pkgPackages, value: p.packages.map((x) => fmt(x.upgrade ? 'pkgUpgrade' : 'pkgNew', { name: x.name, version: x.version })).join(', '), testid: 'pkg-packages' },
      { label: t.pkgRowSize, value: fmt('pkgSizes', { download: megabytes(p.download_bytes), installed: megabytes(p.installed_kib * 1024), free: megabytes(p.free_bytes) }) },
      { label: t.pkgRowService, value: text('pkgAutostart') },
      { label: t.pkgRowLogs, value: text('pkgLogs') },
      { label: t.pkgRowNetwork, value: text('pkgSystem') },
      { label: t.pkgRowAccess, value: text('pkgSettings') },
      { label: t.pkgRowFirewall, value: text('pkgFirewall') },
      { label: t.pkgRowIptables, value: text('pkgIptables') },
    ];
  });

  async function load(): Promise<void> {
    const r = await fetchHostObject(plugin.id);
    if (!alive) return;
    object = r.ok ? r.value : null;
    if (object?.operation && !running) follow(object.operation);
  }

  onMount(() => void load());

  function follow(operation: string): void {
    running = true;
    step = null;
    schedule(operation);
  }

  function schedule(operation: string): void {
    clearTimeout(timer);
    timer = setTimeout(() => void ask(operation), pollMs);
  }

  async function ask(operation: string): Promise<void> {
    const r = await fetchPackageOperation(plugin.id, operation);
    if (!alive) return;
    if (!r.ok) {
      // The service or the broker may be gone for a moment; the operation runs on.
      if (['network', 'unavailable', 'rate_limited'].includes(r.code)) return schedule(operation);
      running = false;
      error = errorText(r.code);
      return load();
    }
    step = r.value;
    if (!r.value.done) return schedule(operation);
    running = false;
    const result = r.value.result ?? 'internal';
    if (result !== 'success') error = errorText(result);
    else if (r.value.plan) planned = r.value.plan;
    else if (/memory_switch_on$/.test(r.value.name)) done = t.pkgMemoryDone;
    else done = fmt(/install$/.test(r.value.name) ? 'pkgInstalled' : 'pkgRemoved', { object: name });
    await load();
    if (!/plan$/.test(r.value.name)) onchanged();
  }

  async function openRemove(everything: boolean): Promise<void> {
    purging = everything;
    signedIn = false;
    signedOut = false;
    signOutError = null;
    removing = true;
    const r = await fetchControl(plugin.id);
    if (alive && r.ok) signedIn = r.value.actions.includes('logout');
  }

  async function signOut(): Promise<void> {
    busy = true;
    signOutError = null;
    const r = await withAdmin(
      () => sendControl(plugin.id, 'logout'),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null || !alive) return;
    if (!r.ok) {
      signOutError = errorText(r.code);
      return;
    }
    signedIn = false;
    signedOut = true;
    onchanged();
  }

  async function start(action: 'plan' | 'install' | 'remove' | 'purge' | 'memory', plan = ''): Promise<void> {
    if (!object) return;
    const preflight = object.preflight;
    busy = true;
    error = null;
    done = null;
    const r = await withAdmin(
      () => startPackage(plugin.id, action, plan, preflight),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    planned = null;
    removing = false;
    switching = false;
    if (r === null || !alive) return; // the person cancelled the password dialog: nothing was sent
    if (!r.ok) {
      error = errorText(r.code);
      return load();
    }
    follow(r.value);
  }
  let auth = $state<ReturnType<typeof AdminField>>();
</script>

{#snippet removeButton()}
  <button type="button" disabled={busy} onclick={() => void openRemove(false)} data-testid="pkg-remove">{t.pkgRemoveButton}</button>
{/snippet}
{#snippet purgeButton()}
  <button type="button" disabled={busy} onclick={() => void openRemove(true)} data-testid="pkg-purge">{t.pkgPurgeButton}</button>
{/snippet}

{#if running}
  <div class="progress" role="status">
    <p>{phase}</p>
    <progress aria-label={phase} value={step?.step ? step.step - 1 : undefined} max={step?.steps || 1}></progress>
    <p class="secondary">{t.pkgTakesTime}</p>
  </div>
{:else if object}
  {#if object.actions.includes('install')}
    <ActionRow title={t.pkgProgram} text={compact ? undefined : fmt('pkgInstallHint', { object: name })}>
      <button type="button" class="primary" disabled={busy} onclick={() => void start('plan')} data-testid="pkg-install">{t.pkgInstallButton}</button>
    </ActionRow>
  {/if}
  {#if object.actions.includes('memory')}
    <ActionRow title={t.pkgMemoryRow} text={t.pkgMemoryHint}>
      <button type="button" disabled={busy} onclick={() => (switching = true)} data-testid="pkg-memory">{t.pkgMemoryButton}</button>
    </ActionRow>
  {/if}
  {#if compact && (object.actions.includes('remove') || object.actions.includes('purge'))}
    <ActionRow title={t.pkgProgram}>
      {#if object.actions.includes('remove')}{@render removeButton()}{/if}
      {#if object.actions.includes('purge')}{@render purgeButton()}{/if}
    </ActionRow>
  {:else}
    {#if object.actions.includes('remove')}
      <ActionRow title={t.pkgProgram} text={fmt(plugin.id === 'containers' ? 'pkgEngineRemoveHint' : 'pkgRemoveHint', { object: name })}>
        {@render removeButton()}
      </ActionRow>
    {/if}
    {#if object.actions.includes('purge')}
      <ActionRow title={t.pkgPurgeRow} text={fmt('pkgPurgeHint', { object: name })}>
        {@render purgeButton()}
      </ActionRow>
    {/if}
  {/if}
{/if}
{#if error}
  <Notice tone="critical" role="alert"><p>{error}</p></Notice>
{/if}
{#if done}
  <p role="status">{done}</p>
{/if}

{#if planned}
  <Dialog id="pkg-install-{plugin.id}" title={fmt('pkgInstallTitle', { object: name })} {busy} onclose={() => (planned = null)}>
    <KeyValueList lined aligned items={planItems} />
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void start('install', planned?.id ?? '')} data-testid="pkg-install-confirm">{t.pkgInstallConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (planned = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if switching}
  <Dialog id="pkg-memory-{plugin.id}" title={t.pkgMemoryTitle} {busy} onclose={() => (switching = false)}>
    <p>{t.pkgMemoryText}</p>
    <p>{t.pkgMemoryRestart}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void start('memory')} data-testid="pkg-memory-confirm">{t.pkgMemoryConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (switching = false)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if removing}
  <Dialog id="pkg-remove-{plugin.id}" title={fmt(purging ? 'pkgPurgeTitle' : 'pkgRemoveTitle', { object: name })} {busy} onclose={() => (removing = false)}>
    {#each purging ? ['pkgPurgeText', 'pkgPurgeAfter', 'ctlListed'] : plugin.id === 'containers' ? ['pkgEngineRemoveText', 'pkgEngineRemoveKeeps'] : ['pkgRemoveText', 'pkgRemoveKeeps', 'pkgRemoveMasked'] as key (key)}
      <p>{fmt(key, { object: name })}</p>
    {/each}
    {#if signedIn}
      <div class="buttons">
        <button type="button" disabled={busy} onclick={() => void signOut()} data-testid="pkg-sign-out">{t.ctlLogoutFirst}</button>
      </div>
    {/if}
    {#if signedOut}
      <p role="status">{t.ctlLoggedOut}</p>
    {/if}
    {#if signOutError}
      <Notice tone="critical" role="alert"><p>{signOutError}</p></Notice>
    {/if}
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void start(purging ? 'purge' : 'remove')} data-testid="pkg-remove-confirm">{purging ? t.pkgPurgeConfirm : t.pkgRemoveConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (removing = false)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-3);
  }

  .progress {
    display: grid;
    gap: var(--space-2);
  }

  progress {
    width: 100%;
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
