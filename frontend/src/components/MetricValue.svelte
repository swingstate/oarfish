<script lang="ts">
  interface Props {
    /** A formatted value such as "12 %" or "149,7 MiB von 405,7 MiB". */
    text: string;
  }
  let { text }: Props = $props();

  // Number, unit and the rest get their own size. The text stays exactly the same,
  // so it is read as one value.
  const parts = $derived(/^(\S+)(\s+\S+)?([\s\S]*)$/.exec(text));
</script>

{#if parts}<span class="big">{parts[1]}</span>{#if parts[2]}<span class="unit">{parts[2]}</span>{/if}{#if parts[3]}<span class="rest">{parts[3]}</span>{/if}{:else}{text}{/if}

<style>
  .big {
    font-size: var(--text-3xl);
    font-weight: var(--weight-bold);
    letter-spacing: -0.025em;
    line-height: 1.1;
  }

  .unit {
    font-size: var(--text-lg);
    font-weight: var(--weight-semibold);
    color: var(--color-text-secondary);
  }

  .rest {
    display: block;
    font-size: var(--text-sm);
    font-weight: var(--weight-regular);
    color: var(--color-text-secondary);
  }
</style>
