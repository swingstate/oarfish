<script lang="ts">
  import { fmt, t } from '../lib/i18n';

  // A small button beside an address (page Netzwerk, D-C132). It says
  // "Kopiert" after a copy; when the browser refuses (no secure context, no
  // permission), it stays "Kopieren" and nothing else happens.
  let { value, testid, label }: { value: string; testid?: string; label?: string } = $props();
  let done = $state(false);

  async function copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(value);
      done = true;
    } catch {
      done = false;
    }
  }
</script>

<button type="button" class="copy" onclick={() => void copy()} aria-label={label ?? fmt('netCopyLabel', { address: value })} data-testid={testid}>{done ? t.netCopied : (label ?? t.netCopy)}</button>

<style>
  .copy {
    min-height: var(--target-min);
    padding: 0 var(--space-2);
    font-size: var(--text-xs);
    border-radius: var(--radius-full);
    vertical-align: middle;
  }
</style>
