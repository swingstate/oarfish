<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { ensureAdmin } from '../lib/admin.svelte';
  import { fetchText, filesErrorText, joinPath, prepareUpload, sendUpload } from '../lib/files.svelte';
  import { t } from '../lib/i18n';
  import Dialog from './Dialog.svelte';

  // Editing a text file (ADR 0017 A3.14): a plain text field. Saving names the
  // size and time of the file as it was opened; if it differs now, nothing is
  // written. Line endings and a byte order mark stay as they were.
  interface Props {
    root: string;
    path: string;
    name: string;
    size: number;
    mtime: number;
    /** kept: the old version is in the trash. */
    onclose: (saved: boolean, kept?: boolean) => void;
  }
  let { root, path, name, size, mtime, onclose }: Props = $props();

  const limit = 1 << 20;
  let text = $state<string | null>(null);
  let opened = '';
  let crlf = false;
  let mark = '';
  let error = $state<string | null>(null);
  let busy = $state(false);
  /** Closing with changes is asked a second time. */
  let sure = $state(false);
  const dirty = $derived(text !== null && text !== opened);
  const abort = new AbortController();
  onDestroy(() => abort.abort());

  const bytes = (s: string): number => new TextEncoder().encode(s).length;

  onMount(async () => {
    const r = await fetchText(root, joinPath(path, name));
    if (!r.ok) {
      error = filesErrorText(r.code, r.retryAfter);
      return;
    }
    let value = r.value;
    // The reader of the answer drops a byte order mark; the size tells.
    if (value.startsWith('\uFEFF')) value = value.slice(1);
    if (size === bytes(value) + 3) mark = '\uFEFF';
    crlf = value.includes('\r\n');
    if (crlf && /(^|[^\r])\n/.test(value)) {
      error = t.filesEditMixed;
      return;
    }
    opened = value.replace(/\r\n/g, '\n');
    text = opened;
  });

  async function save(): Promise<void> {
    if (text === null || busy || !dirty) return;
    const content = new Blob([mark + (crlf ? text.replace(/\n/g, '\r\n') : text)]);
    if (content.size > limit) {
      error = t['filesErr.files_too_large'];
      return;
    }
    if (!(await ensureAdmin())) return;
    busy = true;
    error = null;
    const ticket = await prepareUpload({ root, path, name, size: content.size, replace: false, base_size: size, base_mtime: mtime });
    const sent = ticket.ok ? await sendUpload(ticket.value.ticket, content, abort.signal) : ticket;
    busy = false;
    if (sent.ok) onclose(true, sent.trashed);
    else error = filesErrorText(sent.code, sent.retryAfter);
  }

  function leave(): void {
    if (dirty && !sure) sure = true;
    else onclose(false);
  }
</script>

<Dialog id="files-edit" title={name} wide busy={dirty || busy} onclose={leave}>
  {#if error}<p role="alert" class="error">{error}</p>{/if}
  {#if text !== null}
    <textarea bind:value={text} oninput={() => (sure = false)} aria-label={name} spellcheck="false" data-testid="files-text"></textarea>
  {:else if !error}
    <p role="status" class="secondary">{t.filesLoading}</p>
  {/if}
  {#if sure}<p role="alert" data-testid="files-discard">{t.filesEditDiscard}</p>{/if}
  <div class="actions">
    <button type="button" data-testid="files-edit-close" onclick={leave}>{sure ? t.filesEditDiscardButton : t.actClose}</button>
    {#if text !== null}
      <button type="button" class="primary" data-testid="files-save" aria-disabled={!dirty || busy ? true : undefined} onclick={() => void save()}>{t.filesSave}</button>
    {/if}
  </div>
</Dialog>

<style>
  textarea {
    box-sizing: border-box;
    width: 100%;
    height: max(12rem, calc(100vh - 16rem));
    padding: var(--space-3);
    font-family: var(--font-mono);
    font-size: var(--text-sm);
    background: var(--color-surface);
    color: var(--color-text);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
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
