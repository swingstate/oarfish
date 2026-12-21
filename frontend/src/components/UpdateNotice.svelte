<script lang="ts">
  import { onMount } from 'svelte';
  import { fmt, t } from '../lib/i18n';
  import { clearUpdateNotice, loadUpdateNotice, noticeVersion } from '../lib/updateNotice.svelte';
  import Notice from './Notice.svelte';

  // The app mounts the loading part once, so the notice is asked once per
  // opening; the header strip of each page shows it. Without `part` it does both.
  let { part }: { part?: 'load' | 'show' } = $props();

  onMount(() => {
    if (part === 'show') return;
    void loadUpdateNotice();
    return clearUpdateNotice;
  });
</script>

{#if part !== 'load' && noticeVersion()}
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
</style>
