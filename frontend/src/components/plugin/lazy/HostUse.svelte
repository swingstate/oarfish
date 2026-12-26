<script lang="ts">
  import { onMount } from 'svelte';
  import ActionRow from '../../ActionRow.svelte';
  import Notice from '../../Notice.svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { fmt, has, t } from '../../../lib/i18n';
  import {
    fetchHostObject,
    pluginErrorKey,
    pluginName,
    useHostObject,
    type HostObject,
    type PluginEntry,
  } from '../../../lib/plugins.svelte';

  // The core's own confirmation beside a plugin's section (ADR 0015 P10 H4):
  // an object Oarfish did not set up is used only after the person confirms it
  // in a dialog that names it, and taken over only the same way. The words are the core's; the plugin cannot
  // open or word it. Nothing is shown for an object there is nothing to
  // confirm about.
  interface Props {
    plugin: PluginEntry;
    onconfirmed: () => void;
  }
  let { plugin, onconfirmed }: Props = $props();

  let object = $state<HostObject | null>(null);
  let asking = $state<'use' | 'adopt' | null>(null);
  let busy = $state(false);
  let error = $state<string | null>(null);
  const name = $derived(pluginName(plugin));
  const useOffered = $derived(object?.state === 'foreign' && object.confirmable);
  const adoptOffered = $derived(object?.actions.includes('adopt') ?? false);

  async function load(): Promise<void> {
    const r = await fetchHostObject(plugin.id);
    object = r.ok ? r.value : null;
  }

  onMount(() => void load());

  async function confirm(): Promise<void> {
    if (!object || !asking) return;
    const preflight = object.preflight;
    const adopt = asking === 'adopt';
    busy = true;
    error = null;
    const r = await withAdmin(
      () => useHostObject(plugin.id, preflight, adopt),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    asking = null;
    if (r === null) return; // the person cancelled the password dialog: nothing was sent
    if (!r.ok) error = has('hostErr.' + r.code) ? fmt('hostErr.' + r.code, { object: name }) : t[pluginErrorKey(r.code)];
    await load();
    if (r.ok) onconfirmed();
  }
  let auth = $state<ReturnType<typeof AdminField>>();
</script>

{#if useOffered || adoptOffered}
  {#if adoptOffered}
    <ActionRow title={t.hostAdoptRow} text={t.hostAdoptHint}>
      <button type="button" class="primary" disabled={busy} onclick={() => (asking = 'adopt')} data-testid="host-adopt">{t.hostAdoptButton}</button>
    </ActionRow>
  {/if}
  {#if useOffered}
    <ActionRow title={t.hostUseRow} text={t.hostUseHint}>
      <button type="button" disabled={busy} onclick={() => (asking = 'use')} data-testid="host-use">{t.hostUseButton}</button>
    </ActionRow>
  {/if}
{/if}
{#if error}
  <Notice tone="critical" role="alert"><p>{error}</p></Notice>
{/if}

{#if asking && object}
  <Dialog id="host-use-{plugin.id}" title={fmt(asking === 'adopt' ? 'hostAdoptTitle' : 'hostUseTitle', { object: name })} {busy} onclose={() => (asking = null)}>
    <p>{fmt(object.unit === 'active' ? 'hostUseRunning' : 'hostUseInstalled', { object: name })}</p>
    <p>{fmt(asking === 'adopt' ? 'hostAdoptText' : 'hostUseText', { object: name })}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void confirm()} data-testid="host-use-confirm">{asking === 'adopt' ? t.hostAdoptConfirm : t.hostUseConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (asking = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-3);
  }
</style>
