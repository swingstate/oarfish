<script lang="ts">
  import { onMount } from 'svelte';
  import { fmt, t } from '../lib/i18n';
  import { settingsArea } from '../lib/settingsArea';
  import { clearUpdateNotice, loadUpdateNotice, noticeVersion } from '../lib/updateNotice.svelte';
  import Notice from './Notice.svelte';

  // The app mounts the loading part once, so the notice is asked once per
  // opening; the header strip of each page shows it. Without `part` it does both.
  let { part }: { part?: 'load' | 'show' } = $props();

  // The update page says it itself: no second notice above it.
  let hash = $state(location.hash);
  const onUpdatePage = $derived(hash.startsWith('#/settings') && settingsArea(hash) === 'update');

  onMount(() => {
    if (part === 'show') return;
    void loadUpdateNotice();
    return clearUpdateNotice;
  });
</script>

<svelte:window onhashchange={() => (hash = location.hash)} />

{#if part !== 'load' && noticeVersion() && !onUpdatePage}
  <div class="wrap">
    <Notice tone="information" data-testid="update-notice">
      <p>{fmt('updNoticeText', { version: noticeVersion()! })} <a href="#/settings/update">{t.updNoticeLink}</a></p>
    </Notice>
  </div>
{/if}

<style>
  .wrap {
    margin-bottom: var(--space-4);
  }

  /* Laptop window (base.css). */
  @media (min-width: 60rem) and (max-height: 56rem) {
    .wrap {
      margin-bottom: var(--grid-gap);
    }

    .wrap :global(.notice) {
      padding-block: var(--space-1);
    }
  }
</style>
