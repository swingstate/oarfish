<script lang="ts">
  import PluginObjectActions from './plugin/PluginObjectActions.svelte';
  import { fmt, has, msg, t } from '../lib/i18n';
  import type { Alert, AlertMessage } from '../lib/metrics';
  import { levelIcon, levelTone } from '../lib/ui';
  import Icon from './Icon.svelte';

  let { alert }: { alert: Alert } = $props();

  const text = (m: AlertMessage) => fmt(m.key, m.params);
  // The id is the rule, with the mount point after a colon for storage rules. A
  // rule without a short title simply has none; the cause then leads.
  const titleKey = $derived('alertTitle.' + alert.id.split(':')[0]);
</script>

<li class="alert" data-level={alert.level} data-alert-id={alert.id} data-tone={levelTone[alert.level]}>
  <span class="mark"><Icon name={levelIcon[alert.level]} /></span>
  <div class="main">
    <div class="title">
      <!-- The group heading names the level for a screen reader; this word shows it in the row. -->
      <span class="level" aria-hidden="true">{msg('level.' + alert.level)}</span>
      {#if has(titleKey)}<h4>{msg(titleKey)}</h4>{/if}
    </div>
    <dl>
      <div class="col">
        <dt>{t.alertCause}</dt>
        <dd class="cause">{text(alert.cause)}</dd>
      </div>
      <div class="col">
        <dt>{t.alertImpact}</dt>
        <dd>{text(alert.impact)}</dd>
      </div>
      <div class="col">
        <dt>{t.alertNext}</dt>
        <dd>{text(alert.next_step)}</dd>
      </div>
    </dl>
    <PluginObjectActions object="alert" objectRef={alert.id} />
  </div>
</li>

<style>
  .alert {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: var(--space-3);
    padding-block: var(--space-3);
    border-top: 1px solid var(--color-border);
    --tone-bg: var(--color-information-bg);
    --tone-fg: var(--color-information-fg);
  }

  .alert[data-tone='warning'] {
    --tone-bg: var(--color-warning-bg);
    --tone-fg: var(--color-warning-fg);
  }

  .alert[data-tone='critical'] {
    --tone-bg: var(--color-critical-bg);
    --tone-fg: var(--color-critical-fg);
  }

  .mark {
    display: grid;
    place-items: center;
    width: 2rem;
    height: 2rem;
    color: var(--tone-fg);
    background: var(--tone-bg);
    border-radius: var(--radius-full);
  }

  .main {
    flex: 1 1 12rem;
    min-width: 0;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-1);
  }

  .title {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0 var(--space-2);
  }

  .level {
    font-size: var(--text-xs);
    font-weight: var(--weight-bold);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--tone-fg);
  }

  h4 {
    min-width: 0;
    font-size: var(--text-md);
  }

  dl {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    font-size: var(--text-sm);
  }

  .col {
    min-width: 0;
  }

  dt,
  dd {
    display: inline;
  }

  dt {
    font-weight: var(--weight-semibold);
    color: var(--color-text-secondary);
  }

  dt::after {
    content: ': ';
  }

  dd {
    color: var(--color-text);
    overflow-wrap: anywhere;
  }

  .cause {
    font-weight: var(--weight-medium);
  }

  @media (forced-colors: active) {
    .alert {
      border-color: CanvasText;
    }

    .mark {
      border: 1px solid CanvasText;
    }
  }
</style>
