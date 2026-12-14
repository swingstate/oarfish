<script lang="ts">
  import Lazy from '../components/plugin/Lazy.svelte';

  // The page "Erweiterungen" (G8.3). Its code is in the renderer chunk, so the
  // initial frontend does not grow with it (ORB-NFR-006).
</script>

<Lazy name="PluginsPage" />
