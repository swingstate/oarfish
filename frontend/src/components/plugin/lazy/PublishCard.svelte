<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../../Badge.svelte';
  import Card from '../../Card.svelte';
  import { t } from '../../../lib/i18n';
  import type { PluginEntry } from '../../../lib/plugins.svelte';
  import { fetchPublish, type PublishAnswer, type PublishState } from '../../../lib/publish';
  import type { Tone } from '../../../lib/ui';

  // The card "Veröffentlichen" of the Dashboard (PUB2): the state of
  // publishing, the update warning and a link to the page. No actions on the
  // Dashboard (ORB-DASH-007). The state is read once when the card shows; the
  // page reads it again on every visit.
  interface Props {
    plugin: PluginEntry;
    view: string;
  }
  let { plugin, view }: Props = $props();

  let answer = $state<PublishAnswer | null>(null);
  let failed = $state(false);

  onMount(() => {
    let alive = true;
    void fetchPublish().then((r) => {
      if (!alive) return;
      if (r.ok) answer = r.value;
      else failed = true;
    });
    return () => {
      alive = false;
    };
  });

  const pub = $derived(answer?.state ?? null);
  // An update of the proxy or the login is pending (V11): running, but not pinned.
  const updateDue = $derived(pub !== null && !pub.off && ((pub.proxy.running && !pub.proxy.pinned) || (pub.login.running && !pub.login.pinned)));

  const badge = $derived.by((): { text: string; tone: Tone } | null => {
    if (failed || (answer !== null && pub === null)) return { text: t.pubCardUnreadable, tone: 'neutral' };
    if (pub === null) return null; // still reading
    return stateBadge(pub);
  });

  function stateBadge(s: PublishState): { text: string; tone: Tone } {
    if (!s.setup) return { text: t.pubCardNotSetup, tone: 'neutral' };
    if (s.off) return { text: t.pubCardOff, tone: 'warning' };
    return { text: t.pubCardOn, tone: 'success' };
  }
</script>

<Card id="publish-card" title={t.pubCardTitle} icon="link">
  {#snippet aside()}
    {#if badge}<Badge tone={badge.tone} data-testid="publish-card-state">{badge.text}</Badge>{/if}
  {/snippet}
  {#if updateDue}
    <p class="update" data-testid="publish-card-update">{t.pubCardUpdate}</p>
  {/if}
  {#if pub?.off}
    <p class="secondary" data-testid="publish-card-off">{t.pubOffState}</p>
  {/if}
  <p class="link"><a href="#/x/{plugin.id}/{view}" data-testid="publish-card-link">{t.pubCardLink}</a></p>
</Card>

<style>
  .update {
    margin: 0;
    color: var(--color-warning-fg);
    font-size: var(--text-sm);
    font-weight: var(--weight-medium);
  }

  .secondary {
    margin: 0;
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }

  .link {
    margin-top: auto;
  }

  .link a {
    display: inline-flex;
    align-items: center;
    min-height: var(--target-min);
    font-size: var(--text-sm);
    font-weight: var(--weight-semibold);
    text-decoration: none;
  }

  .link a:hover {
    text-decoration: underline;
  }
</style>
