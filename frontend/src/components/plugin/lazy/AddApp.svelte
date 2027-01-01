<script lang="ts">
  import { tick } from 'svelte';
  import { appCategories, appFolder, appTemplate, appTemplates, imageSource, placeText, type AppCategory, type TemplateId } from '../../../lib/appTemplates';
  import AppMark from './AppMark.svelte';
  import { fmt, t } from '../../../lib/i18n';
  import { testedText } from '../../../lib/appTested';
  import type { Fetched, NewAppChoices, Stick, VerifiedApps } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';
  import Badge from '../../Badge.svelte';
  import AdminField from '../../AdminField.svelte';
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
    address: (port: number, template?: string) => string;
    /** The radio sticks plugged in, for Home Assistant. */
    findSticks?: () => Promise<Fetched<Stick[]>>;
    onadd: (template: TemplateId, port: number, account?: NewAppChoices) => void;
    /** Offered as the last choice; goes on with the wizard of an own container. */
    onown?: () => void;
    onclose: () => void;
  }
  let { id, choices, port, place, busy, verified, address, findSticks, onadd, onown, onclose }: Props = $props();

  const steps = [t.appsStepChoose, t.appsStepSetup, t.appsStepReview];
  let step = $state(0);
  // svelte-ignore state_referenced_locally
  let picked = $state<TemplateId>(choices[0] ?? 'excalidraw');
  // svelte-ignore state_referenced_locally
  let typedPort = $state<number | null>(port);
  // Safebucket, PhotoPrism, Paperless-ngx and LibreChat make their first account while they are set up.
  let email = $state('');
  let password = $state('');
  let user = $state('');
  // Set by a try to go on: from then on a missing or wrong field says so.
  let asked = $state(false);
  let heading: HTMLElement | undefined = $state();

  // Home Assistant may get one radio stick. It is optional, so none is chosen
  // until the person picks one.
  let sticks = $state<Stick[] | null>(null);
  let stick = $state('');
  let searching = $state(false);
  async function lookForSticks(): Promise<void> {
    if (!findSticks || searching) return;
    searching = true;
    const r = await findSticks();
    searching = false;
    sticks = r.ok ? r.value : null;
    if (!sticks?.some((s) => s.id === stick)) stick = '';
  }

  // The store of the first step: every app by name, those already there marked.
  let search = $state('');
  let category = $state<AppCategory | ''>('');
  const all = (Object.keys(appTemplates) as TemplateId[]).toSorted((a, b) => appTemplate(a).name.localeCompare(appTemplate(b).name));
  const found = $derived(
    all.filter((c) => (category === '' || appTemplate(c).category === category) && `${appTemplate(c).name} ${t[appTemplate(c).text]}`.toLowerCase().includes(search.trim().toLowerCase())),
  );

  function pick(c: TemplateId): void {
    picked = c;
    stick = '';
    asked = false;
    if (c === 'home-assistant') void lookForSticks();
    void go(1);
  }

  const chosen = $derived(picked);
  const app = $derived(appTemplate(chosen));
  const portValid = $derived(typedPort !== null && Number.isInteger(typedPort) && typedPort >= 8080 && typedPort <= 8099);
  // Safebucket needs an e-mail address, PhotoPrism and Paperless-ngx a user
  // name, and LibreChat and AFFiNE both for their first account.
  const ownName = $derived(chosen === 'photoprism' || chosen === 'paperless-ngx' || chosen === 'librechat' || chosen === 'affine');
  // AFFiNE takes 32 characters at most.
  const passwordMax = $derived(chosen === 'affine' ? 32 : 72);
  const account = $derived<NewAppChoices | undefined>(
    chosen === 'safebucket'
      ? { email: email.trim(), password }
      : chosen === 'librechat' || chosen === 'affine'
        ? { user: user.trim(), email: email.trim(), password }
        : ownName
          ? { user: user.trim(), password }
          : undefined,
  );
  const emailValid = $derived(account?.email === undefined || /^[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,185}$/.test(account.email));
  const userValid = $derived(account?.user === undefined || /^[a-z][a-z0-9._-]{0,31}$/.test(account.user));
  const passwordValid = $derived(!account || (/^[!-~]{12,}$/.test(account.password ?? '') && (account.password ?? '').length <= passwordMax));
  const accountValid = $derived(emailValid && userValid && passwordValid);
  const stickName = $derived(sticks?.find((s) => s.id === stick)?.name);
  const extra = $derived<NewAppChoices | undefined>(chosen === 'home-assistant' && stick ? { stick } : account);
  const ready = $derived(step === 0 || portValid);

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
    { label: t.appsAddress, value: address(typedPort ?? port, chosen), mono: true },
    ...(app.ports ? [{ label: t.appsMorePorts, value: app.ports.join(', '), mono: true }] : []),
    ...(account?.user !== undefined ? [{ label: t.usernameLabel, value: account.user, testid: 'apps-user' }] : []),
    ...(account?.email !== undefined ? [{ label: t.appsEmail, value: account.email }] : []),
    ...where,
    ...(chosen === 'home-assistant' ? [{ label: t.appsStick, value: stickName ?? t.appsStickNone, testid: 'apps-stick-chosen' }] : []),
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

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || !ready) return;
    if (step === 0) return;
    if (step === 1 && !accountValid) asked = true;
    else if (step < 2) void go(step + 1);
    else if ((await auth?.confirm()) !== false) onadd(chosen, typedPort!, extra);
  }
  let auth = $state<ReturnType<typeof AdminField>>();
</script>

<Dialog {id} title={t.appsAdd} {busy} {onclose} wide={step === 0} medium={step > 0}>
  <WizardSteps {steps} {step} />
  <form novalidate autocomplete="off" onsubmit={(e) => void submit(e)}>
    <div class="page">
      <h3 class="visually-hidden" tabindex="-1" bind:this={heading}>{steps[step]}</h3>
      {#if step === 0}
        <div class="find">
          <input type="search" bind:value={search} placeholder={t.appsStoreSearch} aria-label={t.appsStoreSearch} data-testid="apps-search" />
          <span class="choose">
            <select bind:value={category} aria-label={t.appsStoreCategory} data-testid="apps-category">
              <option value="">{t.appsStoreAll}</option>
              {#each Object.entries(appCategories) as [key, label] (key)}<option value={key}>{t[label]}</option>{/each}
            </select>
          </span>
        </div>
        <ul class="store">
          {#each found as c (c)}
            <li>
              <button type="button" class="tile" disabled={!choices.includes(c)} onclick={() => pick(c)} data-testid="apps-pick-{c}">
                <AppMark template={c} name={appTemplate(c).name} large />
                <span class="words">
                  <span class="name">{appTemplate(c).name}</span>
                  <span class="help short">{t[appTemplate(c).text]}</span>
                  <span class="marks">
                    {#if !choices.includes(c)}<Badge tone="neutral">{t.appsStoreAdded}</Badge>{/if}
                    {#if verified?.apps[c]}<Badge tone="success">{t.appsVerified}</Badge>{/if}
                  </span>
                </span>
              </button>
            </li>
          {/each}
          {#if onown}
            <li>
              <button type="button" class="tile" onclick={onown} data-testid="apps-pick-own">
                <AppMark name="+" large />
                <span class="words">
                  <span class="name">{t.ownTitle}</span>
                  <span class="help">{t.ownAbout}</span>
                </span>
              </button>
            </li>
          {/if}
        </ul>
        {#if found.length === 0}<p class="help">{t.appsNoMatch}</p>{/if}
      {:else if step === 1}
        <div class="about" data-testid="apps-about">
          <AppMark template={chosen} name={app.name} large />
          <div>
            <p class="name">{app.name}</p>
            <p>{t[app.text]}</p>
            {#if verified}
              <p class="help" data-testid="apps-tested">{#if verified.apps[chosen]}<Badge tone="success">{t.appsVerified}</Badge>{/if} {testedText(verified, chosen)}</p>
            {/if}
          </div>
        </div>
        <label class="field">
          <span>{t.appsPort}</span>
          <span class="help" id="{id}-port-help">{t.appsPortRule}</span>
          <input type="number" min="8080" max="8099" bind:value={typedPort} aria-invalid={portValid ? undefined : 'true'} aria-describedby="{id}-port-help" data-testid="apps-port" />
        </label>
        {#if account}
          {#if account.user !== undefined}
            <FormField id="apps-user" label={t.usernameLabel} help={t.appsUserRule} error={asked && !userValid ? t.appsUserMissing : null} autocomplete="off" bind:value={user} />
          {/if}
          {#if account.email !== undefined}
            <FormField id="apps-email" label={t.appsEmail} help={t.appsEmailHelp} error={asked && !emailValid ? t.appsEmailMissing : null} autocomplete="off" bind:value={email} />
          {/if}
          <FormField id="apps-password" type="password" label={t.appsPassword} help={ownName ? t.appsFirstPassword : t.appsPasswordRule} error={asked && !passwordValid ? (passwordMax < 72 ? t.appsPasswordShortRange : t.appsPasswordMissing) : null} autocomplete="new-password" bind:value={password} />
        {/if}
        {#if chosen === 'home-assistant'}
          <label class="field">
            <span>{t.appsStick}</span>
            <span class="help" id="{id}-stick-help">{sticks?.length === 0 ? t.appsStickFound0 : t.appsStickHelp}</span>
            <span class="stick">
              <select bind:value={stick} aria-describedby="{id}-stick-help" data-testid="apps-stick">
                <option value="">{t.appsStickNone}</option>
                {#each sticks ?? [] as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
              </select>
              <button type="button" disabled={searching} onclick={() => void lookForSticks()} data-testid="apps-stick-search">{t.appsStickSearch}</button>
            </span>
          </label>
        {/if}
        <KeyValueList lined items={where} />
        {#if app.data}<p class="help">{t.appsPlaceWhere}</p>{/if}
        {#if chosen === 'vaultwarden'}<p class="help" data-testid="apps-vaultwarden">{t.appsVaultwardenNote}</p>{/if}
      {:else}
        <div data-testid="apps-review">
          <KeyValueList lined items={setup} />
          <h4 class="overline">{t.appsImageHeading}</h4>
          <KeyValueList lined items={images} />
          <p class="help pinned">{t.appsImagePinned}</p>
        </div>
        <p class="help">{chosen === 'safebucket' ? t.appsSafebucketAddress : t.appsOpenNetwork}</p>
        {#if chosen === 'home-assistant' && stick}<p class="help" data-testid="apps-stick-note">{t.appsStickUse}</p>{/if}
        <AdminField bind:this={auth} />
      {/if}
    </div>
    <div class="buttons">
      <button type="button" disabled={busy} onclick={onclose}>{t.plgCancel}</button>
      <span class="gap"></span>
      {#if step > 0}<button type="button" disabled={busy} onclick={() => void go(step - 1)} data-testid="apps-back">{t.appsBack}</button>{/if}
      {#if step > 0}
        <button type="submit" class="primary" disabled={busy || !ready} data-testid={step === 2 ? 'apps-add-confirm' : 'apps-next'}>{step === 2 ? t.appsAddConfirm : t.appsNext}</button>
      {/if}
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

  .stick {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .stick select {
    flex: 1 1 14rem;
    min-width: 0;
  }

  .about {
    display: flex;
    align-items: start;
    gap: var(--space-3);
    padding: var(--space-4);
    background: var(--color-surface-muted);
    border-radius: var(--radius-md);
  }

  .find {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .find input {
    flex: 1 1 14rem;
    border-radius: var(--radius-full);
    padding-inline: var(--space-4);
  }

  .choose {
    position: relative;
    display: grid;
  }

  .choose select {
    min-width: 13rem;
    appearance: none;
    cursor: pointer;
    border-radius: var(--radius-full);
    padding-inline: var(--space-4) var(--space-7);
  }

  /* The arrow of the list, drawn inside the round field. */
  .choose::after {
    position: absolute;
    top: 50%;
    right: var(--space-4);
    width: 0.45rem;
    height: 0.45rem;
    border-right: 2px solid var(--color-text-secondary);
    border-bottom: 2px solid var(--color-text-secondary);
    content: '';
    pointer-events: none;
    translate: 0 -70%;
    rotate: 45deg;
  }

  /* Two lines in the tile; the whole sentence stands in the next step. */
  .short {
    display: -webkit-box;
    overflow: hidden;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
  }

  .store {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 17rem), 1fr));
    align-content: start;
    gap: var(--space-3);
    height: min(28rem, 55vh);
    margin: 0;
    padding: 2px;
    overflow-y: auto;
    list-style: none;
  }

  .store li {
    display: grid;
  }

  .tile {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
    padding: var(--space-3);
    text-align: start;
    background: var(--color-surface);
    border-radius: var(--radius-lg);
  }

  .words {
    display: grid;
    gap: var(--space-1);
    min-width: 0;
  }

  .marks {
    display: flex;
    gap: var(--space-1);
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
