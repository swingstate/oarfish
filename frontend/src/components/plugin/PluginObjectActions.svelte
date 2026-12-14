<script lang="ts">
  import Lazy from './Lazy.svelte';
  import { fmt, t } from '../../lib/i18n';
  import { contributions, pluginName, ptext, type Contribution, type PluginEntry } from '../../lib/plugins.svelte';

  // The actions of plugins on one object of a core page (contract 2.6): under
  // "Weitere Aktionen", after the core's own actions, each with the plugin's
  // name; at most four, plugins in the order of their id. The core passes the
  // object's stable reference, never its data. Nothing is drawn when no active
  // plugin contributes.
  interface Props {
    object: 'network.interface' | 'storage.filesystem' | 'service' | 'alert';
    objectRef: string;
  }
  let { object, objectRef }: Props = $props();

  const all = $derived(contributions('object.action', (c) => c.object === object));
  const shown = $derived(all.slice(0, 4));
  let open = $state<{ plugin: PluginEntry; c: Contribution } | null>(null);
</script>

{#if shown.length > 0}
  <div class="more" data-testid="plg-object-actions">
    <p class="caption">{t.plgMoreActions}</p>
    <div class="buttons">
      {#each shown as item (item.plugin.id + (item.c.view ?? item.c.action ?? ''))}
        <button type="button" onclick={() => (open = item)} data-testid="plg-object-{item.plugin.id}">
          {fmt('plgActionOf', { label: ptext(item.plugin, item.c.label_key), name: pluginName(item.plugin) })}
        </button>
      {/each}
      {#if all.length > shown.length}<a href="#/plugins">{t.plgMore}</a>{/if}
    </div>
  </div>
{/if}
{#if open}
  <Lazy name="ObjectView" props={{ plugin: open.plugin, c: open.c, objectRef, onclose: () => (open = null) }} />
{/if}

<style>
  .more {
    display: grid;
    gap: var(--space-2);
  }

  .caption {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
</style>
