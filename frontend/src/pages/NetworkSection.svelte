<script lang="ts">
  import EmptyState from '../components/EmptyState.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import Lazy from '../components/plugin/Lazy.svelte';
  import { fmt, t } from '../lib/i18n';
  import { contributions, pluginName, pluginsOverview } from '../lib/plugins.svelte';

  // The sub-page of a plugin's section on the page Netzwerk, #/network/<id>
  // (D-C132, contract 2.2): the whole section with all its buttons, one level
  // below the page. Not a dialog, because the section opens dialogs itself.
  // The card "Fernzugriff" of the page links here.
  let { id }: { id: string } = $props();

  const found = $derived(contributions('section', (c) => c.page === 'network').find(({ plugin }) => plugin.id === id) ?? null);
</script>

<div class="page">
  <p class="back"><a href="#/network" data-testid="net-back">‹ {t.netBack}</a></p>
  {#if found}
    <PageHeader title={pluginName(found.plugin)} subtitle="{t.networkTitle} · {fmt('plgFrameLine', { name: pluginName(found.plugin) })}" />
    {#key found.plugin.id}
      <Lazy name="Framed" props={{ plugin: found.plugin, c: found.c, page: 'network', bare: true }} />
    {/key}
  {:else if pluginsOverview() === null}
    <PageHeader title={t.networkTitle} holdFocus />
    <EmptyState icon="clock" title={t.netPageLoading} role="status" />
  {:else}
    <PageHeader title={t.networkTitle} />
    <EmptyState icon="info" title={t.netSectionGone} data-testid="net-section-gone" />
  {/if}
</div>

<style>
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
  }

  .back {
    margin: 0;
    font-size: var(--text-sm);
  }
</style>
