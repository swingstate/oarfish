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

  // Shows one component of the renderer chunk, loaded on first use. While it
  // loads: "Wird geladen …"; if it cannot be loaded: "Nicht verfügbar". The
  // core page around it is already complete.
  type Name = 'Framed' | 'ObjectView' | 'PluginPage' | 'PluginsPage';
  let { name, props = {} }: { name: Name; props?: Record<string, unknown> } = $props();
</script>

{#await loadRenderer()}
  <p role="status" class="secondary">{t.plgPartLoading}</p>
{:then m}
  {@const C = m[name] as import('svelte').Component<Record<string, unknown>>}
  <C {...props} />
{:catch}
  <p role="alert" class="secondary">{t.plgPartUnavailable}</p>
{/await}

<style>
  .secondary {
    color: var(--color-text-secondary);
  }
</style>
