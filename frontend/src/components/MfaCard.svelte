<script lang="ts">
  import { onMount } from 'svelte';
  import { errorText } from '../lib/authErrors';
  import { fmt, t } from '../lib/i18n';
  import { formatDateTime } from '../lib/format';
  import { qrPath } from '../lib/qr';
  import { disableMfa, enableMfa, fetchMfa, newRecoveryCodes, startEnrolment, untrust, type Enrolment, type MfaAnswer, type MfaStatus } from '../lib/mfa';
  import CopyButton from './CopyButton.svelte';
  import FormField from './FormField.svelte';
  import FormMessage from './FormMessage.svelte';

  // The rows of the card "Anmeldung". Two-factor login (ADR 0024): switch on with a QR code, keep the recovery
  // codes, switch off. The secret and the codes leave memory with the step
  // that shows them.
  let { onchange }: { onchange?: () => void } = $props();

  type Step = 'idle' | 'password' | 'scan' | 'codes' | 'disable' | 'recovery';
  let status = $state<MfaStatus | null>(null);
  let step = $state<Step>('idle');
  let enrolment = $state<Enrolment | null>(null);
  let codes = $state<string[]>([]);
  let password = $state('');
  let code = $state('');
  let busy = $state(false);
  let error = $state<string | null>(null);

  onMount(() => void fetchMfa().then((s) => (status = s)));

  const picture = $derived(enrolment ? qrPath(enrolment.otpauth_uri) : null);

  function show(next: Step): void {
    step = next;
    password = '';
    code = '';
    error = null;
    if (next !== 'scan') enrolment = null;
    if (next !== 'codes') codes = [];
  }

  async function run<T>(request: Promise<MfaAnswer<T>>, then: (value: T) => void): Promise<void> {
    busy = true;
    const r = await request;
    busy = false;
    if (r.ok) {
      then(r.value);
      return;
    }
    code = '';
    password = '';
    error = errorText(r.code, r.retryAfter, r.clockOffMinutes).text;
  }

  function changed(s: MfaStatus): void {
    status = s;
    onchange?.();
    if (s.recovery_codes) {
      show('codes');
      codes = s.recovery_codes;
    } else {
      show('idle');
    }
  }

  function submit(event: SubmitEvent): void {
    event.preventDefault();
    if (busy) return;
    const needsPassword = step !== 'scan';
    const needsCode = step !== 'password';
    if ((needsPassword && password === '') || (needsCode && code === '')) {
      error = t.errorRequired;
      return;
    }
    if (step === 'password') {
      void run(startEnrolment(password), (e) => {
        show('scan');
        enrolment = e;
      });
    } else if (step === 'scan') void run(enableMfa(code), changed);
    else if (step === 'disable') void run(disableMfa(password, code), changed);
    else void run(newRecoveryCodes(password, code), changed);
  }
</script>

<div class="mfa">
  <div class="acc-row">
    <span class="acc-key">{t.accTwoFactor}</span>
    {#if status}
      <span class="acc-value" data-testid="mfa-state">{status.enabled ? fmt('mfaOn', { count: status.recovery_codes_left }) : t.mfaOff}</span>
    {/if}
    {#if step === 'idle' && status}
      <span class="acc-actions">
        {#if status.enabled}
          <button type="button" onclick={() => show('recovery')}>{t.mfaNewCodes}</button>
          <button type="button" onclick={() => show('disable')}>{t.mfaDisable}</button>
        {:else}
          <button type="button" onclick={() => show('password')}>{t.mfaSetup}</button>
        {/if}
      </span>
    {/if}
  </div>
  {#if error}<FormMessage tone="critical" testid="mfa-error">{error}</FormMessage>{/if}

  {#if step === 'idle' && status?.enabled && status.trusted_browsers?.length}
    <ul class="trusted" aria-label={t.mfaTrusted} data-testid="mfa-trusted">
      {#each status.trusted_browsers as b (b.id)}
        <li class="acc-row">
          <span class="acc-key">{t.mfaTrusted}</span>
          <span class="acc-value">{[b.client || t.accBrowser, b.current ? t.accThisBrowser : '', fmt('mfaTrustedUntil', { date: formatDateTime(b.expires_at) ?? '' })].filter(Boolean).join(' · ')}</span>
          <span class="acc-actions"><button type="button" disabled={busy} onclick={() => void run(untrust({ id: b.id }), changed)}>{t.mfaUntrust}</button></span>
        </li>
      {/each}
    </ul>
  {/if}

  {#if step === 'codes'}
      <p>{t.mfaCodesIntro}</p>
      <ul class="codes" data-testid="mfa-codes">
        {#each codes as c (c)}<li><code>{c}</code></li>{/each}
      </ul>
      <div class="buttons">
        <CopyButton value={codes.join('\n')} />
        <button type="button" class="primary" onclick={() => show('idle')}>{t.mfaCodesSaved}</button>
      </div>
    {:else if step !== 'idle'}
      <form class="form" novalidate onsubmit={submit}>
        {#if step === 'scan' && enrolment && picture}
          <p>{t.mfaScan}</p>
          <svg class="qr" viewBox={`0 0 ${picture.size} ${picture.size}`} role="img" aria-label={t.mfaQrLabel}>
            <rect width={picture.size} height={picture.size} fill="var(--color-qr-paper)" />
            <path d={picture.path} fill="var(--color-qr-ink)" />
          </svg>
          <p><a href={enrolment.otpauth_uri}>{t.mfaOpenApp}</a></p>
          <p class="secondary">{t.mfaSecretLabel} <code data-testid="mfa-secret">{enrolment.secret}</code> <CopyButton value={enrolment.secret} /></p>
        {:else if step === 'disable'}
          <p>{t.mfaDisableIntro}</p>
        {:else if step === 'recovery'}
          <p>{t.mfaRecoveryIntro}</p>
        {/if}
        {#if step !== 'scan'}
          <FormField id="mfa-password" type="password" label={t.currentPasswordLabel} autocomplete="current-password" bind:value={password} disabled={busy} />
        {/if}
        {#if step !== 'password'}
          <FormField id="mfa-code" label={step === 'scan' ? t.mfaCodeLabel : t.mfaAnyCodeLabel} autocomplete="one-time-code" bind:value={code} disabled={busy} />
        {/if}
        <div class="buttons">
          <button type="submit" class="primary" disabled={busy}>{step === 'password' ? t.mfaContinue : step === 'scan' ? t.mfaEnable : step === 'disable' ? t.mfaDisable : t.mfaNewCodes}</button>
          <button type="button" disabled={busy} onclick={() => show('idle')}>{t.accCancel}</button>
        </div>
      </form>
  {/if}
</div>

<style>
  .mfa {
    display: grid;
    gap: var(--space-2);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .qr {
    width: min(14rem, 100%);
    height: auto;
    border-radius: var(--radius-lg);
  }

  .trusted {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .codes {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr));
    gap: var(--space-1);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .secondary {
    color: var(--color-text-secondary);
    overflow-wrap: anywhere;
  }
</style>
