<script lang="ts" module>
  import type { Drive, DriveArray, Volume } from '../../lib/drives';

  /** What the dialog asks. */
  export type Ask =
    | { kind: 'details'; drive: Drive }
    | { kind: 'mount'; volume: Volume }
    | { kind: 'format'; drive: Drive }
    | { kind: 'create' }
    | { kind: 'replace'; array: DriveArray }
    | { kind: 'dissolve'; array: DriveArray }
    | { kind: 'reformat'; array: DriveArray }
    | { kind: 'tool'; tool: 'raid' | 'smart' };
</script>

<script lang="ts">
  import { untrack } from 'svelte';
  import { arrayName, contentText, detailItems, drivesErrorText, fsChoices, fsText, kindText, proposeName, sizeText, usable, validName, type Answer, type Change, type DriveList, type Health } from '../../lib/drives';
  import { fmt, msg, t } from '../../lib/i18n';
  import Dialog from '../Dialog.svelte';
  import FormField from '../FormField.svelte';
  import KeyValueList from '../KeyValueList.svelte';

  interface Props {
    ask: Ask;
    list: DriveList;
    health: Health | undefined;
    /** Sends the change; null: the person closed the password dialog. */
    send: (c: Change) => Promise<Answer<string> | null>;
    onclose: () => void;
  }
  let { ask, list, health, send, onclose }: Props = $props();

  // The dialog is made anew for every question, so its fields start from it.
  // A reload of the drives behind it does not change what was typed.
  const start = untrack(() => ({ ask, list }));
  const drive = start.ask.kind === 'format' ? start.ask.drive : null;
  const free = usable(start.list);
  const choices = fsChoices(start.list.formats, drive);
  const label = start.ask.kind === 'mount' ? start.ask.volume.label : drive ? (drive.volumes[0]?.label ?? '') : '';
  // A new file system keeps the name the array had, unless another is typed.
  const kept = start.ask.kind === 'reformat' ? (start.ask.array.volume?.label ?? '') : '';
  const need = start.ask.kind === 'replace' ? start.ask.array.size : 0;
  const candidates = start.ask.kind === 'replace' ? free.filter((d) => d.size >= need) : free;

  let name = $state(validName(kept) ? kept : proposeName(label, start.list));
  let fs = $state(choices[0] ?? 'ext4');
  let picked = $state<string[]>(start.ask.kind === 'create' && free.length === 2 ? free.map((d) => d.id) : start.ask.kind === 'replace' && candidates.length === 1 ? [candidates[0]!.id] : []);
  let erase = $state(false);
  let busy = $state(false);
  let nameError = $state<string | null>(null);
  let error = $state<{ text: string; seq: number } | null>(null);
  let seq = 0;

  const chosen = $derived(drive ? [drive] : candidates.filter((d) => picked.includes(d.id)));
  /** Something is on a chosen drive: its deletion is asked for on its own. */
  const holds = $derived(ask.kind === 'reformat' || chosen.some((d) => d.state !== 'empty'));
  const named = $derived(ask.kind === 'mount' || ask.kind === 'format' || ask.kind === 'create' || ask.kind === 'reformat');
  const makes = $derived(ask.kind === 'format' || ask.kind === 'create' || ask.kind === 'reformat');
  const ready = $derived((!holds || erase) && (ask.kind !== 'create' || chosen.length >= 2) && (ask.kind !== 'replace' || chosen.length === 1));

  const title = $derived(
    ask.kind === 'details' ? ask.drive.name : { mount: t.drvMount, format: t.drvFormat, create: t.drvNewArray, replace: t.drvReplace, dissolve: t.drvDissolve, reformat: t.drvReformat, tool: ask.kind === 'tool' && ask.tool === 'raid' ? t.drvRaidInstall : t.drvSmartInstall }[ask.kind],
  );
  const confirm = $derived({ details: '', mount: t.drvMount, format: t.drvFormat, create: t.drvCreate, replace: t.drvReplace, dissolve: t.drvDissolve, reformat: t.drvReformat, tool: t.drvInstall }[ask.kind]);
  const driveText = (d: Drive) => [d.name, kindText(d), sizeText(d.size), contentText(d)].filter(Boolean).join(' · ');
  const target = $derived(
    ask.kind === 'format'
      ? driveText(ask.drive)
      : ask.kind === 'mount'
        ? [ask.volume.name, fsText(ask.volume.fs), sizeText(ask.volume.size), ask.volume.label && fmt('drvQuoted', { label: ask.volume.label })].filter(Boolean).join(' · ')
        : ask.kind === 'replace' || ask.kind === 'dissolve' || ask.kind === 'reformat'
          ? `${arrayName(ask.array)} · ${sizeText(ask.array.size)}`
          : ask.kind === 'tool'
            ? ask.tool === 'raid'
              ? t.drvInstallRaid
              : t.drvInstallSmart
            : ask.kind === 'create' && chosen.length >= 2
              ? fmt('drvArraySize', { size: sizeText(Math.min(...chosen.map((d) => d.size))) })
              : '',
  );
  const warning = $derived(ask.kind === 'format' ? t.drvFormatWarning : ask.kind === 'create' ? t.drvArrayWarning : ask.kind === 'replace' ? t.drvFormatWarning : ask.kind === 'dissolve' || ask.kind === 'reformat' ? t.drvDissolveWarning : null);

  function change(): Change | null {
    const drives = chosen.map((d) => d.id);
    switch (ask.kind) {
      case 'mount':
        return { action: 'mount', id: ask.volume.id, name };
      case 'format':
        return { action: 'format', drives, name, fs, erase };
      case 'create':
        return { action: 'array_create', level: 'raid1', drives, name, fs, erase };
      case 'replace':
        return { action: 'array_add', id: ask.array.id, drives, erase };
      case 'dissolve':
        return { action: 'array_remove', id: ask.array.id };
      case 'reformat':
        return { action: 'array_format', id: ask.array.id, name, fs, erase };
      case 'tool':
        return { action: 'tool_install', tool: ask.tool };
    }
    return null;
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    const c = change();
    if (busy || !ready || !c) return;
    nameError = named && !validName(name) ? t.drvNameInvalid : null;
    error = null;
    if (nameError) return;
    busy = true;
    const r = await send(c);
    busy = false;
    if (!r || r.ok) return;
    if (r.code === 'name_taken' || r.code === 'name_invalid') nameError = drivesErrorText(r.code);
    else error = { text: drivesErrorText(r.code, r.retryAfter), seq: ++seq };
  }

  function pick(id: string, on: boolean): void {
    picked = ask.kind === 'replace' ? [id] : on ? [...picked, id] : picked.filter((p) => p !== id);
    erase = false;
  }
</script>

<Dialog id="storage" {title} {busy} {onclose}>
  {#if ask.kind === 'details'}
    <KeyValueList items={detailItems(ask.drive, health)} lined />
    <div class="buttons"><button type="button" onclick={onclose} data-testid="storage-cancel">{t.drvClose}</button></div>
  {:else}
    {#if target}<p class="target" data-testid="storage-target">{target}</p>{/if}
    <form novalidate onsubmit={submit}>
      {#if ask.kind === 'create' || ask.kind === 'replace'}
        <fieldset>
          <legend>{ask.kind === 'create' ? t.drvMembers : t.drvNewDrive}</legend>
          {#each candidates as d (d.id)}
            <label class="pick">
              <input type={ask.kind === 'create' ? 'checkbox' : 'radio'} name="drive" checked={picked.includes(d.id)} disabled={busy || (ask.kind === 'create' && picked.length >= 8 && !picked.includes(d.id))} onchange={(e) => pick(d.id, e.currentTarget.checked)} data-testid="pick-{d.name}" />
              <span>{driveText(d)}</span>
            </label>
          {:else}
            <p class="hint">{t.drvPickOne}</p>
          {/each}
          {#if ask.kind === 'create' && chosen.length < 2}<p class="hint">{t.drvPickTwo}</p>{/if}
        </fieldset>
      {/if}
      {#if named}
        <FormField id="storage-name" label={t.drvName} bind:value={name} autocomplete="off" error={nameError} disabled={busy} />
      {/if}
      {#if makes}
        <div class="field">
          <label for="storage-fs">{t.drvFileSystem}</label>
          <select id="storage-fs" bind:value={fs} disabled={busy} data-testid="storage-fs">
            {#each choices as c (c)}<option value={c}>{msg(`drvFsChoice.${c}`)}</option>{/each}
          </select>
        </div>
        {#if !list.owner}<p class="hint" data-testid="no-owner">{t.drvNoOwner}</p>{/if}
      {/if}
      {#if ask.kind === 'create'}<p class="hint">{t.drvNoBackup}</p>{/if}
      {#if warning}<p class="warning" data-testid="storage-warning">{warning}</p>{/if}
      {#if holds}
        <label class="pick"><input type="checkbox" bind:checked={erase} disabled={busy} data-testid="storage-erase" /><span>{t.drvErase}</span></label>
      {/if}
      {#if error}{#key error.seq}<p class="error" role="alert" data-testid="storage-error">{error.text}</p>{/key}{/if}
      <div class="buttons">
        <button type="button" onclick={onclose} disabled={busy} data-testid="storage-cancel">{t.updCancel}</button>
        <button type="submit" class={warning ? 'danger' : 'primary'} disabled={busy || !ready} data-testid="storage-confirm">{busy ? t.drvStarting : confirm}</button>
      </div>
    </form>
  {/if}
</Dialog>

<style>
  .target,
  .hint {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }
  form,
  .field {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-3);
  }
  .field {
    gap: var(--space-1);
  }
  fieldset {
    display: grid;
    gap: var(--space-1);
    min-width: 0;
    margin: 0;
    padding: 0;
    border: 0;
  }
  legend,
  .field label {
    padding: 0;
    font-weight: var(--weight-medium);
  }
  .pick {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 2rem;
  }
  .pick input {
    flex: none;
    width: 1.1rem;
    height: 1.1rem;
    margin: 0;
    accent-color: var(--color-accent);
  }
  .pick span {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  select {
    min-height: 2.5rem;
    padding: var(--space-2) var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }
  .warning,
  .error {
    font-size: var(--text-sm);
    font-weight: var(--weight-medium);
    color: var(--color-critical-fg);
  }
  .warning {
    color: var(--color-warning-fg);
  }
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
  .buttons button {
    flex: 1 1 9rem;
  }

  /* Phone: touch targets of at least 44 CSS px, and 1rem text in the select
     so that iOS does not zoom the page on focus (tokens.css). */
  @media (max-width: 39.999rem) {
    .pick {
      min-height: var(--target-touch);
    }

    select {
      min-height: var(--target-touch);
      font-size: 1rem;
    }
  }
</style>
