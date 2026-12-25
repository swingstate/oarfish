<script lang="ts">
  import type { Trash } from '../../lib/fileJobs';
  import { placeText, type ChangeBody } from '../../lib/files.svelte';
  import { formatBytes } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import Dialog from '../Dialog.svelte';

  // The trash of one place (ADR 0017 A3): bring back what was chosen, or empty
  // it after a second question.
  interface Props {
    trash: Trash;
    onchange: (body: ChangeBody) => void;
    onclose: () => void;
  }
  let { trash = $bindable(), onchange, onclose }: Props = $props();
  const sizeOf = (n: number): string => formatBytes(n) ?? '';
</script>

<Dialog id="files-trash" title={t.filesTrash} wide {onclose}>
  <p class="secondary">{placeText(trash.root, trash.path.split('/')[0] ?? '')}</p>
  {#if trash.error}<p role="alert" class="error">{trash.error}</p>{/if}
  {#if trash.items === null && !trash.error}
    <p role="status" class="secondary">{t.filesLoading}</p>
  {:else if trash.items && trash.items.length === 0}
    <p class="secondary" data-testid="trash-empty">{t.filesTrashNothing}</p>
  {:else if trash.items}
    <ul class="trash" data-testid="trash-list">
      {#each trash.items as item (item.id)}
        <li>
          <label class="check">
            <input type="checkbox" value={item.id} bind:group={trash.chosen} />
            <span class="truncate">{item.name}</span>
            <span class="secondary truncate">{placeText(trash.root, item.dir)} · {sizeOf(item.bytes)}</span>
          </label>
        </li>
      {/each}
    </ul>
  {/if}
  {#if trash.sure}<p role="alert">{t.filesTrashSure}</p>{/if}
  <div class="actions">
    <button type="button" onclick={onclose}>{t.actClose}</button>
    {#if trash.items && trash.items.length > 0}
      <button type="button" class="danger" data-testid="trash-clear" onclick={() => (trash.sure ? onchange({ op: 'trash_empty', root: trash.root, path: trash.path }) : (trash.sure = true))}>{trash.sure ? t.filesDlgPermanentBtn : t.filesTrashClear}</button>
      <button type="button" class="primary" data-testid="trash-restore" disabled={trash.chosen.length === 0 || trash.chosen.length > 64} onclick={() => onchange({ op: 'restore', root: trash.root, path: trash.path, names: [...trash.chosen] })}>{t.filesTrashRestore}</button>
    {/if}
  </div>
</Dialog>

<style>
  label.check {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .trash {
    max-height: calc(100vh - 18rem);
    margin: 0;
    padding: 0;
    overflow: auto;
    list-style: none;
  }

  .trash label {
    min-width: 0;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  .error {
    color: var(--color-warning-fg);
  }

  .secondary {
    color: var(--color-text-secondary);
  }
</style>
