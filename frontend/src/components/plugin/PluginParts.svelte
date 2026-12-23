<script lang="ts">
  import Lazy from './Lazy.svelte';
  import { t } from '../../lib/i18n';
  import { contributions } from '../../lib/plugins.svelte';

  // The plugin parts of one place of a core page (contract 2.2 to 2.4): the
  // sections of an accepting page, the dashboard cards, or the settings
  // sections. After the core's own content, plugins in the order of their id,
  // at most four; more get one line "Weitere Erweiterungen" (contract 12).
  // Nothing is drawn and nothing is loaded when no active plugin contributes.
  interface Props {
    point: 'section' | 'dashboard.card' | 'settings.section';
    /** The page id for sections. */
    page?: string;
    /** Plugins whose parts are not drawn here: the Dashboard shows a mesh VPN inside its network tile, not as a card. */
    exclude?: string[];
  }
  let { point, page, exclude = [] }: Props = $props();

  const all = $derived(contributions(point, (c) => point !== 'section' || c.page === page).filter(({ plugin }) => !exclude.includes(plugin.id)));
  const shown = $derived(all.slice(0, 4));
</script>

{#snippet parts()}
  {#each shown as { plugin, c } (plugin.id)}
    <Lazy name="Framed" props={{ plugin, c, page: point === 'section' ? page : undefined, card: point === 'dashboard.card' }} />
  {/each}
  {#if all.length > shown.length}
    <p data-testid="plg-more"><a href="#/plugins">{t.plgMore}</a></p>
  {/if}
{/snippet}

{#if point === 'settings.section' && shown.length > 0}
  <!-- The area "Erweiterungen" at the end of Einstellungen, never between the core's sections (contract 2.4). -->
  <section class="area" aria-labelledby="plg-settings-area">
    <h2 id="plg-settings-area">{t.plgSettingsArea}</h2>
    {@render parts()}
  </section>
{:else}
  {@render parts()}
{/if}

<style>
  .area {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-4);
    grid-column: 1 / -1;
  }

  h2 {
    font-size: var(--text-lg);
  }
</style>
