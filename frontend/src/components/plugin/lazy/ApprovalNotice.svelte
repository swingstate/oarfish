<script lang="ts">
  import Notice from '../../Notice.svelte';
  import GrantDialog from './GrantDialog.svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { msg, t } from '../../../lib/i18n';
  import { fetchPluginDetail, loadPlugins, managePlugin, pluginErrorKey, type PluginDetail, type PluginEntry } from '../../../lib/plugins.svelte';

  // Where an extension is used: after an update that asks for more permissions
  // the place says so and the person confirms them there, without the way over
  // the page "Erweiterungen". Nothing is drawn in every other state.
  interface Props {
    plugin: PluginEntry;
    /** Called after the confirmation, so that the place reads its content again. */
    onapproved?: () => void;
  }
  let { plugin, onapproved }: Props = $props();
  let detail = $state<PluginDetail | null>(null);
  let busy = $state(false);
  let error = $state<string | null>(null);

  async function open(): Promise<void> {
    busy = true;
    error = null;
    const r = await fetchPluginDetail(plugin.id);
    busy = false;
    if (r.ok) detail = r.value;
    else error = t[pluginErrorKey(r.code)];
  }

  async function approve(): Promise<void> {
    busy = true;
    const r = await withAdmin(() => managePlugin(plugin.id, 'approve'), (x) => !x.ok && x.code === 'admin_required');
    busy = false;
    detail = null;
    if (r === null) return; // cancelled: nothing was sent
    if (!r.ok) error = t[pluginErrorKey(r.code)];
    await loadPlugins(true);
    if (r.ok) onapproved?.();
  }
</script>

{#if plugin.state === 'needs_approval'}
  <Notice tone="warning" data-testid="plg-approval-{plugin.id}">
    <p class="title">{msg('plgState.needs_approval')}</p>
    <p>{msg('plgReason.new_capabilities')}</p>
    <div><button type="button" class="primary" disabled={busy} onclick={() => void open()} data-testid="plg-approve">{t.plgApprove}</button></div>
  </Notice>
{/if}
{#if error}
  <Notice tone="critical" role="alert"><p>{error}</p></Notice>
{/if}
{#if detail}
  <GrantDialog kind="approve" {detail} {busy} onconfirm={() => void approve()} onclose={() => (detail = null)} />
{/if}

<style>
  .title {
    font-weight: var(--weight-semibold);
  }
</style>
