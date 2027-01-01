<script lang="ts">
  // A line chart of one series of the history (ADR 0031 M11), drawn inline. A
  // gap stays a gap: points further apart than gapMs are not joined. The
  // thresholds come from the service and carry their own words.
  interface Line {
    at: number;
    text: string;
    critical?: boolean;
  }
  interface Props {
    points: { at: string; value: number }[];
    from: number;
    to: number;
    gapMs: number;
    lines?: Line[];
    /** Text alternative with the last value. */
    label: string;
    /** Labels of the two ends of the time axis. */
    start: string;
    end: string;
    small?: boolean;
  }
  let { points, from, to, gapMs, lines = [], label, start, end, small = false }: Props = $props();

  const width = 600;
  const height = $derived(small ? 32 : 100);

  const range = $derived.by(() => {
    const all = [...points.map((p) => p.value), ...lines.map((l) => l.at)];
    let min = Math.min(...all);
    let max = Math.max(...all);
    if (!Number.isFinite(min)) return { min: 0, max: 1 };
    const pad = (max - min) * 0.1 || 1;
    return { min: min - pad, max: max + pad };
  });
  const y = (v: number): number => height - ((v - range.min) / (range.max - range.min)) * height;

  const path = $derived.by(() => {
    let d = '';
    let before = -Infinity;
    for (const p of points) {
      const at = Date.parse(p.at);
      const x = ((at - from) / (to - from || 1)) * width;
      d += `${at - before > gapMs ? 'M' : 'L'}${x.toFixed(1)} ${y(p.value).toFixed(1)}`;
      // A lone point still shows as a dot.
      if (at - before > gapMs) d += 'l0 0';
      before = at;
    }
    return d;
  });
</script>

<figure class:small>
  <div class="area">
    <svg viewBox="0 0 {width} {height}" preserveAspectRatio="none" role="img" aria-label={label}>
      {#each lines as line (line.at)}
        <line x1="0" x2={width} y1={y(line.at)} y2={y(line.at)} class="limit" class:critical={line.critical} />
      {/each}
      <path d={path} />
    </svg>
    {#each lines as line (line.at)}
      <span class="word" style:top="{(y(line.at) / height) * 100}%">{line.text}</span>
    {/each}
  </div>
  {#if !small}
    <figcaption><span>{start}</span><span>{end}</span></figcaption>
  {/if}
</figure>

<style>
  figure {
    margin: 0;
  }
  .area {
    position: relative;
    height: 5.5rem;
  }
  .small .area {
    height: 2rem;
  }
  svg {
    display: block;
    width: 100%;
    height: 100%;
    overflow: visible;
    color: var(--color-accent);
  }
  path {
    fill: none;
    stroke: currentColor;
    stroke-width: 1.75;
    stroke-linecap: round;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
  }
  .limit {
    stroke: var(--color-text-secondary);
    stroke-width: 1;
    stroke-dasharray: 4 4;
    vector-effect: non-scaling-stroke;
  }
  .limit.critical {
    stroke: var(--color-critical-fg);
  }
  .word {
    position: absolute;
    left: 0;
    transform: translateY(-100%);
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
    line-height: 1.1;
    background: var(--color-surface);
    padding-inline-end: var(--space-1);
  }
  figcaption {
    display: flex;
    justify-content: space-between;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }
  @media (forced-colors: active) {
    svg {
      color: CanvasText;
    }
  }
</style>
