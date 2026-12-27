<script lang="ts">
  import { onMount, tick } from 'svelte';
  import FormField from '../components/FormField.svelte';
  import FormMessage from '../components/FormMessage.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { errorText, type ErrorField } from '../lib/authErrors';
  import { t } from '../lib/i18n';
  import { login, loginCode, type SessionInfo } from '../lib/session';

  interface Props {
    /** Why the login page is shown: the session ended, or the user signed out. */
    notice?: 'expired' | 'loggedOut' | null;
    onAuthenticated: (session: SessionInfo | null) => void;
  }
  let { notice = null, onAuthenticated }: Props = $props();

  let username = $state('');
  let password = $state('');
  let code = $state('');
  let trust = $state(false); // never preselected (ADR 0024 T12)
  let second = $state(false); // the password was right, the code is asked
  let codeInput: HTMLInputElement | undefined = $state();
  let busy = $state(false);
  let error = $state<{ text: string; field: ErrorField } | null>(null);
  let errorSeq = $state(0); // a new node per error, so the same sentence is announced again
  let userInput: HTMLInputElement | undefined = $state();
  let passwordInput: HTMLInputElement | undefined = $state();

  onMount(() => userInput?.focus());

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy) return;
    if (second) {
      await submitCode();
      return;
    }
    if (username === '' || password === '') {
      await fail({ text: t.errorRequired, field: username === '' ? 'username' : 'password' });
      return;
    }
    busy = true;
    const result = await login(username, password);
    password = ''; // never kept after a submit
    busy = false;
    if (result.ok) {
      if (result.session?.state === 'mfa_required') {
        second = true;
        error = null;
        await tick();
        codeInput?.focus();
        return;
      }
      onAuthenticated(result.session);
      return;
    }
    await fail(errorText(result.code, result.retryAfter));
  }

  async function submitCode(): Promise<void> {
    if (code === '') {
      await fail({ text: t.errorRequired, field: 'code' });
      return;
    }
    busy = true;
    const result = await loginCode(code, trust);
    code = '';
    busy = false;
    if (result.ok) {
      onAuthenticated(result.session);
      return;
    }
    if (result.code === 'mfa_expired') await back();
    await fail(errorText(result.code, result.retryAfter, result.clockOffMinutes));
  }

  async function back(): Promise<void> {
    second = false;
    code = '';
    trust = false;
    error = null;
    await tick();
    userInput?.focus();
  }

  async function fail(e: { text: string; field: ErrorField }): Promise<void> {
    error = e;
    errorSeq++;
    await tick();
    (second ? codeInput : e.field === 'username' ? userInput : passwordInput)?.focus();
  }
</script>

<div data-testid="login">
  <PageHeader title={t.loginTitle} />
  <div class="stack">
    <p>{second ? t.mfaLoginIntro : t.loginIntro}</p>
    {#if notice === 'expired'}
      <FormMessage tone="information" testid="login-notice">{t.loginExpired}</FormMessage>
    {:else if notice === 'loggedOut'}
      <FormMessage tone="information" testid="login-notice">{t.loginLoggedOut}</FormMessage>
    {/if}
    {#key errorSeq}
      {#if error}<FormMessage tone="critical" testid="form-error">{error.text}</FormMessage>{/if}
    {/key}
    <form class="form" novalidate onsubmit={submit}>
      {#if second}
        <FormField
          id="login-code"
          label={t.mfaAnyCodeLabel}
          autocomplete="one-time-code"
          bind:value={code}
          bind:input={codeInput}
          error={error?.field === 'code' ? error.text : null}
          disabled={busy}
        />
        <label class="trust"><input type="checkbox" bind:checked={trust} disabled={busy} /> {t.mfaTrust}</label>
      {:else}
        <FormField
          id="login-username"
          label={t.usernameLabel}
          autocomplete="username"
          bind:value={username}
          bind:input={userInput}
          error={error?.field === 'username' ? error.text : null}
          disabled={busy}
        />
        <FormField
          id="login-password"
          type="password"
          label={t.passwordLabel}
          autocomplete="current-password"
          bind:value={password}
          bind:input={passwordInput}
          error={error?.field === 'password' ? error.text : null}
          disabled={busy}
        />
      {/if}
      <div class="buttons">
        <button type="submit" class="primary" disabled={busy}>{busy ? t.loginWorking : t.loginSubmit}</button>
        {#if second}<button type="button" disabled={busy} onclick={() => void back()}>{t.onbBack}</button>{/if}
      </div>
    </form>
  </div>
</div>

<style>
  .trust {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: var(--target-min);
  }

  .buttons {
    display: flex;
    gap: var(--space-2);
  }
</style>
