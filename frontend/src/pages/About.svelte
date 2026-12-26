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
  <section class="hero">
    <BrandMark />
    <h2>Oarfish</h2>
    <p>Kleine Linux-Hardware im Browser verwalten.</p>
    <p class="ver">Version 0.1.0-alpha.34</p>
    <a class="button" href="#/settings/update">Was ist neu</a>
  </section>
  <Card id="project" title="Projekt" plain>
    <ul class="rows">
      <li><a href={repo}><span>Quellcode</span><span>GitHub ↗</span></a></li>
      <li><a href="{repo}/tree/main/docs"><span>Dokumentation</span><span>GitHub ↗</span></a></li>
      <li><a href="{repo}/issues"><span>Fehler melden</span><span>GitHub ↗</span></a></li>
      <li><a href="{repo}/blob/main/LICENSE"><span>Lizenz</span><span>Apache 2.0 ↗</span></a></li>
    </ul>
  </Card>
  <FoldCard id="parts" title="Open-Source-Bausteine">
    <ul class="rows">
      {#each parts as [name, lic]}<li><div><span>{name}</span><span>{lic}</span></div></li>{/each}
    </ul>
  </FoldCard>
</div>

<style>
  .about { display: grid; gap: var(--space-3); max-width: 32rem; margin-inline: auto; }
  .hero { display: grid; justify-items: center; gap: var(--space-2); padding: var(--space-6) var(--space-4); background: var(--color-surface); border-radius: var(--radius-lg); box-shadow: var(--shadow-card); text-align: center; }
  .hero :global(svg) { width: 5rem; height: 5rem; }
  h2 { font-size: var(--text-xl); font-weight: var(--weight-bold); }
  .ver { font-size: var(--text-sm); color: var(--color-text-secondary); }
  .rows li + li { border-block-start: 1px solid var(--color-border); }
  .rows li > * { display: flex; justify-content: space-between; gap: var(--space-3); padding: var(--space-2) 0; color: var(--color-text); text-decoration: none; }
  .rows span + span { color: var(--color-text-secondary); }
</style>
