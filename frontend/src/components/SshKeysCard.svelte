<script lang="ts">
  import { withAdmin } from '../lib/admin.svelte';
  import { adminIsOpen } from '../lib/adminState.svelte';
  import { fingerprintOf, pastedKey, sshKeys, userErrorText, type KeyChange, type SshKey, type SshKeys } from '../lib/hardwareUser.svelte';
  import { fmt, t } from '../lib/i18n';
  import Card from './Card.svelte';
  import Dialog from './Dialog.svelte';
  import FormMessage from './FormMessage.svelte';

  // The SSH keys of the linked user (ORB-AUTH-006, ADR 0021). They are read in
  // the administration mode. A private key is refused here, before anything is
  // sent. The password is only in its input element and in the one request.
  interface Props {
    user: string;
  }
  let { user }: Props = $props();

  let list = $state<SshKeys | null>(null);
  let busy = $state(false);
  let error = $state<string | null>(null);
  let removing = $state<string | null>(null);

  let adding = $state(false);
  let text = $state('');
  let fingerprint = $state<string | null>(null);
  let hasPassword = $state(false);
  let addError = $state<string | null>(null);
  let file: HTMLInputElement | undefined = $state();
  let password: HTMLInputElement | undefined = $state();

  const pasted = $derived(pastedKey(text));
  const editable = $derived(!!list?.ssh.standard);

  async function run(c: KeyChange): Promise<string | null> {
    busy = true;
    const r = await withAdmin(() => sshKeys(c), (x) => !x.ok && x.code === 'admin_required');
    busy = false;
    if (r === null) return '';
    if (r.ok) {
      list = r.value;
      return null;
    }
    return userErrorText(r.code, r.retryAfter);
  }

  async function show(): Promise<void> {
    error = await run({ action: 'list' });
  }

  // Read without a click while the mode is open anyway.
  let asked = false;
  $effect(() => {
    if (asked || !adminIsOpen()) return;
    asked = true;
    void show();
  });

  async function remove(k: SshKey): Promise<void> {
    if (!list) return;
    const failed = await run({ action: 'remove', fingerprint: k.fingerprint, revision: list.revision });
    removing = null;
    if (failed) {
      await show(); // somebody else may have changed the file
      error = failed;
    } else error = failed;
  }

  const lastWay = $derived(!!list && list.keys.length === 1 && !list.other && !list.ssh.password);

  $effect(() => {
    fingerprint = null;
    if (pasted.state !== 'public') return;
    const { line } = pasted;
    let current = true;
    void fingerprintOf(line).then((f) => {
      if (current) fingerprint = f;
    });
    return () => {
      current = false;
    };
  });

  function typed(): void {
    addError = null;
    if (pastedKey(text).state !== 'private') return;
    text = ''; // not kept, not sent
    addError = t.skPrivate;
  }

  async function choose(event: Event & { currentTarget: HTMLInputElement }): Promise<void> {
    const picked = event.currentTarget.files?.[0];
    event.currentTarget.value = '';
    if (!picked) return;
    text = picked.size > 8192 ? '?' : await picked.text();
    typed();
  }

  function close(): void {
    if (busy) return;
    adding = false;
    text = '';
    addError = null;
    hasPassword = false;
  }

  async function add(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || pasted.state !== 'public' || !list) return;
    addError = null;
    const secret = password?.value ?? '';
    const failed = await run({ action: 'add', key: pasted.line, password: secret });
    if (password) password.value = '';
    hasPassword = false;
    if (failed === null) close();
    else addError = failed || null;
  }
</script>

<Card id="ssh-keys" title={t.skTitle} icon="link">
  {#if !list}
    <div class="line">
      <span class="what secondary">{t.skIntro}</span>
      <button type="button" disabled={busy} onclick={() => void show()}>{t.skShow}</button>
    </div>
  {:else if !list.ssh.running}
    <p class="secondary" data-testid="ssh-off">{t.skOff}</p>
  {:else}
    <ul data-testid="ssh-keys-list">
      {#each list.keys as k (k.fingerprint)}
        <li>
          <div class="line">
            <span class="what">
              <strong>{k.comment || t.skNoName}</strong>
              <span class="secondary">{[k.kind.replace(/^ssh-|@openssh\.com$/g, ''), k.added ? t.skAdded : '', k.options ? t.skOptions : ''].filter(Boolean).join(' · ')}</span>
              <code class="secondary">{k.fingerprint}</code>
            </span>
            {#if editable}
              {#if removing === k.fingerprint}
                <span class="buttons">
                  <button type="button" disabled={busy} onclick={() => void remove(k)}>{lastWay ? t.skRemoveLast : t.skRemoveYes}</button>
                  <button type="button" onclick={() => (removing = null)}>{t.accCancel}</button>
                </span>
              {:else}
                <button type="button" disabled={busy} aria-label={fmt('skRemoveName', { name: k.comment || k.fingerprint })} onclick={() => (removing = k.fingerprint)}>{t.skRemove}</button>
              {/if}
            {/if}
          </div>
          {#if removing === k.fingerprint && lastWay}<FormMessage tone="warning" testid="ssh-last">{fmt('skLastWarning', { name: user })}</FormMessage>{/if}
        </li>
      {:else}
        <li class="secondary">{t.skNone}</li>
      {/each}
    </ul>
    {#if !editable}<p class="secondary">{t.skNotStandard}</p>{/if}
    {#if list.ssh.limited}<p class="secondary">{t.skLimited}</p>{/if}
    {#if list.other}<p class="secondary">{t.skOther}</p>{/if}
    {#if editable}<div class="end"><button type="button" disabled={busy} onclick={() => (adding = true)}>{t.skAdd}</button></div>{/if}
  {/if}
  {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}
</Card>

{#if adding && list}
  <Dialog id="ssh-add" title={t.skAdd} {busy} onclose={close}>
    <form novalidate onsubmit={add} autocomplete="off">
      <label for="ssh-key">{t.skKeyLabel}</label>
      <textarea id="ssh-key" rows="4" spellcheck="false" autocapitalize="off" autocomplete="off" bind:value={text} oninput={typed} disabled={busy} aria-describedby="ssh-key-help"></textarea>
      <p class="secondary" id="ssh-key-help">{t.skKeyHelp}</p>
      <div>
        <button type="button" disabled={busy} onclick={() => file?.click()}>{t.skFile}</button>
        <input type="file" accept=".pub" hidden bind:this={file} onchange={choose} data-testid="ssh-file" />
      </div>
      <details>
        <summary>{t.skHowTitle}</summary>
        <p class="secondary">{t.skHow}</p>
        <p><code>ssh-keygen -t ed25519</code></p>
      </details>
      {#if pasted.state === 'invalid'}<p class="secondary" role="status">{t.skInvalid}</p>{/if}
      {#if pasted.state === 'public'}
        <div class="preview" data-testid="ssh-preview">
          <strong>{pasted.comment || t.skNoName}</strong>
          <span class="secondary">{fmt('skFor', { name: user })}</span>
          {#if fingerprint}<code class="secondary">{fingerprint}</code>{/if}
        </div>
        {#if list.password}
          <FormMessage tone="warning" testid="ssh-warning">{t.skWarning}</FormMessage>
          <label for="ssh-password">{t.adminPasswordLabel}</label>
          <input id="ssh-password" type="password" autocomplete="current-password" bind:this={password} oninput={() => (hasPassword = !!password?.value)} disabled={busy} />
        {/if}
      {/if}
      {#if addError}<FormMessage tone="critical" testid="ssh-error">{addError}</FormMessage>{/if}
      <div class="end">
        <button type="button" onclick={close} disabled={busy}>{t.accCancel}</button>
        <button type="submit" class="primary" disabled={busy || pasted.state !== 'public' || (list.password && !hasPassword)}>{busy ? t.huWorking : t.skAddSubmit}</button>
      </div>
    </form>
  </Dialog>
{/if}

<style>
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    padding: var(--space-2) 0;
    font-size: var(--text-sm);
    border-bottom: 1px solid var(--color-border);
  }

  .line {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .what {
    flex: 1;
  }

  .what,
  .preview {
    display: grid;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .secondary {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  code.secondary {
    font-size: var(--text-xs, 0.75rem);
  }

  .buttons,
  .end {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .end {
    justify-content: flex-end;
    padding-top: var(--space-2);
  }

  form {
    display: grid;
    gap: var(--space-2);
  }

  label {
    font-weight: var(--weight-medium);
  }

  button {
    flex: none;
    white-space: nowrap;
  }

  textarea,
  input[type='password'] {
    width: 100%;
    padding: var(--space-2) var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  textarea {
    font-family: var(--font-mono, monospace);
    font-size: var(--text-sm);
    resize: vertical;
  }
</style>
