<script lang="ts">
  import { onMount } from 'svelte';
  import Notice from '../../Notice.svelte';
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
  // in a dialog that names it. The words are the core's; the plugin cannot
  // open or word it. Nothing is shown for an object there is nothing to
  // confirm about.
  interface Props {
    plugin: PluginEntry;
    onconfirmed: () => void;
  }
  let { plugin, onconfirmed }: Props = $props();

  let object = $state<HostObject | null>(null);
  let asking = $state(false);
  let busy = $state(false);
  let error = $state<string | null>(null);
  const name = $derived(pluginName(plugin));
  const offered = $derived(object?.state === 'foreign' && object.confirmable);

  async function load(): Promise<void> {
    const r = await fetchHostObject(plugin.id);
    object = r.ok ? r.value : null;
  }

  onMount(() => void load());

  async function confirm(): Promise<void> {
    if (!object) return;
    const preflight = object.preflight;
    busy = true;
    error = null;
    const r = await withAdmin(
      () => useHostObject(plugin.id, preflight),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    asking = false;
    if (r === null) return; // the person cancelled the password dialog: nothing was sent
    if (!r.ok) error = has('hostErr.' + r.code) ? fmt('hostErr.' + r.code, { object: name }) : t[pluginErrorKey(r.code)];
    await load();
    if (r.ok) onconfirmed();
  }
</script>

{#if offered}
  <div class="buttons">
    <button type="button" class="primary" disabled={busy} onclick={() => (asking = true)} data-testid="host-use">{t.hostUseButton}</button>
  </div>
{/if}
{#if error}
  <Notice tone="critical" role="alert"><p>{error}</p></Notice>
{/if}

{#if asking && object}
  <Dialog id="host-use-{plugin.id}" title={t.hostUseTitle} {busy} onclose={() => (asking = false)}>
    <p>{fmt(object.unit === 'active' ? 'hostUseRunning' : 'hostUseInstalled', { object: name })}</p>
    <p>{fmt('hostUseText', { object: name })}</p>
    <p>{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={() => void confirm()} data-testid="host-use-confirm">{t.hostUseConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (asking = false)}>{t.plgCancel}</button>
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
