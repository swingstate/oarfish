<script lang="ts">
  import { tick } from 'svelte';
  import { adminIsOpen } from '../../../lib/adminState.svelte';
  import { appFolder, appTemplate, imageSource, placeText, type TemplateId } from '../../../lib/appTemplates';
  import { fmt, t } from '../../../lib/i18n';
  import { testedText } from '../../../lib/appTested';
  import type { VerifiedApps } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';
  import Badge from '../../Badge.svelte';
  import Dialog from '../../Dialog.svelte';
  import FormField from '../../FormField.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import WizardSteps from './WizardSteps.svelte';

  // The wizard of a new app (ADR 0019 A1): choose it, set it up, read what will
  // happen. Nothing is sent before the button of the last step.
  interface Props {
    id: string;
    /** The apps that are not there yet. */
    choices: TemplateId[];
    /** The first free port. */
    port: number;
    /** The place for app data: "" is the system card. */
    place: string;
    busy: boolean;
    /** Which apps were tested on this hardware. */
    verified?: VerifiedApps;
    address: (port: number) => string;
    onadd: (template: TemplateId, port: number, account?: { email?: string; password: string }) => void;
    /** Offered as the last choice; goes on with the wizard of an own container. */
    onown?: () => void;
    onclose: () => void;
  }
  let { id, choices, port, place, busy, verified, address, onadd, onown, onclose }: Props = $props();

  const steps = [t.appsStepChoose, t.appsStepSetup, t.appsStepReview];
  let step = $state(0);
  // svelte-ignore state_referenced_locally
  let picked = $state<TemplateId | 'own'>(choices[0] ?? 'own');
  // svelte-ignore state_referenced_locally
  let typedPort = $state<number | null>(port);
  // Safebucket and PhotoPrism make their first account while they are set up.
  let email = $state('');
  let password = $state('');
  let heading: HTMLElement | undefined = $state();

  const own = $derived(picked === 'own');
  const chosen = $derived<TemplateId>(picked === 'own' ? 'excalidraw' : picked);
  const app = $derived(appTemplate(chosen));
  const portValid = $derived(typedPort !== null && Number.isInteger(typedPort) && typedPort >= 8080 && typedPort <= 8099);
  // PhotoPrism's first account has a fixed name, so it takes the password only.
  const account = $derived(chosen === 'safebucket' ? { email: email.trim(), password } : chosen === 'photoprism' ? { password } : undefined);
  const accountValid = $derived(!account || ((account.email === undefined || /^[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,185}$/.test(account.email)) && /^[!-~]{12,72}$/.test(account.password)));
  const ready = $derived(step === 0 || (portValid && accountValid));

  // Where the data goes stands in the set-up step and once more before the end.
  const where = $derived<KeyValueItem[]>(
    app.data
      ? [
          { label: t.appsPlace, value: placeText(place), testid: 'apps-where' },
          { label: t.appsFolder, value: appFolder(place, chosen), mono: true },
        ]
      : [{ label: t.appsPlace, value: t.appsDataNone, testid: 'apps-where' }],
  );
  const setup = $derived<KeyValueItem[]>([
    { label: t.appsApp, value: app.name },
    { label: t.appsAddress, value: address(typedPort ?? port), mono: true },
    ...(app.ports ? [{ label: t.appsMorePorts, value: app.ports.join(', '), mono: true }] : []),
    ...(account?.email !== undefined ? [{ label: t.appsEmail, value: account.email }] : []),
    ...where,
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
    if (own) onown?.();
    else if (step < 2) void go(step + 1);
    else onadd(chosen, typedPort!, account);
  }
</script>

<Dialog {id} title={t.appsAdd} {busy} {onclose} medium>
  <WizardSteps {steps} {step} />
  <form novalidate autocomplete="off" onsubmit={submit}>
    <div class="page">
      <h3 class="visually-hidden" tabindex="-1" bind:this={heading}>{steps[step]}</h3>
      {#if step === 0}
        <label class="field">
          <span>{t.appsApp}</span>
          <select bind:value={picked} data-testid="apps-template">
            {#each choices as c (c)}<option value={c}>{appTemplate(c).name}</option>{/each}
            {#if onown}<option value="own">{t.ownTitle}</option>{/if}
          </select>
        </label>
        <div class="about" data-testid="apps-about">
          <span class="avatar" aria-hidden="true">{own ? '+' : app.name.slice(0, 1)}</span>
          <div>
            <p class="name">{own ? t.ownTitle : app.name}</p>
            <p>{own ? t.ownAbout : t[app.text]}</p>
            {#if verified && !own}
              <p class="help" data-testid="apps-tested">{#if verified.apps[chosen]}<Badge tone="success">{t.appsVerified}</Badge>{/if} {testedText(verified, chosen)}</p>
            {/if}
          </div>
        </div>
      {:else if step === 1}
        <label class="field">
          <span>{t.appsPort}</span>
          <span class="help" id="{id}-port-help">{t.appsPortRule}</span>
          <input type="number" min="8080" max="8099" bind:value={typedPort} aria-invalid={portValid ? undefined : 'true'} aria-describedby="{id}-port-help" data-testid="apps-port" />
        </label>
        {#if account}
          {#if account.email !== undefined}
            <FormField id="apps-email" label={t.appsEmail} help={t.appsEmailHelp} autocomplete="off" bind:value={email} />
          {/if}
          <FormField id="apps-password" type="password" label={t.appsPassword} help={chosen === 'photoprism' ? t.appsPhotoprismPassword : t.appsPasswordRule} autocomplete="new-password" bind:value={password} />
        {/if}
        <KeyValueList lined items={where} />
        {#if app.data}<p class="help">{t.appsPlaceWhere}</p>{/if}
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
</style>
