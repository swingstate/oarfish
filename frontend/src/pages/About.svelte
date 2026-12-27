<script lang="ts">
  import { onMount } from 'svelte';
  import BrandMark from '../components/BrandMark.svelte';
  import FoldCard from '../components/FoldCard.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { fmt, t } from '../lib/i18n';
  import { SETTINGS_UPDATE_HASH } from '../lib/settingsArea';
  import { fetchVersion } from '../lib/version';

  const repo = 'https://github.com/swingstate/oarfish';
  // The same projects as THIRD_PARTY_NOTICES.txt; About.test.ts compares them.
  const parts = [
    ['Svelte', 'MIT'],
    ['Vite', 'MIT'],
    ['qrcode-generator', 'MIT'],
    ['Go', 'BSD 3-Clause'],
    ['golang.org/x/crypto', 'BSD 3-Clause'],
    ['Simple Icons', 'CC0 1.0'],
  ];

  let version = $state<string | null>(null);
  onMount(() => void fetchVersion().then((v) => (version = v)));
</script>

<PageHeader title={t.navAbout} />
<div class="about">
  <section class="box">
    <div class="hero">
      <BrandMark />
      <div>
        <h2>Oarfish</h2>
        <p>{t.aboutTagline}</p>
        <p class="ver">{#if version}{fmt('versionLine', { version })}{' · '}{/if}<a href={SETTINGS_UPDATE_HASH}>{t.aboutNews}</a></p>
      </div>
    </div>
    <ul class="links">
      <li><a href={repo} target="_blank" rel="noopener noreferrer">{t.aboutSource} ↗</a></li>
      <li><a href="{repo}/tree/main/docs" target="_blank" rel="noopener noreferrer">{t.aboutDocs} ↗</a></li>
      <li><a href="{repo}/issues" target="_blank" rel="noopener noreferrer">{t.aboutReport} ↗</a></li>
      <li><a href="{repo}/blob/main/LICENSE" target="_blank" rel="noopener noreferrer">Apache 2.0 ↗</a></li>
    </ul>
  </section>
  <FoldCard id="parts" title={t.aboutParts}>
    <ul class="rows">
      {#each parts as [name, lic]}<li><span>{name}</span><span>{lic}</span></li>{/each}
    </ul>
    <p class="texts"><a href="{repo}/blob/main/THIRD_PARTY_NOTICES.txt" target="_blank" rel="noopener noreferrer">{t.aboutNotices} ↗</a></p>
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
  .texts { padding-block-start: var(--space-2); font-size: var(--text-sm); }
  .rows span + span { color: var(--color-text-secondary); }
</style>
