<script lang="ts">
  import { appMarks } from '../../../lib/appMarks';

  // The square picture of an app: its project's mark, or its first letter.
  let { template, name, large = false }: { template?: string; name: string; large?: boolean } = $props();
  const mark = $derived(template && Object.hasOwn(appMarks, template) ? appMarks[template] : null);
</script>

<span class="mark" class:large class:letter={!mark} aria-hidden="true">
  {#if mark}
    <svg viewBox="0 0 24 24" fill={mark.color}><path d={mark.path} /></svg>
  {:else}
    {name === '+' ? '+' : name.slice(0, 1).toUpperCase()}
  {/if}
</span>

<style>
  .mark {
    display: inline-grid;
    flex: none;
    place-items: center;
    width: 2.25rem;
    height: 2.25rem;
    font-weight: var(--weight-bold);
    /* White in both themes, so every mark reads. */
    background: var(--color-qr-paper);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  .large {
    width: 3rem;
    height: 3rem;
    font-size: var(--text-lg);
  }

  .letter {
    color: var(--color-information-fg);
    background: var(--color-information-bg);
  }

  svg {
    width: 68%;
    height: 68%;
  }
</style>
