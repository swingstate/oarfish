<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { saveProfile } from '../lib/account';
  import { withAdmin } from '../lib/admin.svelte';
  import { fetchUsers, loadUserLink, setUser, userErrorText, userLink } from '../lib/hardwareUser.svelte';
  import { fmt, t } from '../lib/i18n';
  import { startFolder } from '../lib/profile.svelte';
  import FormField from './FormField.svelte';
  import FormMessage from './FormMessage.svelte';

  // The choice of a user of the hardware (ORB-ONB-007, ADR 0021), on the first
  // start and on the page Konto: one that exists, or a new one. "Later" is to
  // leave it alone. The names are read only after a click.
  interface Props {
    onlinked?: () => void;
  }
  let { onlinked }: Props = $props();

  let loading = $state(true);
  let mode = $state<'link' | 'create' | null>(null);
  let users = $state<string[]>([]);
  let chosen = $state('');
  let name = $state('');
  let busy = $state(false);
  let fieldError = $state<string | null>(null);
  let error = $state<string | null>(null);
  let input: HTMLInputElement | undefined = $state();
  let select: HTMLSelectElement | undefined = $state();

  const link = $derived(userLink());

  onMount(() => void loadUserLink().then(() => (loading = false)));

  const refused = (r: { ok: boolean; code?: string }) => !r.ok && r.code === 'admin_required';

  async function choose(wanted: 'link' | 'create'): Promise<void> {
    error = fieldError = null;
    busy = true;
    const r = await withAdmin(() => fetchUsers(), refused);
    busy = false;
    if (r === null) return;
    if (!r.ok) {
      error = userErrorText(r.code, r.retryAfter);
      return;
    }
    users = r.value.users;
    chosen = users[0] ?? '';
    name ||= r.value.unfinished;
    mode = wanted;
    await tick();
    (wanted === 'link' ? select : input)?.focus();
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || !mode) return;
    const action = mode;
    const wanted = action === 'link' ? chosen : name.trim();
    error = null;
    fieldError = action === 'create' && (!/^[a-z][a-z0-9-]{0,30}$/.test(wanted) || wanted.startsWith('oarfish')) ? t['huErr.account_name_invalid']! : null;
    if (fieldError) {
      input?.focus();
      return;
    }
    busy = true;
    const r = await withAdmin(() => setUser(action, wanted), refused);
    // The own folder is where the file manager starts now, unless one was chosen.
    if (r?.ok && startFolder() === '') await saveProfile({ start_folder: 'own' });
    busy = false;
    if (r === null) return;
    if (!r.ok) {
      error = userErrorText(r.code, r.retryAfter);
      return;
    }
    mode = null;
    onlinked?.();
  }
</script>

<div class="choice" data-testid="user-choice">
  {#if loading}
    <p role="status">{t.onbLoading}</p>
  {:else if link === null}
    <p role="alert">{t.onbError}</p>
  {:else if link.reason !== ''}
    <p data-testid="user-reason">{link.reason === 'needs_component_set' ? t.huNeedsSet : t.huUnavailable}</p>
  {:else if link.name !== ''}
    <p data-testid="user-linked">{fmt('huLinked', { name: link.name })}</p>
  {:else}
    <p class="secondary">{t.huIntro}</p>
    <div class="options">
      <button type="button" aria-pressed={mode === 'link'} disabled={busy} onclick={() => void choose('link')}>
        <strong>{t.huUseExisting}</strong><span>{t.huUseExistingHelp}</span>
      </button>
      <button type="button" aria-pressed={mode === 'create'} disabled={busy} onclick={() => void choose('create')}>
        <strong>{t.huCreateNew}</strong><span>{t.huCreateNewHelp}</span>
      </button>
    </div>
    {#if mode === 'link' && users.length === 0}
      <p data-testid="user-none">{t.huNoUsers}</p>
    {:else if mode}
      <form novalidate onsubmit={submit}>
        {#if mode === 'link'}
          <label for="user-existing">{t.huUser}</label>
          <select id="user-existing" bind:this={select} bind:value={chosen} disabled={busy}>
            {#each users as u (u)}<option value={u}>{u}</option>{/each}
          </select>
        {:else}
          <FormField id="user-new" label={t.huNewName} help={t.huNewNameHelp} autocomplete="off" bind:value={name} bind:input error={fieldError} disabled={busy} />
        {/if}
        <div><button type="submit" class="primary" disabled={busy}>{busy ? t.huWorking : mode === 'link' ? t.huLink : t.huCreate}</button></div>
      </form>
    {/if}
    {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}
  {/if}
</div>

<style>
  .choice,
  form {
    display: grid;
    gap: var(--space-3);
  }

  form {
    max-width: 28rem;
    gap: var(--space-2);
  }

  .secondary {
    color: var(--color-text-secondary);
  }

  .options {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
    gap: var(--space-2);
  }

  .options button {
    display: grid;
    align-content: start;
    justify-items: start;
    gap: var(--space-1);
    padding: var(--space-3);
    text-align: start;
    white-space: normal;
    border-radius: var(--radius-md);
  }

  .options span {
    font-size: var(--text-sm);
    font-weight: var(--weight-regular, 400);
    color: var(--color-text-secondary);
  }

  .options button[aria-pressed='true'] {
    border-color: var(--color-logo-ink);
    box-shadow: inset 0 0 0 1px var(--color-logo-ink);
  }

  label {
    font-weight: var(--weight-medium);
  }

  select {
    min-height: 2.5rem;
    padding: 0 var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  /* Phone: 44 CSS px and 1rem text, so that iOS does not zoom the page on focus. */
  @media (max-width: 39.999rem) {
    select {
      min-height: var(--target-touch);
      font-size: 1rem;
    }
  }
</style>
