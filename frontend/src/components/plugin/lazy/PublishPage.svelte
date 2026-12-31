<script lang="ts">
  import { onDestroy, untrack } from 'svelte';
  import ActionRow from '../../ActionRow.svelte';
  import AdminField from '../../AdminField.svelte';
  import Card from '../../Card.svelte';
  import CopyButton from '../../CopyButton.svelte';
  import Dialog from '../../Dialog.svelte';
  import Icon from '../../Icon.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import Notice from '../../Notice.svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { appTemplates, knownTemplate } from '../../../lib/appTemplates';
  import { fmt, has, t } from '../../../lib/i18n';
  import { fetchContainers, type ContainerList, type PluginEntry } from '../../../lib/plugins.svelte';
  import { qrPath } from '../../../lib/qr';
  import {
    classOfApp,
    fetchPublish,
    ownContainerPrefix,
    provisioningSecret,
    publishBaseForm,
    publishClassOf,
    publishErrorText,
    publishMinPassword,
    publishSubForm,
    publishUserForm,
    sendPublish,
    type PublishAction,
    type PublishAnswer,
    type PublishApp,
    type PublishClass,
    type PublishFields,
    type PublishSent,
  } from '../../../lib/publish';

  // The page "Veröffentlichen" (ADR 0030 V8, PUB2): the core's own compiled
  // page of the publish plugin, like the page Apps of the containers plugin
  // (D-C141). It reads the state when the page is opened and after every
  // operation, never in the background; a followed operation is polled over
  // the same GET route until it ends. The page never claims that a name is
  // reachable from outside (contract section 8, point 11): the state of an
  // app says only whether the worker sees its container.
  interface Props {
    plugin: PluginEntry;
    /** Counts changes of the plugin's software; each one reads the state again. */
    generation?: number;
    pollMs?: number;
  }
  let { plugin, generation = 0, pollMs = 1500 }: Props = $props();

  let answer = $state<PublishAnswer | null>(null);
  let loadError = $state<string | null>(null);
  let busy = $state(false);
  // The refusal of the last action, or of a followed operation that ended badly.
  let error = $state<string | null>(null);
  let errorOperation = $state('');
  // The operations this page has seen to their end, and the one whose failure was closed.
  let followed = $state('');
  let dismissed = $state('');
  // An operation this page has sent and whose first poll is still out.
  let pending = $state('');
  let containers = $state<ContainerList | null>(null);
  let alive = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => {
    alive = false;
    clearTimeout(timer);
  });

  // The open dialogs; one at a time, as on the page Apps.
  let adding = $state(false);
  let changing = $state<PublishApp | null>(null);
  let removing = $state<PublishApp | null>(null);
  let offAsked = $state(false);
  // The dialog of the second factor: switch on, switch off, set up again while
  // a confirmation is pending, discard a pending confirmation.
  let secondAsked = $state<'on' | 'off' | 'again' | 'discard' | null>(null);
  // The one-time provisioning URI; null when no confirmation is asked.
  let confirming = $state<string | null>(null);
  let confirmError = $state<string | null>(null);
  // The followed operation the confirmation dialog waits for.
  let confirmOperation = $state('');
  let auth = $state<ReturnType<typeof AdminField>>();

  // The setup form.
  let base = $state('');
  let user = $state('');
  let password = $state('');
  let second = $state(false);
  // The dialog of "App veröffentlichen".
  let addApp = $state('');
  let addSub = $state('');
  let addLogin = $state<'app' | 'extra'>('extra');
  let addConfirmed = $state(false);
  // The dialog of "Anmeldung ändern".
  let changeLogin = $state<'app' | 'extra'>('app');
  // The dialogs of the second factor.
  let secondPassword = $state('');
  let confirmPassword = $state('');
  let confirmCode = $state('');

  const pub = $derived(answer?.state ?? null);
  const work = $derived(answer?.work ?? null);
  const classes = $derived(pub?.classes);
  // A followed operation runs: the page polls until it ends.
  const working = $derived(pending !== '' || (work !== null && !work.done && work.operation !== followed && work.operation !== dismissed));
  // An update of the proxy or the login is pending (V11): running, but not pinned.
  const updateDue = $derived(pub !== null && !pub.off && ((pub.proxy.running && !pub.proxy.pinned) || (pub.login.running && !pub.login.pinned)));
  const published = $derived(new Set((pub?.apps ?? []).map((a) => a.app)));

  // The name of an app id: the list name, the name of an own container without
  // its prefix, or the id itself.
  function appLabel(id: string): string {
    const known = knownTemplate(id);
    if (known) return appTemplates[known].name;
    return id.startsWith(ownContainerPrefix) ? id.slice(ownContainerPrefix.length) : id;
  }

  interface Offer {
    id: string;
    name: string;
    cls: PublishClass;
  }
  // The apps the dialog offers: running, not already published, not class "never".
  const offers = $derived.by((): Offer[] => {
    const out: Offer[] = [];
    for (const e of containers?.engines ?? []) {
      for (const r of e.rows) {
        if (r.state !== 'running') continue;
        // A list app by its template, an own container by its name (V7).
        const id = r.template ?? (r.own ? r.name : '');
        if (!id || published.has(id)) continue;
        const cls = publishClassOf(id, classes);
        if (cls === 'never') continue;
        const known = knownTemplate(r.template);
        out.push({ id, name: known ? appTemplates[known].name : (r.own ?? r.name), cls });
      }
    }
    return out;
  });
  const addClass = $derived(offers.find((o) => o.id === addApp)?.cls ?? null);
  // A forced class takes the extra login; the effect also resets a switched choice.
  $effect(() => {
    if (addClass === 'forced') addLogin = 'extra';
  });
  const addressPreview = $derived(addSub.trim() !== '' && pub?.base ? `${addSub.trim()}.${pub.base}` : '');
  const addValid = $derived(
    addApp !== '' &&
      publishSubForm.test(addSub.trim()) &&
      addSub.trim() !== 'auth' &&
      (addClass === 'forced' || addLogin === 'app' || addLogin === 'extra') &&
      (addClass !== 'own' && addClass !== 'own-open' ? true : addConfirmed),
  );
  const setupValid = $derived(publishBaseForm.test(base.trim()) && publishUserForm.test(user.trim()) && password.length >= publishMinPassword);

  function schedule(operation: string): void {
    clearTimeout(timer);
    timer = setTimeout(() => void ask(operation), pollMs);
  }

  /** A followed operation was accepted: what failed before is over, the poll starts. */
  function follow(operation: string): void {
    error = null;
    errorOperation = '';
    pending = operation;
    schedule(operation);
  }

  function failed(operation: string, code: string): void {
    followed = operation;
    if (operation === confirmOperation) {
      // The confirmation dialog keeps its form and says what was wrong.
      confirmOperation = '';
      confirmError = publishErrorText(code);
      return;
    }
    errorOperation = operation;
    error = publishErrorText(code);
  }

  // One GET answers the state and the work; the one-time URI comes only on the
  // explicit ask (provisioning=1), which askProvisioning makes.
  function adopt(a: PublishAnswer): void {
    answer = a;
    // The state read failed: the answer carries the code instead of the state.
    loadError = a.code && !a.state ? a.code : null;
    if (a.provisioning) {
      confirming = a.provisioning;
      confirmError = null;
    }
    const w = a.work;
    if (!w || w.operation === followed || w.operation === dismissed) return;
    if (!w.done) schedule(w.operation);
    else if (w.result && w.result !== 'success') failed(w.operation, w.result);
    else followed = w.operation;
  }

  async function readContainers(): Promise<void> {
    const r = await fetchContainers('containers');
    if (alive && r.ok) containers = r.value;
  }

  async function load(): Promise<void> {
    const r = await fetchPublish();
    if (!alive) return;
    if (!r.ok) {
      loadError = r.code;
      return;
    }
    adopt(r.value);
    // A second factor that waits for its code: the URI is kept until it is
    // confirmed, discarded or replaced, so the explicit ask can recover it.
    if (r.value.state?.pending) await askProvisioning();
    await readContainers();
  }

  /** The explicit ask for the one-time URI (provisioning=1); the plain read never carries it. */
  async function askProvisioning(): Promise<void> {
    const r = await fetchPublish(fetch, true);
    if (!alive || !r.ok) return;
    adopt(r.value);
  }

  async function ask(operation: string): Promise<void> {
    const r = await fetchPublish();
    if (!alive) return;
    if (!r.ok) {
      // The service or the broker may be gone for a moment; the operation runs on.
      if (['network', 'unavailable', 'rate_limited'].includes(r.code)) return schedule(operation);
      failed(operation, r.code);
      return;
    }
    answer = r.value;
    if (pending === operation) pending = '';
    loadError = r.value.code && !r.value.state ? r.value.code : null;
    const w = r.value.work;
    if (w && w.operation === operation && !w.done) return schedule(operation);
    followed = operation;
    if (operation === confirmOperation) {
      // The confirmation is over: the dialog closes on success and stays on a refusal.
      confirmOperation = '';
      if (!w || !w.result || w.result === 'success') confirming = null;
      else confirmError = publishErrorText(w.result);
    } else if (w && w.operation === operation && w.result && w.result !== 'success') {
      errorOperation = operation;
      error = publishErrorText(w.result);
    }
    // A setup, switch-on or second factor that ended successfully and waits for
    // its code: ask for the one-time URI explicitly.
    if (w && w.operation === operation && w.result === 'success' && r.value.state?.pending && (w.action === 'setup' || w.action === 'second' || w.action === 'on')) {
      await askProvisioning();
    }
    await readContainers();
  }

  $effect(() => {
    void generation;
    untrack(() => void load());
  });

  // One POST per action, in the administration mode; a closed mode opens the
  // dialog once and the action is sent again (withAdmin).
  async function send(action: PublishAction, fields: PublishFields = {}): Promise<PublishSent | null> {
    busy = true;
    const r = await withAdmin(
      () => sendPublish(action, fields),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null || !alive) return null;
    if (r.ok && r.accepted) follow(r.operation);
    else if (r.ok) await load();
    return r;
  }

  async function setup(): Promise<void> {
    const r = await send('setup', { base: base.trim(), user: user.trim(), password, second });
    // Password fields are cleared after every submit (docs/UI.md).
    password = '';
    if (r && !r.ok) error = publishErrorText(r.code);
  }

  function openAdd(): void {
    addApp = offers[0]?.id ?? '';
    addSub = '';
    addLogin = 'extra';
    addConfirmed = false;
    adding = true;
  }

  async function add(): Promise<void> {
    const r = await send('add', { app: addApp, sub: addSub.trim(), login: addLogin });
    if (r === null) return;
    adding = false;
    if (!r.ok) error = publishErrorText(r.code);
  }

  function openChange(a: PublishApp): void {
    changing = a;
    changeLogin = a.login === 'app' ? 'app' : 'extra';
  }

  async function change(): Promise<void> {
    if (!changing) return;
    const r = await send('change', { app: changing.app, login: changeLogin });
    if (r === null) return;
    changing = null;
    if (!r.ok) error = publishErrorText(r.code);
  }

  async function remove(): Promise<void> {
    if (!removing) return;
    const r = await send('remove', { app: removing.app });
    if (r === null) return;
    removing = null;
    if (!r.ok) error = publishErrorText(r.code);
  }

  async function off(): Promise<void> {
    const r = await send('off');
    if (r === null) return;
    offAsked = false;
    if (!r.ok) error = publishErrorText(r.code);
  }

  async function on(): Promise<void> {
    const r = await send('on');
    if (r && !r.ok) error = publishErrorText(r.code);
  }

  async function unlock(): Promise<void> {
    const r = await send('unlock');
    if (r && !r.ok) error = publishErrorText(r.code);
  }

  async function update(): Promise<void> {
    const r = await send('update');
    if (r && !r.ok) error = publishErrorText(r.code);
  }

  async function switchSecond(): Promise<void> {
    if (!secondAsked) return;
    // 'on' and 'again' set the factor (a pending confirmation gets a new URI),
    // 'off' and 'discard' clear it (a pending secret is removed).
    const on = secondAsked === 'on' || secondAsked === 'again';
    const r = await send('second', { password: secondPassword, second: on });
    secondPassword = '';
    if (r === null) return;
    secondAsked = null;
    if (!r.ok) error = publishErrorText(r.code);
  }

  async function secondConfirm(): Promise<void> {
    const r = await send('secondconfirm', { password: confirmPassword, code: confirmCode.trim() });
    confirmPassword = '';
    confirmCode = '';
    if (r === null) return;
    if (!r.ok) {
      confirmError = publishErrorText(r.code);
      return;
    }
    if (r.accepted) confirmOperation = r.operation;
    else confirming = null;
  }

  function closeError(): void {
    dismissed = errorOperation;
    error = null;
    errorOperation = '';
  }

  const componentItems = $derived.by(() => {
    if (!pub) return [];
    const item = (label: string, c: { running: boolean; pinned: boolean }, testid: string) => ({
      label,
      value: c.running ? t.pubCompRunning : t.pubCompStopped,
      note: c.running && !c.pinned ? t.pubCardUpdate : null,
      testid,
    });
    return [item(t.pubProxyLabel, pub.proxy, 'pub-proxy'), item(t.pubLoginProgramLabel, pub.login, 'pub-login')];
  });

  // The QR code and the key alone of the one-time URI (as the card "Anmeldung" does).
  const qr = $derived(confirming !== null ? qrPath(confirming) : null);
  const secret = $derived(confirming !== null ? provisioningSecret(confirming) : null);
  // Fail-closed (V11): a reload that failed while a name was removed stops the
  // proxy; the page says so and offers the way back.
  const halted = $derived(pub !== null && pub.setup && !pub.off && !pub.proxy.running);
</script>

{#if loadError}
  <Notice tone="critical" role="alert" data-testid="pub-load-error">
    <p>{t.pubLoadError}</p>
    {#if has('publishErr.' + loadError)}<p>{publishErrorText(loadError)}</p>{/if}
    <button type="button" onclick={() => void load()} data-testid="pub-retry">{t.dashboardRetry}</button>
  </Notice>
{/if}

{#if !pub}
  {#if !loadError}
    <p role="status" data-testid="pub-reading">{t.pubReading}</p>
  {/if}
{:else if working}
  <div role="status" data-testid="pub-progress">
    <p>{t.pubWorking}</p>
    <progress aria-label={t.pubWorking}></progress>
    <p class="secondary">{t.pubWorkingHint}</p>
  </div>
{:else if !pub.setup}
  <Card id="pub-setup" title={t.pubSetupHeading}>
    <p>{t.pubIntro}</p>
    <h3>{t.pubPortsTitle}</h3>
    <p>{t.pubPortsText}</p>
    <p class="secondary">{t.pubBaseNote}</p>
    <form
      data-testid="pub-setup-form"
      onsubmit={(e) => {
        e.preventDefault();
        void (async () => {
          if ((await auth?.confirm()) === false) return;
          await setup();
        })();
      }}
    >
      <div class="field">
        <label for="pub-base">{t.pubBaseLabel}</label>
        <input id="pub-base" bind:value={base} aria-describedby="pub-base-hint" autocomplete="off" autocapitalize="off" spellcheck="false" data-testid="pub-base" />
        <p class="secondary" id="pub-base-hint">{t.pubBaseHint}</p>
      </div>
      <div class="field">
        <label for="pub-user">{t.pubUserLabel}</label>
        <input id="pub-user" bind:value={user} aria-describedby="pub-user-hint" autocomplete="off" autocapitalize="off" spellcheck="false" data-testid="pub-user" />
        <p class="secondary" id="pub-user-hint">{t.pubUserHint}</p>
      </div>
      <div class="field">
        <label for="pub-password">{t.pubPasswordLabel}</label>
        <input id="pub-password" type="password" bind:value={password} aria-describedby="pub-password-hint" autocomplete="new-password" data-testid="pub-password" />
        <p class="secondary" id="pub-password-hint">{t.pubPasswordHint}</p>
      </div>
      <label class="choice">
        <input type="checkbox" bind:checked={second} data-testid="pub-second" />
        <span>{t.pubSecondLabel}</span>
      </label>
      <p class="secondary">{t.pubSecondHint}</p>
      <AdminField bind:this={auth} />
      <div class="buttons">
        <button type="submit" class="primary" disabled={busy || !setupValid} data-testid="pub-setup-submit">{t.pubSetupSubmit}</button>
      </div>
    </form>
  </Card>
{:else}
  {#if error}
    <Notice tone="critical" role="alert" data-testid="pub-error">
      <div class="failure">
        <p>{error}</p>
        <button type="button" class="close" aria-label={t.setDismiss} title={t.setDismiss} onclick={closeError} data-testid="pub-error-close"><Icon name="close" /></button>
      </div>
    </Notice>
  {/if}

  {#if pub.off}
    <Notice tone="warning" data-testid="pub-off-note">
      <p>{t.pubOffState}</p>
      <p>{t.pubOffHow}</p>
    </Notice>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={() => void on()} data-testid="pub-on">{t.pubOnButton}</button>
    </div>
  {:else if halted}
    <!-- Fail-closed (V11): a reload that failed while a name was removed stops
         the proxy. Say so and offer the way back. -->
    <Notice tone="warning" data-testid="pub-halted">
      <p>{t.pubHalted}</p>
      <p>{t.pubOffHow}</p>
    </Notice>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={() => void on()} data-testid="pub-on">{t.pubOnButton}</button>
    </div>
  {/if}

  <Card id="pub-apps" title={t.pubAppsHeading}>
    {#if pub.apps.length === 0}
      <p class="secondary">{t.pubNoApps}</p>
    {:else}
      <table>
        <thead>
          <tr>
            <th scope="col">{t.pubColApp}</th>
            <th scope="col">{t.pubColAddress}</th>
            <th scope="col">{t.pubColLogin}</th>
            <th scope="col">{t.pubColState}</th>
            {#if !pub.off}<th scope="col">{t.pubColActions}</th>{/if}
          </tr>
        </thead>
        <tbody>
          {#each pub.apps as a (a.app)}
            <tr data-testid="pub-row">
              <th scope="row">{appLabel(a.app)}</th>
              <td class="address">
                <span class="label">{t.pubColAddress}</span>
                <code>{a.sub}.{pub.base}</code>
                <CopyButton value="{a.sub}.{pub.base}" testid="pub-copy-{a.sub}" />
              </td>
              <td><span class="label">{t.pubColLogin}</span>{a.login === 'extra' ? t.pubLoginExtra : t.pubLoginApp}</td>
              <td><span class="label">{t.pubColState}</span>{a.up ? t.pubStateUp : t.pubStateDown}</td>
              {#if !pub.off}
                <td class="row-buttons">
                  <span class="label">{t.pubColActions}</span>
                  {#if classOfApp(a, classes) !== 'forced'}
                    <button type="button" disabled={busy} onclick={() => openChange(a)} data-testid="pub-change-{a.sub}">{t.pubChangeLoginButton}</button>
                  {/if}
                  <button type="button" disabled={busy} onclick={() => (removing = a)} data-testid="pub-remove-{a.sub}">{t.pubRemoveButton}</button>
                </td>
              {/if}
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
    {#if !pub.off}
      <div class="buttons">
        <button type="button" class="primary" disabled={busy || offers.length === 0} onclick={openAdd} data-testid="pub-add">{t.pubAddButton}</button>
      </div>
      {#if offers.length === 0}<p class="secondary" data-testid="pub-no-choice">{t.pubNoChoice}</p>{/if}
    {/if}
  </Card>

  <Card id="pub-components" title={t.pubComponentsHeading}>
    <KeyValueList items={componentItems} lined />
    {#if updateDue}
      <Notice tone="warning" data-testid="pub-update-note"><p>{t.pubUpdateNote}</p></Notice>
      <div class="buttons">
        <button type="button" disabled={busy} onclick={() => void update()} data-testid="pub-update">{t.pubUpdateButton}</button>
      </div>
    {/if}
    {#if !pub.off}
      <ActionRow title={t.pubLoginProgramLabel} text={t.pubUnlockText}>
        <button type="button" disabled={busy} onclick={() => void unlock()} data-testid="pub-unlock">{t.pubUnlockButton}</button>
      </ActionRow>
    {/if}
  </Card>

  <Card id="pub-second" title={t.pubSecondHeading}>
    <p data-testid="pub-second-state">{pub.pending ? t.pubSecondPending : pub.second ? t.pubSecondOn : t.pubSecondOff}</p>
    {#if pub.pending}<p class="secondary">{t.pubPendingNote}</p>{/if}
    {#if !pub.off}
      <div class="buttons">
        {#if pub.pending}
          <!-- A confirmation is pending: set up again for a new URI, or discard it. -->
          <button type="button" disabled={busy} onclick={() => (secondAsked = 'again')} data-testid="pub-second-again">{t.pubSecondAgainButton}</button>
          <button type="button" disabled={busy} onclick={() => (secondAsked = 'discard')} data-testid="pub-second-discard">{t.pubSecondDiscardButton}</button>
        {:else if pub.second}
          <button type="button" disabled={busy} onclick={() => (secondAsked = 'off')} data-testid="pub-second-off">{t.pubSecondOffButton}</button>
        {:else}
          <button type="button" disabled={busy} onclick={() => (secondAsked = 'on')} data-testid="pub-second-on">{t.pubSecondOnButton}</button>
        {/if}
      </div>
    {/if}
  </Card>

  {#if !pub.off}
    <div class="buttons">
      <button type="button" class="danger" disabled={busy} onclick={() => (offAsked = true)} data-testid="pub-off">{t.pubOffButton}</button>
    </div>
  {/if}
{/if}

{#if adding}
  <Dialog id="pub-add-{plugin.id}" title={t.pubAddTitle} {busy} onclose={() => (adding = false)}>
    <div class="field">
      <label for="pub-add-app">{t.pubAddAppLabel}</label>
      <select id="pub-add-app" bind:value={addApp} data-testid="pub-add-app">
        {#each offers as o (o.id)}<option value={o.id}>{o.name}</option>{/each}
      </select>
    </div>
    {#if addClass === 'own' || addClass === 'own-open'}
      <p class="secondary">{addClass === 'own-open' ? t.pubClassOwnOpenNote : t.pubClassOwnNote}</p>
      <label class="choice">
        <input type="checkbox" bind:checked={addConfirmed} data-testid="pub-add-confirmed" />
        <span>{t.pubClassOwnConfirm}</span>
      </label>
    {:else if addClass === 'forced'}
      <p class="secondary">{t.pubClassForcedNote}</p>
    {/if}
    <div class="field">
      <label for="pub-add-sub">{t.pubSubLabel}</label>
      <input id="pub-add-sub" bind:value={addSub} aria-describedby="pub-add-sub-hint" autocomplete="off" autocapitalize="off" spellcheck="false" data-testid="pub-add-sub" />
      <p class="secondary" id="pub-add-sub-hint">{t.pubSubHint}</p>
    </div>
    {#if addressPreview}<p class="secondary" data-testid="pub-add-address">{fmt('pubAddressPreview', { address: addressPreview })}</p>{/if}
    {#if addClass !== 'forced'}
      <div class="field">
        <label for="pub-add-login">{t.pubAddLoginLabel}</label>
        <select id="pub-add-login" bind:value={addLogin} data-testid="pub-add-login">
          <option value="extra">{t.pubLoginExtra}</option>
          <option value="app">{t.pubLoginApp}</option>
        </select>
      </div>
      {#if addLogin === 'app' && (addClass === 'own' || addClass === 'own-open')}
        <p class="secondary" data-testid="pub-phone-hint">{t.pubPhoneHint}</p>
      {/if}
    {/if}
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy || !addValid} onclick={async () => (await auth?.confirm()) !== false && void add()} data-testid="pub-add-confirm">{t.pubAddSubmit}</button>
      <button type="button" disabled={busy} onclick={() => (adding = false)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if changing}
  <Dialog id="pub-change-{plugin.id}" title={t.pubChangeTitle} {busy} onclose={() => (changing = null)}>
    <p>{appLabel(changing.app)}</p>
    <p class="secondary">{changing.sub}.{pub?.base}</p>
    <div class="field">
      <label for="pub-change-login">{t.pubAddLoginLabel}</label>
      <select id="pub-change-login" bind:value={changeLogin} data-testid="pub-change-login">
        <option value="extra">{t.pubLoginExtra}</option>
        <option value="app">{t.pubLoginApp}</option>
      </select>
    </div>
    {#if changeLogin === 'app'}<p class="secondary">{t.pubPhoneHint}</p>{/if}
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void change()} data-testid="pub-change-confirm">{t.pubChangeSubmit}</button>
      <button type="button" disabled={busy} onclick={() => (changing = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if removing}
  <Dialog id="pub-remove-{plugin.id}" title={t.pubRemoveTitle} {busy} onclose={() => (removing = null)}>
    <p>{fmt('pubRemoveText', { address: `${removing.sub}.${pub?.base ?? ''}` })}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void remove()} data-testid="pub-remove-confirm">{t.pubRemoveButton}</button>
      <button type="button" disabled={busy} onclick={() => (removing = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if offAsked}
  <Dialog id="pub-off-{plugin.id}" title={t.pubOffConfirmTitle} {busy} onclose={() => (offAsked = false)}>
    <p>{t.pubOffConfirmText}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void off()} data-testid="pub-off-confirm">{t.pubOffButton}</button>
      <button type="button" disabled={busy} onclick={() => (offAsked = false)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if secondAsked}
  {@const again = secondAsked === 'again'}
  {@const discard = secondAsked === 'discard'}
  {@const title = again ? t.pubSecondAgainButton : discard ? t.pubSecondDiscardButton : secondAsked === 'on' ? t.pubSecondOnButton : t.pubSecondOffButton}
  <Dialog id="pub-second-{plugin.id}" title={title} {busy} onclose={() => (secondAsked = null)}>
    <p>{again ? t.pubSecondAgainText : discard ? t.pubSecondDiscardText : secondAsked === 'on' ? t.pubSecondOnText : t.pubSecondOffText}</p>
    <div class="field">
      <label for="pub-second-password">{t.pubPasswordLabel}</label>
      <input id="pub-second-password" type="password" bind:value={secondPassword} autocomplete="current-password" data-testid="pub-second-password" />
    </div>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy || secondPassword === ''} onclick={async () => (await auth?.confirm()) !== false && void switchSecond()} data-testid="pub-second-confirm">{title}</button>
      <button type="button" disabled={busy} onclick={() => (secondAsked = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if confirming !== null}
  <Dialog id="pub-confirm-{plugin.id}" title={t.pubProvisioningTitle} {busy} onclose={() => (confirming = null)}>
    <!-- As the card "Anmeldung" does (ADR 0024): a QR code, a link that opens
         the authenticator app, and the key alone as text. -->
    <p>{t.mfaScan}</p>
    {#if qr}
      <svg class="qr" viewBox={`0 0 ${qr.size} ${qr.size}`} role="img" aria-label={t.mfaQrLabel} data-testid="pub-qr">
        <rect width={qr.size} height={qr.size} fill="var(--color-qr-paper)" />
        <path d={qr.path} fill="var(--color-qr-ink)" />
      </svg>
    {/if}
    <p><a href={confirming} data-testid="pub-provisioning">{t.mfaOpenApp}</a></p>
    {#if secret}<p class="secondary">{t.mfaSecretLabel} <code data-testid="pub-secret">{secret}</code> <CopyButton value={secret} testid="pub-secret-copy" /></p>{/if}
    <form
      data-testid="pub-confirm-form"
      onsubmit={(e) => {
        e.preventDefault();
        void (async () => {
          if ((await auth?.confirm()) === false) return;
          await secondConfirm();
        })();
      }}
    >
      <div class="field">
        <label for="pub-confirm-password">{t.pubPasswordLabel}</label>
        <input id="pub-confirm-password" type="password" bind:value={confirmPassword} autocomplete="current-password" data-testid="pub-confirm-password" />
      </div>
      <div class="field">
        <label for="pub-confirm-code">{t.mfaCodeLabel}</label>
        <input id="pub-confirm-code" bind:value={confirmCode} inputmode="numeric" autocomplete="one-time-code" data-testid="pub-confirm-code" />
      </div>
      {#if confirmError}<p class="error" role="alert" data-testid="pub-confirm-error">{confirmError}</p>{/if}
      <AdminField bind:this={auth} />
      <div class="buttons">
        <button type="submit" class="primary" disabled={busy || confirmPassword === '' || confirmCode.trim() === ''} data-testid="pub-confirm-submit">{t.pubConfirmSubmit}</button>
        <button type="button" disabled={busy} onclick={() => (confirming = null)} data-testid="pub-confirm-cancel">{t.plgCancel}</button>
      </div>
    </form>
  </Dialog>
{/if}

<style>
  .field {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-1);
    margin-block: var(--space-2);
  }

  label {
    font-weight: var(--weight-medium);
  }

  input,
  select {
    min-height: 2.5rem;
    padding: var(--space-2) var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  .choice {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    margin-block: var(--space-2);
    font-weight: var(--weight-medium);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    margin-block: var(--space-2);
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
    margin: 0;
  }

  .error {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
    font-weight: var(--weight-medium);
  }

  .failure {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .failure p {
    margin: 0;
  }

  .close {
    flex: none;
    padding: var(--space-1);
    border: 0;
    background: none;
    box-shadow: none;
    color: inherit;
    font-size: var(--text-lg);
  }

  table {
    width: 100%;
    border-collapse: collapse;
  }

  th,
  td {
    padding: var(--space-2) var(--space-2) var(--space-2) 0;
    text-align: start;
    vertical-align: middle;
  }

  thead th {
    padding-top: 0;
    color: var(--color-text-secondary);
    font-size: var(--text-xs);
    font-weight: var(--weight-semibold);
    letter-spacing: 0.05em;
    text-transform: uppercase;
  }

  tbody tr + tr {
    border-top: 1px solid var(--color-border);
  }

  tbody th {
    font-weight: var(--weight-semibold);
  }

  .address {
    white-space: nowrap;
  }

  .address code {
    margin-inline-end: var(--space-2);
  }

  .row-buttons {
    white-space: nowrap;
  }

  .row-buttons button + button {
    margin-inline-start: var(--space-2);
  }

  /* The column names stand in the header on a wide window; a phone shows them
     above each value (the same pattern as AppsUsage). */
  .label {
    display: none;
  }

  .qr {
    width: min(14rem, 100%);
    height: auto;
    border-radius: var(--radius-lg);
  }

  h3 {
    margin-bottom: 0;
    font-size: var(--text-md);
  }

  /* Phone (D-C174): 44 CSS px and 1rem text, so that iOS does not zoom on focus. */
  @media (max-width: 39.999rem) {
    input,
    select {
      min-height: var(--target-touch);
      font-size: 1rem;
    }

    /* A phone: the app name above its values, each with its column name. */
    table,
    tbody {
      display: block;
    }

    thead {
      display: none;
    }

    tbody tr {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      gap: var(--space-1);
      padding: var(--space-2) 0;
    }

    th,
    td {
      padding: 0;
    }

    .label {
      display: block;
      color: var(--color-text-secondary);
      font-size: var(--text-xs);
    }

    .address {
      white-space: normal;
      overflow-wrap: anywhere;
    }

    .row-buttons {
      white-space: normal;
    }
  }
</style>
