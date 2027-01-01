<script lang="ts">
  import PluginObjectActions from './plugin/PluginObjectActions.svelte';
  import { formatDateTime } from '../lib/format';
  import { fmt, has, msg, t } from '../lib/i18n';
  import type { Alert, AlertMessage } from '../lib/metrics';
  import { levelIcon, levelTone } from '../lib/ui';
  import { isPhone } from '../lib/phone.svelte';
  import Icon from './Icon.svelte';

  let { alert }: { alert: Alert } = $props();

  const text = (m: AlertMessage) => fmt(m.key, m.params);
  // read_at is the time of the reading of a scheduled check (ADR 0031 M4) or
  // of a drive health reading; shown as local date and time, so that an old
  // reading says how old it is (UI.md text rule 8).
  const measured = $derived.by(() => {
    const at = alert.cause.params?.read_at ?? alert.impact.params?.read_at ?? alert.next_step.params?.read_at;
    if (typeof at !== 'string') return null;
    const formatted = formatDateTime(at);
    return formatted ? fmt('alertMeasured', { read_at: formatted }) : null;
  });
  // The id is the rule, with the mount point after a colon for storage rules. A
  // rule without a short title simply has none; the cause then leads.
  // On a phone an alert with a short title is one row; a tap shows cause, impact and next step.
  let open = $state(false);
  const titleKey = $derived('alertTitle.' + alert.id.split(':')[0]);
  // An unreadable array says only that, and where the details are: the page Speicher has the rest.
  const brief = $derived(alert.id.split(':')[0] === 'raid_failed');
</script>

<li class="alert" data-level={alert.level} data-alert-id={alert.id} data-tone={levelTone[alert.level]}>
  <span class="mark"><Icon name={levelIcon[alert.level]} /></span>
  <div class="main">
    <div class="title">
      <!-- The group heading names the level for a screen reader; this word shows it in the row. -->
      <span class="level" aria-hidden="true">{msg('level.' + alert.level)}</span>
      {#if has(titleKey) && isPhone()}
        <h4><button type="button" class="fold" aria-expanded={open} onclick={() => (open = !open)}>{msg(titleKey)} <span aria-hidden="true">{open ? '▾' : '▸'}</span></button></h4>
      {:else if has(titleKey)}<h4>{msg(titleKey)}</h4>{/if}
    </div>
    <dl class:visually-hidden={isPhone() && has(titleKey) && !open}>
      <div class="col">
        <dt>{t.alertCause}</dt>
        <dd class="cause">{text(alert.cause)}</dd>
      </div>
      {#if !brief}
        <div class="col">
          <dt>{t.alertImpact}</dt>
          <dd>{text(alert.impact)}</dd>
        </div>
      {/if}
      <div class="col" class:plain={brief}>
        <dt>{t.alertNext}</dt>
        <dd>{text(alert.next_step)}</dd>
      </div>
      {#if measured}
        <div class="col measured">
          <dd>{measured}</dd>
        </div>
      {/if}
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
    padding-block: 0.375rem;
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
    width: 1.5rem;
    height: 1.5rem;
    color: var(--tone-fg);
    background: var(--tone-bg);
    border-radius: var(--radius-full);
  }

  .main {
    flex: 1 1 12rem;
    min-width: 0;
    font-size: var(--text-sm);
    line-height: var(--leading-snug);
  }

  /* One running line per alert: level, title, cause, impact, next step. */
  .title,
  h4,
  dl,
  .col {
    display: inline;
  }

  .level {
    margin-inline-end: var(--space-2);
  }

  h4 {
    margin-inline-end: var(--space-1);
  }

  .level {
    font-size: var(--text-xs);
    font-weight: var(--weight-bold);
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--tone-fg);
  }

  h4 {
    font-size: var(--text-sm);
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
    margin-inline-end: var(--space-1);
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }

  /* The time of the reading of a scheduled check; it says how old a finding is. */
  .measured dd {
    font-size: var(--text-xs);
  }

  /* Cause and impact read as sentences; their terms stay for screen readers. */
  .col:not(:last-child) dt,
  .col.plain dt {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  .fold {
    min-height: var(--target-min);
    padding: 0;
    font-size: inherit;
    font-weight: inherit;
    text-align: start;
    background: transparent;
    border: 0;
  }

  @media (forced-colors: active) {
    .alert {
      border-color: CanvasText;
    }

    .mark {
      border: 1px solid CanvasText;
    }
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    .alert {
      align-items: flex-start;
      gap: var(--space-2);
    }

    .main {
      flex-basis: 0;
    }

    .title,
    dl:not(.visually-hidden) {
      display: block;
    }

    /* The shape and colour of the icon say the level; the word stays for the group heading. */
    .level {
      display: none;
    }
  }

  /* Laptop window (base.css). */
  @media (min-width: 60rem) and (max-height: 56rem) {
    .alert {
      padding-block: var(--space-1);
    }
  }
</style>
