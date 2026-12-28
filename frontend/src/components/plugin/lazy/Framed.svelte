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
    /** Inside a card of the core, the tab of the page Netzwerk (D-C156): no card of its own, the view and the core's controls side by side. */
    bare?: boolean;
    /** The core or the person changed something: the software, the sign-in, the connection. */
    onchanged?: () => void;
  }
  let { plugin, c, page, card = false, bare = false, onchanged }: Props = $props();

  const title = $derived((c.label_key ? ptext(plugin, c.label_key) : '') || pluginName(plugin));
  // After a change the part asks for its view again. A confirmation, an
  // installation and a removal also change what can be signed in or connected.
  let generation = $state(0);
  let software = $state(0);
  function softwareChanged(): void {
    software += 1;
    onchanged?.();
  }
  function controlChanged(): void {
    generation += 1;
    onchanged?.();
  }
  const hasHost = $derived(c.point === 'section' && (plugin.host_software?.length ?? 0) > 0 && plugin.state !== 'failed');
</script>

{#snippet view(level: number)}
  {#key `${generation} ${software}`}
    <Part {plugin} query={{ id: plugin.id, point: c.point, view: c.view ?? '', page }} {level} {card} refreshMs={card ? 60000 : undefined} />
  {/key}
{/snippet}

{#snippet host()}
  {#if hasHost}
    <div class="host">
      <HostUse {plugin} onconfirmed={softwareChanged} />
      {#key software}
        <HostControl {plugin} onchanged={controlChanged} compact={bare} />
      {/key}
      <HostPackage {plugin} onchanged={softwareChanged} compact={bare} />
    </div>
  {/if}
{/snippet}

{#if bare}
  <ApprovalNotice {plugin} onapproved={softwareChanged} />
  <div class="bare" data-testid="plg-frame-{plugin.id}-{c.point}">
    <section class="side" aria-labelledby="plg-{plugin.id}-state">
      <h3 class="overline" id="plg-{plugin.id}-state">{pluginName(plugin)}</h3>
      <div class="state">{@render view(4)}</div>
    </section>
    {#if hasHost}
      <section class="side" aria-labelledby="plg-{plugin.id}-manage">
        <h3 class="overline" id="plg-{plugin.id}-manage">{t.netManage}</h3>
        {@render host()}
      </section>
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
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr));
    gap: var(--space-4) var(--space-6);
    align-items: start;
  }

  .side {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
    min-width: 0;
  }

  /* The same line below the heading as above the first action beside it. */
  .state {
    min-width: 0;
    padding-top: var(--space-3);
    border-top: 1px solid var(--color-border);
  }

  /* The lines of the list stand directly below each other; a message between them keeps its distance. */
  .host {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
  }

  /* Two removal buttons share a line in the compact list. */
  .bare .host :global(.action-row .control) {
    flex-wrap: wrap;
    justify-content: flex-end;
    max-width: 75%;
  }

  .host > :global(:not(.action-row)) {
    margin-block: var(--space-3);
  }
</style>
