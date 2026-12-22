<script lang="ts">
  import PageHeader from '../../PageHeader.svelte';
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
</script>

<div class="page">
  <PageHeader title={pluginName(plugin)} />
  <p class="back"><a href="#/plugins">{t.plgBackToList}</a></p>
  <p class="secondary">{fmt('plgFrameLine', { name: pluginName(plugin) })}</p>
  {#key view}
    <Part {plugin} query={{ id: plugin.id, point: 'page', view }} level={2} />
  {/key}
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
</style>
