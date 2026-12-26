<script lang="ts">
  import BrandMark from '../components/BrandMark.svelte';
  import Card from '../components/Card.svelte';
  import FoldCard from '../components/FoldCard.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  const repo = 'https://github.com/swingstate/oarfish';
  const parts = [['Svelte', 'MIT'], ['Vite', 'MIT'], ['Go', 'BSD 3-Clause'], ['golang.org/x/crypto, x/sys', 'BSD 3-Clause']];
</script>

<PageHeader title="Über Oarfish" />
<div class="about">
  <section class="box">
    <div class="hero">
      <BrandMark />
      <div>
        <h2>Oarfish</h2>
        <p>Apps und Container selbst hosten, alles per Klick.</p>
        <p class="ver">Version 0.1.0-alpha.34 · <a href="#/settings/update">Was ist neu</a></p>
      </div>
    </div>
    <ul class="links">
      <li><a href={repo}>Quellcode ↗</a></li>
      <li><a href="{repo}/tree/main/docs">Dokumentation ↗</a></li>
      <li><a href="{repo}/issues">Fehler melden ↗</a></li>
      <li><a href="{repo}/blob/main/LICENSE">Apache 2.0 ↗</a></li>
    </ul>
  </section>
  <FoldCard id="parts" title="Open-Source-Bausteine">
    <ul class="rows">
      {#each parts as [name, lic]}<li><span>{name}</span><span>{lic}</span></li>{/each}
    </ul>
  </FoldCard>
</div>

<style>
  .about { display: grid; gap: var(--space-3); max-width: 36rem; margin-inline: auto; }
  .box { display: grid; gap: var(--space-3); padding: var(--space-4) 1.125rem; background: var(--color-surface); border-radius: var(--radius-lg); box-shadow: var(--shadow-card); }
  .hero { display: flex; align-items: center; gap: var(--space-4); }
  .hero :global(svg) { width: 4rem; height: 4rem; }
  h2 { font-size: var(--text-xl); font-weight: var(--weight-bold); }
  .ver { font-size: var(--text-sm); color: var(--color-text-secondary); }
  .links { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--space-2) var(--space-4); padding-block-start: var(--space-3); border-block-start: 1px solid var(--color-border); font-size: var(--text-sm); }
  .rows li { display: flex; justify-content: space-between; gap: var(--space-3); padding: 0.125rem 0; font-size: var(--text-sm); }
  .rows span + span { color: var(--color-text-secondary); }
</style>
