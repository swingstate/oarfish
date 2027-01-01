<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import Changes from '../components/activity/Changes.svelte';
  import Journal from '../components/activity/Journal.svelte';
  import Lazy from '../components/plugin/Lazy.svelte';
  import Processes from '../components/activity/Processes.svelte';
  import Services from '../components/activity/Services.svelte';
  import { activityTab, activityTabs, activityHash } from '../lib/activityTab';
  import { fmt, t } from '../lib/i18n';
  import { contributions } from '../lib/plugins.svelte';
  import ActivityPower from './ActivityPower.svelte';

  // docs/UI.md, "Activity page": one tab at a time, each with its own address;
  // only the open tab reads anything.
  let hash = $state(location.hash);
  // The area Monitoring is there only while its plugin contributes it (D-C202).
  const monitor = $derived(contributions('page', (c) => c.view !== undefined).find(({ plugin }) => plugin.id === 'monitor')?.plugin);
  const shown = $derived(activityTabs.filter((id) => id !== 'monitoring' || monitor));
  const tab = $derived.by(() => {
    const asked = activityTab(hash);
    return shown.includes(asked) ? asked : 'services';
  });
  let failed = $state(0);

  onMount(() => {
    const onHash = () => (hash = location.hash);
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  });

  const labels = $derived({ journal: t.actTabJournal, services: t.actServicesHeading, processes: t.actTabProcesses, changes: t.actTabChanges, monitoring: t.actTabMonitoring });
</script>

<div class="page" data-testid="activity">
  <PageHeader title={t.activityTitle} />
  <div class="top">
    <ul class="areas" aria-label={t.activityTitle}>
      {#each shown as id (id)}
        <li><a href={activityHash[id]} aria-current={tab === id ? 'page' : undefined} data-testid="act-tab-{id}">
          {labels[id]}
          {#if id === 'services' && failed > 0}<span class="failed" title={fmt('actFilterFailed', { count: failed })}><Badge tone="critical">{failed}</Badge></span>{/if}
        </a></li>
      {/each}
    </ul>
    <!-- Reboot and shutdown (G7.5): independent of the tabs, so they are there also without systemd or after a load error. -->
    <ActivityPower />
  </div>

  <div class="box">
  {#if tab === 'journal'}
    <Journal />
  {:else if tab === 'processes'}
    <Processes />
  {:else if tab === 'changes'}
    <Changes />
  {:else if tab === 'monitoring' && monitor}
    <Lazy name="MonitorPage" props={{ plugin: monitor }} />
  {:else}
    <Services onfailed={(n) => (failed = n)} />
  {/if}
  </div>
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

  /* On a laptop the page has the height of the window and the whole width: the
     box below the tabs is always the same size, and only its list scrolls
     (the element with the class "fill" of each tab). Narrower or lower windows
     keep the ordinary flow of the page. */
  @media (min-width: 60rem) and (min-height: 38rem) {
    :global(.content) > .page {
      display: flex;
      flex-direction: column;
      max-width: none;
      height: calc(100dvh - 2 * var(--space-4));
    }

    .box,
    .box > :global(div),
    .box :global(.stack) {
      display: flex;
      flex: 1;
      flex-direction: column;
      min-height: 0;
    }

    .box :global(.card),
    .box > :global(div > .empty) {
      flex: 1;
      min-height: 0;
    }

    .box :global(.card > .body) {
      display: flex;
      flex: 1;
      flex-direction: column;
      min-height: 0;
    }

    .box :global(.fill) {
      flex: 1;
      min-height: 0;
      overflow: auto;
    }

    /* The column heads stay while the rows scroll. */
    .box :global(.fill thead th) {
      position: sticky;
      inset-block-start: 0;
      z-index: 1;
      background: var(--color-surface);
    }
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    /* Restart and shutdown are in the user menu of the top bar. */
    .top > :global(.bar) {
      display: none;
    }

    .top .areas {
      flex: 1;
    }

    .failed {
      margin-inline-start: var(--space-1);
    }
  }
</style>
