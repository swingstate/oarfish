<script lang="ts">
  import { tick } from 'svelte';
  import { adminIsOpen } from '../../../lib/adminState.svelte';
  import { appTemplate, imageSource, type TemplateId } from '../../../lib/appTemplates';
  import { fmt, t } from '../../../lib/i18n';
  import type { KeyValueItem } from '../../../lib/ui';
  import Dialog from '../../Dialog.svelte';
  import FormField from '../../FormField.svelte';
  import Icon from '../../Icon.svelte';
  import KeyValueList from '../../KeyValueList.svelte';

  // The wizard of a new app (ADR 0019 A1): choose it, set it up, read what will
  // happen. Nothing is sent before the button of the last step.
  interface Props {
    id: string;
    /** The apps that are not there yet. */
    choices: TemplateId[];
    /** The first free port. */
    port: number;
    /** The place for app data in words. */
    place: string;
    busy: boolean;
    address: (port: number) => string;
    onadd: (template: TemplateId, port: number, account?: { email: string; password: string }) => void;
    onclose: () => void;
  }
  let { id, choices, port, place, busy, address, onadd, onclose }: Props = $props();

  const steps = [t.appsStepChoose, t.appsStepSetup, t.appsStepReview];
  let step = $state(0);
  // svelte-ignore state_referenced_locally
  let chosen = $state<TemplateId>(choices[0]!);
  // svelte-ignore state_referenced_locally
  let typedPort = $state<number | null>(port);
  // Safebucket makes its first account while it is set up.
  let email = $state('');
  let password = $state('');
  let heading: HTMLElement | undefined = $state();

  const app = $derived(appTemplate(chosen));
  const portValid = $derived(typedPort !== null && Number.isInteger(typedPort) && typedPort >= 8080 && typedPort <= 8099);
  const account = $derived(chosen === 'safebucket' ? { email: email.trim(), password } : undefined);
  const accountValid = $derived(!account || (/^[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,185}$/.test(account.email) && /^[!-~]{12,72}$/.test(account.password)));
  const ready = $derived(step === 0 || (portValid && accountValid));

  const setup = $derived<KeyValueItem[]>([
    { label: t.appsApp, value: app.name },
    { label: t.appsAddress, value: address(typedPort ?? port), mono: true },
    ...(app.ports ? [{ label: t.appsMorePorts, value: app.ports.join(', '), mono: true }] : []),
    ...(account ? [{ label: t.appsEmail, value: account.email }] : []),
    { label: t.appsData, value: app.data ? place : t.appsDataNone },
    { label: t.appsMemory, value: fmt('appsMemoryMost', { n: app.memoryMiB }) },
  ]);
  const images = $derived<KeyValueItem[]>(
    app.images.flatMap((image) => [
      { label: t.appsImage, value: image.slice(image.indexOf('/') + 1), mono: true },
      { label: t.appsSource, value: imageSource(image) },
    ]),
  );

  async function go(to: number): Promise<void> {
    step = to;
    await tick();
    heading?.focus();
  }

  function submit(event: SubmitEvent): void {
    event.preventDefault();
    if (busy || !ready) return;
    if (step < 2) void go(step + 1);
    else onadd(chosen, typedPort!, account);
  }
</script>

<Dialog {id} title={t.appsAdd} {busy} {onclose} medium>
  <ol class="steps" aria-label={t.appsSteps}>
    {#each steps as name, i (name)}
      <li data-status={i < step ? 'done' : i === step ? 'current' : 'next'} aria-current={i === step ? 'step' : undefined}>
        <span class="mark" aria-hidden="true">{#if i < step}<Icon name="success" />{:else}{i + 1}{/if}</span>
        <span>{name}</span>
      </li>
    {/each}
  </ol>
  <form novalidate autocomplete="off" onsubmit={submit}>
    <div class="page">
      <h3 class="visually-hidden" tabindex="-1" bind:this={heading}>{steps[step]}</h3>
      {#if step === 0}
        <label class="field">
          <span>{t.appsApp}</span>
          <select bind:value={chosen} data-testid="apps-template">
            {#each choices as c (c)}<option value={c}>{appTemplate(c).name}</option>{/each}
          </select>
        </label>
        <div class="about" data-testid="apps-about">
          <span class="avatar" aria-hidden="true">{app.name.slice(0, 1)}</span>
          <div>
            <p class="name">{app.name}</p>
            <p>{t[app.text]}</p>
          </div>
        </div>
      {:else if step === 1}
        <label class="field">
          <span>{t.appsPort}</span>
          <span class="help" id="{id}-port-help">{t.appsPortRule}</span>
          <input type="number" min="8080" max="8099" bind:value={typedPort} aria-invalid={portValid ? undefined : 'true'} aria-describedby="{id}-port-help" data-testid="apps-port" />
        </label>
        {#if account}
          <FormField id="apps-email" label={t.appsEmail} help={t.appsEmailHelp} autocomplete="off" bind:value={email} />
          <FormField id="apps-password" type="password" label={t.appsPassword} help={t.appsPasswordRule} autocomplete="new-password" bind:value={password} />
        {/if}
      {:else}
        <div data-testid="apps-review">
          <KeyValueList lined items={setup} />
          <h4 class="overline">{t.appsImageHeading}</h4>
          <KeyValueList lined items={images} />
          <p class="help pinned">{t.appsImagePinned}</p>
        </div>
        <p class="help">{chosen === 'safebucket' ? t.appsSafebucketAddress : t.appsOpenNetwork}</p>
        {#if !adminIsOpen()}<p class="help" data-testid="apps-needs-admin">{t.plgDialogAdmin}</p>{/if}
      {/if}
    </div>
    <div class="buttons">
      <button type="button" disabled={busy} onclick={onclose}>{t.plgCancel}</button>
      <span class="gap"></span>
      {#if step > 0}<button type="button" disabled={busy} onclick={() => void go(step - 1)} data-testid="apps-back">{t.appsBack}</button>{/if}
      <button type="submit" class="primary" disabled={busy || !ready} data-testid={step === 2 ? 'apps-add-confirm' : 'apps-next'}>{step === 2 ? t.appsAddConfirm : t.appsNext}</button>
    </div>
  </form>
</Dialog>

<style>
  .steps {
    display: flex;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .steps li {
    display: flex;
    flex: 1;
    align-items: center;
    gap: var(--space-2);
    padding-bottom: var(--space-2);
    border-bottom: 3px solid var(--color-border);
  }

  .steps li:not([data-status='next']) {
    border-color: var(--color-accent);
  }

  .steps [data-status='current'] {
    font-weight: var(--weight-semibold);
    color: var(--color-text);
  }

  .mark {
    display: inline-grid;
    place-items: center;
    flex: none;
    width: 1.5rem;
    height: 1.5rem;
    font-size: var(--text-xs);
    font-weight: var(--weight-semibold);
    background: var(--color-surface-muted);
    border-radius: var(--radius-full);
  }

  [data-status='current'] .mark {
    color: var(--color-accent-fg);
    background: var(--color-accent);
  }

  [data-status='done'] .mark {
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
  }

  form,
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    gap: var(--space-4);
  }

  /* The same height in the short steps, so the buttons stay where they are. */
  .page {
    min-height: 16rem;
    padding-top: var(--space-2);
  }

  .field {
    display: grid;
    gap: var(--space-1);
    font-weight: var(--weight-medium);
  }

  .help {
    font-size: var(--text-sm);
    font-weight: var(--weight-regular);
    color: var(--color-text-secondary);
  }

  .overline {
    margin-top: var(--space-4);
  }

  .pinned {
    margin-top: var(--space-2);
  }

  .about {
    display: flex;
    align-items: start;
    gap: var(--space-3);
    padding: var(--space-4);
    background: var(--color-surface-muted);
    border-radius: var(--radius-md);
  }

  .avatar {
    display: inline-grid;
    place-items: center;
    flex: none;
    width: 2.75rem;
    height: 2.75rem;
    font-size: var(--text-lg);
    font-weight: var(--weight-bold);
    color: var(--color-information-fg);
    background: var(--color-information-bg);
    border-radius: var(--radius-md);
  }

  .name {
    font-weight: var(--weight-semibold);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .gap {
    flex: 1;
  }

  @media (max-width: 30rem) {
    .steps li:not([data-status='current']) span:last-child {
      display: none;
    }

    .steps li:not([data-status='current']) {
      flex: 0 0 auto;
    }
  }
</style>
