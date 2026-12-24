<script lang="ts">
  import { onMount } from 'svelte';
  import { ensureAdmin } from '../lib/admin.svelte';
  import { fetchTrashPercent, filesErrorText, saveTrashPercent } from '../lib/files.svelte';
  import { fmt, t } from '../lib/i18n';
  import Card from './Card.svelte';
  import FormMessage from './FormMessage.svelte';

  // Settings, card Dateien (ADR 0017 A3.5): how much a trash may take. It is
  // not shown where there are no files.
  let percent = $state<number | null>(null);
  let message = $state<string | null>(null);
  const choices = $derived([...new Set([0, 1, 2, 5, 10, 15, 20, percent ?? 5])].sort((a, b) => a - b));

  onMount(async () => {
    percent = await fetchTrashPercent();
  });

  async function change(event: Event): Promise<void> {
    const box = event.currentTarget as HTMLSelectElement;
    const next = Number(box.value);
    const before = percent;
    message = null;
    if (!(await ensureAdmin())) {
      box.value = String(before);
      return;
    }
    const r = await saveTrashPercent(next);
    if (r.ok) percent = r.value;
    else {
      box.value = String(before);
      message = filesErrorText(r.code, r.retryAfter);
    }
  }
</script>

{#if percent !== null}
  <Card id="files" title={t.navFiles} icon="folder" data-testid="trash-card">
    <label>
      <span>{t.filesTrashSetting}</span>
      <select value={String(percent)} onchange={(e) => void change(e)}>
        {#each choices as c (c)}
          <option value={String(c)}>{c === 0 ? t.filesTrashOff : fmt('filesTrashShare', { p: String(c) })}</option>
        {/each}
      </select>
    </label>
    {#if message}<FormMessage tone="critical"><p>{message}</p></FormMessage>{/if}
  </Card>
{/if}

<style>
  label {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }
</style>
