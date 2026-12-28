<script lang="ts">
  import { checkBoardList, uploadBoardList, type BoardListResult } from '../lib/boardList';
  import { fmt, msg, t } from '../lib/i18n';

  // The installed board profile list on the page Hardware (ADR 0026).
  let { number, skipped, onchange }: { number: number; skipped: number; onchange: () => void } = $props();

  let busy = $state(false);
  let result = $state<BoardListResult | null>(null);
  let picker: HTMLInputElement;

  async function run(action: () => Promise<BoardListResult>) {
    busy = true;
    result = null;
    result = await action();
    busy = false;
    if (result === 'installed') onchange();
  }

  function chosen() {
    const files = Array.from(picker.files ?? []);
    picker.value = '';
    if (files.length > 0) void run(() => uploadBoardList(files));
  }
</script>

<div class="boards" data-testid="board-profiles">
  <h4 class="overline">{t.boardsHeading}</h4>
  {#if number > 0}<p>{fmt('boardsInstalled', { n: number })}</p>{/if}
  <div class="buttons">
    <button type="button" disabled={busy} onclick={() => void run(checkBoardList)}>{t.boardsCheck}</button>
    <button type="button" disabled={busy} onclick={() => picker.click()}>{t.boardsUpload}</button>
    <input bind:this={picker} type="file" multiple hidden accept=".json,.sig" aria-label={t.boardsUpload} onchange={chosen} />
  </div>
  {#if skipped > 0}<p class="hint">{fmt('boardsSkipped', { n: skipped })}</p>{/if}
  <p class="hint" role="status">{result ? msg('boards.' + result) : ''}</p>
</div>

<style>
  .boards,
  .buttons {
    display: flex;
    gap: var(--space-2);
  }

  .boards {
    flex-direction: column;
    margin-top: var(--space-2);
  }

  .buttons {
    flex-wrap: wrap;
  }

  h4,
  p {
    font-size: var(--text-sm);
    margin: 0;
  }

  p:empty {
    display: none;
  }

  /* Laptop window (base.css): both buttons in one line under the drawing. */
  @media (min-width: 60rem) and (max-height: 56rem) {
    .buttons button {
      padding-inline: var(--space-2);
      font-size: var(--text-xs);
    }
  }
</style>
