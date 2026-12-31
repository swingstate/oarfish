<script lang="ts">
  import ApprovalNotice from './ApprovalNotice.svelte';
  import PageHeader from '../../PageHeader.svelte';
  import HostPackage from './HostPackage.svelte';
  import PluginContainers from './PluginContainers.svelte';
  import PublishPage from './PublishPage.svelte';
  import Part from './Part.svelte';
  import { fmt, t } from '../../../lib/i18n';
  import { pluginName, type PluginEntry } from '../../../lib/plugins.svelte';

  // The page of a plugin, #/x/<id>/<view> (contract 2.1): the core renders
  // the one h1 from the plugin's name; the view follows. A change of the view
  // in the address makes a new part.
  interface Props {
    plugin: PluginEntry;
    view: string;
  }
  let { plugin, view }: Props = $props();
  // The core's own installation and removal of the plugin's software, beside the page (ADR 0019).
  let generation = $state(0);
  const hasHost = $derived((plugin.host_software?.length ?? 0) > 0 && plugin.state !== 'failed');
</script>

<div class="page">
  <PageHeader title={pluginName(plugin)} />
  <ApprovalNotice {plugin} onapproved={() => (generation += 1)} />
  {#snippet parts()}
    {#key `${view} ${generation}`}
      <Part {plugin} query={{ id: plugin.id, point: 'page', view }} level={2} />
    {/key}
    {#if hasHost}
      <div class="host">
        <HostPackage {plugin} onchanged={() => (generation += 1)} />
      </div>
    {/if}
  {/snippet}
  {#if plugin.id === 'containers' && (plugin.state === 'active' || plugin.state === 'needs_approval')}
    <PluginContainers {plugin} {generation} settings={parts} />
  {:else if plugin.id === 'publish' && (plugin.state === 'active' || plugin.state === 'needs_approval')}
    <!-- The page of V8 is the core's own compiled page, like the page Apps (D-C189). -->
    <PublishPage {plugin} {generation} />
  {:else}
    <p class="back"><a href="#/plugins">{t.plgBackToList}</a></p>
    <p class="secondary">{fmt('plgFrameLine', { name: pluginName(plugin) })}</p>
    {@render parts()}
  {/if}
</div>

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-4);
  }

  .back {
    margin: 0;
  }

  .secondary {
    color: var(--color-text-secondary);
  }
  /* The lines of the list stand directly below each other; a message between them keeps its distance. */
  .host {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
  }

  .host > :global(:not(.action-row)) {
    margin-block: var(--space-3);
  }
</style>
