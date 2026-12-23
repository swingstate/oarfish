<script lang="ts">
  import type { Tone } from '../../lib/ui';
  let { text, tone }: { text: string; tone: Tone } = $props();
</script>

<!-- A state as one word; the dot only supports it. -->
<span class="state" data-tone={tone}>{text}</span>

<style>
  .state {
    display: inline-flex;
    align-items: center;
    gap: 0.4em;
    font-size: var(--text-sm);
    font-weight: var(--weight-medium);
    color: var(--color-neutral-fg);
  }
  .state::before {
    content: '';
    flex: none;
    width: 0.45em;
    height: 0.45em;
    background: currentColor;
    border-radius: var(--radius-full);
  }
  .state[data-tone='success'] {
    color: var(--color-success-fg);
  }
  .state[data-tone='information'] {
    color: var(--color-information-fg);
  }
  .state[data-tone='warning'] {
    color: var(--color-warning-fg);
  }
  .state[data-tone='critical'] {
    color: var(--color-critical-fg);
  }
</style>
