<script lang="ts">
  import Card from '../../Card.svelte';
  import HostControl from './HostControl.svelte';
  import HostPackage from './HostPackage.svelte';
  import HostUse from './HostUse.svelte';
  import Part from './Part.svelte';
  import { fmt } from '../../../lib/i18n';
  import { pluginName, ptext, type Contribution, type PluginEntry } from '../../../lib/plugins.svelte';

  // A section, a settings section or a dashboard card of a plugin: one card of
  // the core with the heading from the plugin's label key (its name when the
  // manifest names none) and the line "Erweiterung: <name>" (contract 2.2).
  interface Props {
    plugin: PluginEntry;
    c: Contribution;
    /** The page id for a section. */
    page?: string;
    card?: boolean;
  }
  let { plugin, c, page, card = false }: Props = $props();

  const title = $derived((c.label_key ? ptext(plugin, c.label_key) : '') || pluginName(plugin));
  // After a change the part asks for its view again. A confirmation, an
  // installation and a removal also change what can be signed in or connected.
  let generation = $state(0);
  let software = $state(0);
</script>

<Card id="plg-{plugin.id}-{c.point.replace('.', '-')}" {title} icon="chip" wide={!card} data-testid="plg-frame-{plugin.id}-{c.point}">
  <p class="secondary">{fmt('plgFrameLine', { name: pluginName(plugin) })}</p>
  {#key `${generation} ${software}`}
    <Part {plugin} query={{ id: plugin.id, point: c.point, view: c.view ?? '', page }} level={3} {card} refreshMs={card ? 60000 : undefined} />
  {/key}
  {#if c.point === 'section' && plugin.host_software?.length && plugin.state !== 'failed'}
    <HostUse {plugin} onconfirmed={() => (software += 1)} />
    {#key software}
      <HostControl {plugin} onchanged={() => (generation += 1)} />
    {/key}
    <HostPackage {plugin} onchanged={() => (software += 1)} />
  {/if}
</Card>

<style>
  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
