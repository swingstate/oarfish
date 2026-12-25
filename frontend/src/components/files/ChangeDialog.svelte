<script lang="ts">
  import { counts, type ChangeKind, type Job } from '../../lib/fileJobs';
  import { placeText } from '../../lib/files.svelte';
  import { formatBytes } from '../../lib/format';
  import { fmt, t } from '../../lib/i18n';
  import Dialog from '../Dialog.svelte';

  // The one question before a change of files (ADR 0017 A3): the name, the
  // numbers of the count, the rights, and what would be replaced.
  interface Props {
    job: Job;
    oncount: () => void;
    ongo: () => void;
    onclose: () => void;
  }
  let { job = $bindable(), oncount, ongo, onclose }: Props = $props();

  const titles = $derived<Record<ChangeKind, string>>({
    new: t.filesDlgNewTitle, rename: t.filesDlgRenameTitle, copy: t.filesDlgCopyTitle, move: t.filesDlgMoveTitle, delete: t.filesDlgDeleteTitle,
    newfile: t.filesNewFile, link: t.filesLink, chmod: t.filesRights, pack: t.filesPack, unpack: t.filesUnpack,
  });
  const goTexts = $derived<Record<ChangeKind, string>>({
    new: t.filesDlgCreate, rename: t.filesDlgRename, copy: t.filesDlgCopy, move: t.filesDlgMove, delete: t.filesDlgDelete,
    newfile: t.filesDlgCreate, link: t.filesDlgCreate, chmod: t.filesDlgApply, pack: t.filesPack, unpack: t.filesUnpack,
  });
  const sizeOf = (n: number): string => formatBytes(n) ?? '';
</script>

<Dialog id="files-change" title={titles[job.kind]} {onclose}>
  <form
    onsubmit={(e) => {
      e.preventDefault();
      if (job.taken !== null) job.replace = true;
      ongo();
    }}
  >
    {#if job.kind === 'new' || job.kind === 'rename' || job.kind === 'newfile' || job.kind === 'link'}
      <label>
        <span>{t.filesDlgName}</span>
        <input type="text" bind:value={job.text} maxlength="255" autocomplete="off" spellcheck="false" data-testid="files-name" />
      </label>
      {#if job.kind === 'link'}
        <label>
          <span>{t.filesLinkTarget}</span>
          <input type="text" bind:value={job.target} maxlength="1024" autocomplete="off" spellcheck="false" data-testid="files-target" />
        </label>
      {/if}
    {:else}
      <p data-testid="files-names">{job.names.length === 1 ? job.names[0] : fmt('filesSelectedCount', { n: String(job.names.length) })}</p>
      {#if job.counted}
        <p class="secondary" data-testid="files-counted">{fmt('filesDlgCount', { entries: String(job.counted.entries), size: sizeOf(job.counted.bytes) })}</p>
        {#if job.kind === 'copy' && job.counted.skipped > 0}<p class="secondary">{fmt('filesDlgCountSkipped', { n: String(job.counted.skipped) })}</p>{/if}
      {:else if !job.error && counts(job)}
        <p class="secondary" role="status">{t.filesDlgCounting}</p>
      {/if}
      {#if job.kind === 'copy' || job.kind === 'move'}<p class="secondary">{fmt('filesDlgTarget', { place: placeText(job.destRoot, job.destPath) })}</p>{/if}
      {#if job.kind === 'delete'}<p class="secondary">{job.permanent ? t.filesDlgPermanent : t.filesDlgToTrash}</p>{/if}
    {/if}
    {#if job.kind === 'pack'}
      <label>
        <span>{t.filesPackName}</span>
        <input type="text" bind:value={job.text} maxlength="255" autocomplete="off" spellcheck="false" data-testid="files-name" />
      </label>
    {/if}
    {#if job.kind === 'chmod'}
      <table class="rights">
        <thead>
          <tr><td></td><th>{t.filesRightRead}</th><th>{t.filesRightWrite}</th><th>{t.filesRightRun}</th></tr>
        </thead>
        <tbody>
          {#each [t.filesRightOwner, t.filesRightGroup, t.filesRightOthers] as who, w (w)}
            <tr>
              <th>{who}</th>
              {#each [t.filesRightRead, t.filesRightWrite, t.filesRightRun] as what, r (r)}
                {@const bit = (4 >> r) << (6 - 3 * w)}
                <td><input type="checkbox" aria-label="{who}: {what}" data-testid="right-{w}-{r}" checked={(job.mode & bit) !== 0} onchange={(e) => (job.mode = e.currentTarget.checked ? job.mode | bit : job.mode & ~bit)} /></td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
      <p class="secondary">{t.filesRightNew}</p>
      <p class="secondary">{t.filesRightRunHint}</p>
      {#if job.folders}
        <label class="check">
          <input
            type="checkbox"
            data-testid="files-recursive"
            checked={job.recursive}
            onchange={(e) => {
              job.recursive = e.currentTarget.checked;
              job.counted = null;
              if (job.recursive) oncount();
            }}
          />
          <span>{t.filesRightRecursive}</span>
        </label>
      {/if}
    {/if}
    {#if job.taken !== null}<p role="alert" data-testid="files-taken">{fmt(job.names.length > 1 ? 'filesDlgTakenMany' : 'filesDlgTaken', { name: job.taken })}</p>{/if}
    {#if job.error}<p role="alert" class="error">{job.error}</p>{/if}
    <div class="actions">
      <button type="button" onclick={onclose}>{t.filesDlgCancel}</button>
      <button type="submit" class="primary" class:danger={job.kind === 'delete'} aria-disabled={job.busy || (counts(job) && !job.counted) ? true : undefined} data-testid="files-go">
        {job.taken !== null ? t.filesDlgReplace : job.permanent ? t.filesDlgPermanentBtn : goTexts[job.kind]}
      </button>
    </div>
  </form>
</Dialog>

<style>
  .rights {
    border-collapse: collapse;
    font-size: var(--text-sm);
  }

  .rights th,
  .rights td {
    padding: var(--space-1) var(--space-2);
    text-align: start;
    font-weight: var(--weight-regular);
  }

  form {
    display: grid;
    gap: var(--space-3);
  }

  label {
    display: grid;
    gap: var(--space-1);
    font-size: var(--text-sm);
  }

  label.check {
    display: flex;
    align-items: center;
    gap: var(--space-2);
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
