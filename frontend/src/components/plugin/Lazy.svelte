<script lang="ts" module>
  // One dynamic import for the whole renderer, shared by every place.
  let loading: Promise<typeof import('./lazy/index')> | null = null;
  export function loadRenderer(): Promise<typeof import('./lazy/index')> {
    loading ??= import('./lazy/index');
    return loading;
  }
</script>

<script lang="ts">
  import { t } from '../../lib/i18n';
  import PageHeader from '../PageHeader.svelte';

  // Shows one component of the renderer chunk, loaded on first use. While it
  // loads: "Wird geladen …"; if it cannot be loaded: "Nicht verfügbar". The
  // core page around it is already complete.
  type Name = 'BackupPage' | 'Framed' | 'MonitorPage' | 'ObjectView' | 'PluginPage' | 'PluginsPage';
  // A page passes its title: the header strip, with the user menu, is then there
  // while the chunk loads and when it cannot be loaded.
  let { name, props = {}, title }: { name: Name; props?: Record<string, unknown>; title?: string } = $props();
</script>

{#await loadRenderer()}
  {#if title}<PageHeader {title} holdFocus />{/if}
  <p role="status" class="secondary">{t.plgPartLoading}</p>
{:then m}
  {@const C = m[name] as import('svelte').Component<Record<string, unknown>>}
  <C {...props} />
{:catch}
  {#if title}<PageHeader {title} />{/if}
  <p role="alert" class="secondary">{t.plgPartUnavailable}</p>
{/await}

<style>
  .secondary {
    color: var(--color-text-secondary);
  }
</style>
