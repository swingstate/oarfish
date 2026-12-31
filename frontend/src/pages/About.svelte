<script lang="ts">
  import { onMount } from 'svelte';
  import BrandMark from '../components/BrandMark.svelte';
  import Dialog from '../components/Dialog.svelte';
  import FoldCard from '../components/FoldCard.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { fmt, t } from '../lib/i18n';
  import { fetchReleaseNotes } from '../lib/releaseNotes';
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

  // "Was ist neu" opens the release notes of the running version in a dialog
  // instead of leading to the update area (owner, 2026-12-29). The build
  // embeds them as /release-notes.txt; a build without a notes file of its
  // own shows the empty hint. Read once, on the first opening: the notes
  // cannot change while this page is loaded (a new version reloads the page,
  // lib/version.ts).
  let newsOpen = $state(false);
  let notesPhase = $state<'idle' | 'loading' | 'done'>('idle');
  let notes = $state<string | null>(null);
  let newsOpener: HTMLButtonElement | undefined = $state();

  async function openNews(): Promise<void> {
    newsOpen = true;
    if (notesPhase !== 'idle') return;
    notesPhase = 'loading';
    notes = await fetchReleaseNotes();
    notesPhase = 'done';
  }
</script>

<PageHeader title={t.navAbout} />
<div class="about">
  <section class="box">
    <div class="hero">
      <BrandMark />
      <div>
        <h2>Oarfish</h2>
        <p>{t.aboutTagline}</p>
        <p class="ver">{#if version}{fmt('versionLine', { version })}{' · '}{/if}<button type="button" class="news" bind:this={newsOpener} aria-haspopup="dialog" onclick={() => void openNews()} data-testid="about-news-open">{t.aboutNews}</button></p>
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

<Dialog id="about-news" title={t.aboutNews} open={newsOpen} onclose={() => (newsOpen = false)} returnFocus={newsOpener}>
  {#if version}<p class="news-version">{fmt('versionLine', { version })}</p>{/if}
  {#if notesPhase === 'loading'}
    <p class="news-version" role="status">{t.aboutNewsLoading}</p>
  {:else if notes !== null}
    <!-- Release notes are one text node, never markup (ADR 0010 U9). The box scrolls, so it
         takes the focus to be scrolled with the keyboard (WCAG 2.1.1). -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="notes-text" role="group" aria-label={t.updNotesHeading} tabindex="0" data-testid="about-news-notes">{notes}</div>
  {:else}
    <p data-testid="about-news-empty">{t.updNotesEmpty}</p>
  {/if}
  <div class="buttons">
    <button type="button" onclick={() => (newsOpen = false)} data-testid="about-news-close">{t.aboutNewsClose}</button>
  </div>
</Dialog>

<style>
  .about { display: grid; gap: var(--space-3); max-width: 36rem; margin-inline: auto; }
  .box { display: grid; gap: var(--space-3); padding: var(--space-4) 1.125rem; background: var(--color-surface); border-radius: var(--radius-lg); box-shadow: var(--shadow-card); }
  .hero { display: flex; align-items: center; gap: var(--space-4); }
  .hero :global(svg) { width: 4rem; height: 4rem; }
  h2 { font-size: var(--text-xl); font-weight: var(--weight-bold); }
  .ver { font-size: var(--text-sm); color: var(--color-text-secondary); }
  /* The opener looks like the link it replaces, inline in the version line;
     a target inside a line of text keeps its text size (WCAG 2.5.8 inline). */
  .news {
    display: inline-block;
    min-width: 0;
    min-height: 0;
    padding: 0;
    font: inherit;
    color: var(--color-accent);
    background: none;
    border: none;
    border-radius: 0;
    text-decoration: underline;
    text-underline-offset: 0.18em;
    cursor: pointer;
  }
  .news:hover { text-decoration-thickness: 2px; }
  .news-version { font-size: var(--text-sm); color: var(--color-text-secondary); }
  /* Plain text with its line breaks, in a box that scrolls instead of growing
     without end (the same shape as the notes of the update page). */
  .notes-text {
    max-height: 40vh;
    overflow: auto;
    padding: var(--space-3);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: var(--text-sm);
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }
  .buttons { display: flex; flex-wrap: wrap; gap: var(--space-2); }
  .buttons button { flex: 1 1 9rem; }
  @media (forced-colors: active) {
    .notes-text { border-color: CanvasText; }
  }
  .links { display: flex; flex-wrap: wrap; justify-content: space-between; gap: var(--space-2) var(--space-4); padding-block-start: var(--space-3); border-block-start: 1px solid var(--color-border); font-size: var(--text-sm); }
  .rows li { display: flex; justify-content: space-between; gap: var(--space-3); padding: 0.125rem 0; font-size: var(--text-sm); }
  .texts { padding-block-start: var(--space-2); font-size: var(--text-sm); }
  .rows span + span { color: var(--color-text-secondary); }
</style>
