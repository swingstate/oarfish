<script lang="ts">
  import type { Volume } from '../../lib/drives';
  import { filesAvailable, keepPlace } from '../../lib/files.svelte';

  let { volume }: { volume: Volume } = $props();
  // Files offers /mnt; a mount point elsewhere, or without Files, is only text.
  const inside = $derived(filesAvailable() && volume.mount.startsWith('/mnt/') ? volume.mount.slice('/mnt/'.length) : null);
</script>

{#if inside}<a href="#/files" onclick={() => keepPlace(0, { root: 'mnt', path: inside })}>{volume.mount}</a>{:else}<span>{volume.mount}</span>{/if}
