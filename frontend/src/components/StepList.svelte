<script lang="ts">
  import { t } from '../lib/i18n';
  import Icon from './Icon.svelte';

  // The steps of a running task, in order. The word at the right says the state
  // of each step; mark and weight only repeat it. No spinner, no estimate.
  interface Props {
    label: string;
    steps: { id: string; text: string }[];
    /** Index of the step that runs; the ones before it are done. */
    current: number;
  }
  let { label, steps, current }: Props = $props();
</script>

<ol class="steps" aria-label={label}>
  {#each steps as s, i (s.id)}
    <li data-status={i < current ? 'done' : i === current ? 'current' : 'pending'} aria-current={i === current ? 'step' : undefined}>
      <span class="mark">{#if i < current}<Icon name="success" />{:else if i === current}<Icon name="clock" />{/if}</span>
      <span class="name">{s.text}</span>
      <span class="state">{i < current ? t.updStepDone : i === current ? t.updStepCurrent : t.updStepPending}</span>
    </li>
  {/each}
</ol>

<style>
  .steps {
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-sm);
  }

  li {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-height: 2rem;
    color: var(--color-text-secondary);
  }

  li + li {
    border-top: 1px solid var(--color-border);
  }

  .mark {
    display: inline-flex;
    width: 1.25em;
    flex: none;
  }

  .name {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  li[data-status='done'] .mark {
    color: var(--color-success-fg);
  }

  li[data-status='current'] {
    color: var(--color-text);
    font-weight: var(--weight-semibold);
  }
</style>
