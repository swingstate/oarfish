<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import Changes from '../components/activity/Changes.svelte';
  import Journal from '../components/activity/Journal.svelte';
  import Processes from '../components/activity/Processes.svelte';
  import Services from '../components/activity/Services.svelte';
  import { activityTab, activityTabs, activityHash } from '../lib/activityTab';
  import { fmt, t } from '../lib/i18n';
  import ActivityPower from './ActivityPower.svelte';

  // docs/UI.md, "Activity page": one tab at a time, each with its own address;
  // only the open tab reads anything.
  let hash = $state(location.hash);
  const tab = $derived(activityTab(hash));
  let failed = $state(0);

  onMount(() => {
    const onHash = () => (hash = location.hash);
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  });

  const labels = $derived({ journal: t.actTabJournal, services: t.actServicesHeading, processes: t.actTabProcesses, changes: t.actTabChanges });
</script>

<div data-testid="activity">
  <PageHeader title={t.activityTitle} />
  <div class="top">
    <ul class="areas" aria-label={t.activityTitle}>
      {#each activityTabs as id (id)}
        <li><a href={activityHash[id]} aria-current={tab === id ? 'page' : undefined} data-testid="act-tab-{id}">
          {labels[id]}
          {#if id === 'services' && failed > 0}<span class="failed" title={fmt('actFilterFailed', { count: failed })}><Badge tone="critical">{failed}</Badge></span>{/if}
        </a></li>
      {/each}
    </ul>
    <!-- Reboot and shutdown (G7.5): independent of the tabs, so they are there also without systemd or after a load error. -->
    <ActivityPower />
  </div>

  {#if tab === 'journal'}
    <Journal />
  {:else if tab === 'processes'}
    <Processes />
  {:else if tab === 'changes'}
    <Changes />
  {:else}
    <Services onfailed={(n) => (failed = n)} />
  {/if}
</div>

<style>
  .top {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-3);
    margin-bottom: var(--space-3);
  }

  .top > :global(.bar) {
    margin: 0 0 0 auto;
  }

  .failed {
    margin-inline-start: var(--space-2);
  }
</style>
