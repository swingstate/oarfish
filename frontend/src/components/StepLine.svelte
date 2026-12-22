<script lang="ts">
  // The steps of a guided flow (ONB1): where the person is and what follows.
  // Position is said by aria-current; the bar and the weight only repeat it.
  let { label, steps, current }: { label: string; steps: string[]; current: number } = $props();
</script>

<ol class="step-line" aria-label={label}>
  {#each steps as name, i (name)}
    <li class:done={i < current} aria-current={i === current ? 'step' : undefined}>{name}</li>
  {/each}
</ol>

<style>
  .step-line {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1) var(--space-2);
    margin: 0 0 var(--space-4);
    padding: 0;
    list-style: none;
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  li {
    flex: 1 1 auto;
    padding-bottom: var(--space-1);
    border-bottom: 2px solid var(--color-border);
  }

  .done {
    border-bottom-color: var(--color-border-strong);
  }

  li[aria-current='step'] {
    color: var(--color-text);
    font-weight: var(--weight-semibold);
    border-bottom: 4px solid currentColor;
  }

  @media (forced-colors: active) {
    li {
      border-bottom-color: GrayText;
    }

    li[aria-current='step'] {
      border-bottom-color: Highlight;
    }
  }
</style>
