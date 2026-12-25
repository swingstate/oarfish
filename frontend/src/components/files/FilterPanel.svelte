<script lang="ts">
  import { noFilter, type FileFilter } from '../../lib/files.svelte';
  import { t } from '../../lib/i18n';

  // The filter of the page Dateien (ADR 0017 A4): it narrows what both panes
  // have loaded and reads nothing.
  let { id, filter = $bindable() }: { id: string; filter: FileFilter } = $props();
</script>

<div {id} class="panel" role="group" aria-label={t.filesFilter} data-testid="filter-panel">
  <label>
    <span>{t.filesPropKind}</span>
    <select bind:value={filter.kind} data-testid="filter-kind">
      <option value="">{t.filesFilterAny}</option>
      <option value="directory">{t.filesFilterFolders}</option>
      <option value="file">{t.filesFilterFiles}</option>
      <option value="doc">{t['filesType.doc']}</option>
      <option value="image">{t['filesType.image']}</option>
      <option value="music">{t['filesType.music']}</option>
      <option value="video">{t['filesType.video']}</option>
      <option value="archive">{t['filesType.archive']}</option>
      <option value="text">{t['filesType.text']}</option>
    </select>
  </label>
  <label>
    <span>{t.filesSortSize}</span>
    <select bind:value={filter.size} data-testid="filter-size">
      <option value="">{t.filesFilterAny}</option>
      <option value="small">{t.filesFilterSmall}</option>
      <option value="medium">{t.filesFilterMedium}</option>
      <option value="large">{t.filesFilterLarge}</option>
    </select>
  </label>
  <label>
    <span>{t.filesSortTime}</span>
    <select bind:value={filter.time} data-testid="filter-time">
      <option value="">{t.filesFilterAny}</option>
      <option value="today">{t.filesFilterToday}</option>
      <option value="week">{t.filesFilterWeek}</option>
      <option value="older">{t.filesFilterOlder}</option>
    </select>
  </label>
  <button type="button" data-testid="filter-reset" onclick={() => (filter = noFilter())}>{t.filesFilterReset}</button>
  <p>{t.filesFilterHint}</p>
</div>

<style>
  .panel {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--space-2) var(--space-3);
    padding: var(--space-3);
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  label {
    display: grid;
    flex: 1 1 9rem;
    gap: var(--space-1);
    max-width: 14rem;
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  select {
    width: 100%;
    font-size: var(--text-sm);
  }

  p {
    flex-basis: 100%;
    margin: 0;
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }
</style>
