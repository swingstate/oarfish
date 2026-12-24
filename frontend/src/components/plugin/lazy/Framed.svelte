<script lang="ts">
  import Card from '../../Card.svelte';
  import ApprovalNotice from './ApprovalNotice.svelte';
  import HostControl from './HostControl.svelte';
  import HostPackage from './HostPackage.svelte';
  import HostUse from './HostUse.svelte';
  import Part from './Part.svelte';
  import { fmt, t } from '../../../lib/i18n';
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
    /** The sub-page of a section on the page Netzwerk (D-C132): no card of its own, the view and the core's controls side by side. */
    bare?: boolean;
  }
  let { plugin, c, page, card = false, bare = false }: Props = $props();

  const title = $derived((c.label_key ? ptext(plugin, c.label_key) : '') || pluginName(plugin));
  // After a change the part asks for its view again. A confirmation, an
  // installation and a removal also change what can be signed in or connected.
  let generation = $state(0);
  let software = $state(0);
  const hasHost = $derived(c.point === 'section' && (plugin.host_software?.length ?? 0) > 0 && plugin.state !== 'failed');
</script>

{#snippet view(level: number)}
  {#key `${generation} ${software}`}
    <Part {plugin} query={{ id: plugin.id, point: c.point, view: c.view ?? '', page }} {level} {card} refreshMs={card ? 60000 : undefined} />
  {/key}
{/snippet}

{#snippet host()}
  {#if hasHost}
    <HostUse {plugin} onconfirmed={() => (software += 1)} />
    {#key software}
      <HostControl {plugin} onchanged={() => (generation += 1)} />
    {/key}
    <HostPackage {plugin} onchanged={() => (software += 1)} />
  {/if}
{/snippet}

{#if bare}
  <ApprovalNotice {plugin} onapproved={() => (software += 1)} />
  <div class="bare" data-testid="plg-frame-{plugin.id}-{c.point}">
    <Card id="plg-{plugin.id}-state" {title} icon="puzzle">
      {@render view(3)}
    </Card>
    {#if hasHost}
      <Card id="plg-{plugin.id}-manage" title={t.netManage} icon="settings">
        <div class="side">{@render host()}</div>
      </Card>
    {/if}
  </div>
{:else}
  <Card id="plg-{plugin.id}-{c.point.replace('.', '-')}" {title} icon="puzzle" wide={!card} sub={fmt('plgFrameLine', { name: pluginName(plugin) })} data-testid="plg-frame-{plugin.id}-{c.point}">
    {#if !card}<ApprovalNotice {plugin} onapproved={() => (software += 1)} />{/if}
    {@render view(3)}
    {@render host()}
  </Card>
{/if}

<style>
  .bare {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 22rem), 1fr));
    gap: var(--grid-gap);
    align-items: start;
  }

  .side {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--grid-gap);
    min-width: 0;
  }
</style>
