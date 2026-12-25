<script lang="ts">
  import { t } from '../../../lib/i18n';
  import Icon from '../../Icon.svelte';

  // The line of numbered steps above a wizard.
  interface Props {
    steps: string[];
    /** The index of the current step. */
    step: number;
  }
  let { steps, step }: Props = $props();
</script>

<ol class="steps" aria-label={t.appsSteps}>
  {#each steps as name, i (name)}
    <li data-status={i < step ? 'done' : i === step ? 'current' : 'next'} aria-current={i === step ? 'step' : undefined}>
      <span class="mark" aria-hidden="true">{#if i < step}<Icon name="success" />{:else}{i + 1}{/if}</span>
      <span>{name}</span>
    </li>
  {/each}
</ol>

<style>
  .steps {
    display: flex;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .steps li {
    display: flex;
    flex: 1;
    align-items: center;
    gap: var(--space-2);
    padding-bottom: var(--space-2);
    border-bottom: 3px solid var(--color-border);
  }

  .steps li:not([data-status='next']) {
    border-color: var(--color-accent);
  }

  .steps [data-status='current'] {
    font-weight: var(--weight-semibold);
    color: var(--color-text);
  }

  .mark {
    display: inline-grid;
    place-items: center;
    flex: none;
    width: 1.5rem;
    height: 1.5rem;
    font-size: var(--text-xs);
    font-weight: var(--weight-semibold);
    background: var(--color-surface-muted);
    border-radius: var(--radius-full);
  }

  [data-status='current'] .mark {
    color: var(--color-accent-fg);
    background: var(--color-accent);
  }

  [data-status='done'] .mark {
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
  }

  @media (max-width: 30rem) {
    .steps li:not([data-status='current']) span:last-child {
      display: none;
    }

    .steps li:not([data-status='current']) {
      flex: 0 0 auto;
    }
  }
</style>
