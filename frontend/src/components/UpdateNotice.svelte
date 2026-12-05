<script lang="ts">
  import { onMount } from 'svelte';
  import { fmt, t } from '../lib/i18n';
  import { clearUpdateNotice, loadUpdateNotice, noticeVersion } from '../lib/updateNotice.svelte';
  import Notice from './Notice.svelte';

  // Mounted once with the signed-in app, so the notice is asked once per opening.
  onMount(() => {
    void loadUpdateNotice();
    return clearUpdateNotice;
  });
</script>

{#if noticeVersion()}
  <div class="wrap">
    <Notice tone="information" data-testid="update-notice">
      <p>{fmt('updNoticeText', { version: noticeVersion()! })} <a href="#/update">{t.updNoticeLink}</a></p>
    </Notice>
  </div>
{/if}

<style>
  .wrap {
    margin-bottom: var(--space-4);
  }
</style>
