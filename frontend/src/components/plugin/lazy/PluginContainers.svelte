<script lang="ts">
  import { onDestroy, type Snippet, untrack } from 'svelte';
  import ActionRow from '../../ActionRow.svelte';
  import Badge from '../../Badge.svelte';
  import Card from '../../Card.svelte';
  import Icon from '../../Icon.svelte';
  import Notice from '../../Notice.svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import AddApp from './AddApp.svelte';
  import AppMark from './AppMark.svelte';
  import AppPlace from './AppPlace.svelte';
  import ImagesCard from './ImagesCard.svelte';
  import AppLimits from './AppLimits.svelte';
  import AppDetails from './AppDetails.svelte';
  import AppSettings from './AppSettings.svelte';
  import AppsUsage from './AppsUsage.svelte';
  import OwnContainer from './OwnContainer.svelte';
  import RegistryCard from './RegistryCard.svelte';
  import { readDriveNames } from '../../../lib/driveNames.svelte';
  import { readSystemDrive } from '../../../lib/systemDrive.svelte';
  import { checkAppList, type AppListResult } from '../../../lib/appList';
  import { adminIsOpen } from '../../../lib/adminState.svelte';
  import { appName as called, appTemplate, appTemplates, knownTemplate, placeText, type TemplateId } from '../../../lib/appTemplates';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { formatDateTime } from '../../../lib/format';
  import { fmt, has, t } from '../../../lib/i18n';
  import { createOwn, fetchOwnSettings, type OwnPlan, type OwnSpec } from '../../../lib/ownContainer';
  import {
    chooseAppPlace,
    deployApp,
    fetchSticks,
    type NewAppChoices,
    fetchContainers,
    fetchPackageOperation,
    knownContainers,
    removeApp,
    fetchAppSettings,
    saveAppSettings,
    type AppSettingsChange,
    type AppSettingsView,
    pluginErrorKey,
    sendContainerStep,
    setAppLimits,
    updateApp, setAutoUpdate,
    useDocker,
    type AppLimits as Limits,
    type AppWork,
    type Container,
    type ContainerList,
    type ContainerStep,
    type PluginEntry,
    type UpdateStep,
  } from '../../../lib/plugins.svelte';

  // The page Apps: the core's own list of the engines' containers, and behind
  // the second tab the plugin's view with the engine (ADR 0019 C5). The list is
  // read when the page is opened and after a step, never in the background. Until
  // it is read, the page shows its cards with the list of the last visit.
  interface Props {
    plugin: PluginEntry;
    /** Counts changes of the engine's software; each one reads the list again. */
    generation?: number;
    settings?: Snippet;
    pollMs?: number;
  }
  let { plugin, generation = 0, settings, pollMs = 1500 }: Props = $props();
  let tab = $state<'apps' | 'settings'>('apps');
  let detailed = $state<{ engine: string; row: Container } | null>(null);
  let only = $state('');
  let filter = $state('');

  let list = $state<ContainerList | null>(untrack(() => knownContainers(plugin.id)));
  let asked = $state<{ engine: string; row: Container; step: ContainerStep } | null>(null);
  // The confirmation to use a Docker that was there before: the id of what was seen.
  let using = $state<string | null>(null);
  let busy = $state(false);
  let error = $state<string | null>(null);
  // The work that failed. Unlike an error of a step it stays, also when the page
  // is left, until it is closed.
  let failure = $state<{ operation: string; step: AppWork['step']; code: string; text: string } | null>(null);
  // The operation this page has followed to its end.
  let followed = '';
  let loadError = $state<string | null>(null);
  // The wizard of a new app, the running setup and the app to remove.
  let adding = $state<'app' | 'own' | null>(null);
  let phase = $state<string | null>(null);
  let removing = $state<Container | null>(null);
  // Deleting the data cannot be undone: it is off each time the dialog opens.
  let removeData = $state(false);
  let auth = $state<ReturnType<typeof AdminField>>();
  // The app to update.
  let updating = $state<Container | null>(null);
  // The step on the version before the last update that waits for a yes.
  let reverting = $state<{ row: Container; step: 'update_back' | 'update_forget'; size: string | null } | null>(null);
  // The settings of an app that were read, until the dialog closes.
  let setting = $state<{ row: Container; view: AppSettingsView } | null>(null);
  // The search for a newer image of an own container found none.
  let current = $state(false);
  // What runs is the work on an own container.
  let ownRun: 'create' | 'update' | null = null;
  let work: AppWork['step'] = 'deploy';
  // The choice of the place for app data is open; 'add' goes on with a new app.
  let changing = $state<false | 'change' | 'add'>(false);
  let placeError = $state<string | null>(null);
  let alive = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => {
    alive = false;
    clearTimeout(timer);
  });

  // Only where the place for app data is named.
  $effect(() => {
    if (tab === 'settings' || adding) {
      void readSystemDrive();
      void readDriveNames();
    }
  });

  // The search for a newer app list, on the settings tab.
  let searching = $state(false);
  let searched = $state<AppListResult | null>(null);
  // The check on opening runs once for this page.
  let looked = false;
  const searchedKeys = { current: 'appsListCurrent', missing: 'appsListMissing', refused: 'appsListRefused', later: 'appsListLater', unavailable: 'appsListUnavailable' } as const;
  // A check nobody asked for says nothing when it fails: the apps are not affected.
  async function search(asked = true): Promise<void> {
    searching = true;
    searched = null;
    const r = await checkAppList();
    if (!alive) return;
    searching = false;
    searched = asked || r === 'current' ? r : null;
    if (r === 'current') void load();
  }

  const listText = $derived.by(() => {
    const at = formatDateTime(list?.list_checked_at);
    const text = searched ? t[searchedKeys[searched]] : t.appsListHint;
    return at ? `${text} ${fmt('appsListChecked', { time: at })}` : text;
  });

  const engineName = (engine: string): string => (engine === 'docker' ? 'Docker' : 'Podman');
  // A code with no sentence of its own is named, so that it can be reported.
  const general = (code: string): string => (pluginErrorKey(code) === 'plgErrUnknown' ? `${t.plgErrUnknown} (${code})` : t[pluginErrorKey(code)]);
  const errorText = (code: string, engine = 'podman'): string => (has('hostErr.' + code) ? fmt('hostErr.' + code, { object: engineName(engine) }) : general(code));
  const stateText = (state: string): string => (state === 'running' ? t.cntRunning : state === 'exited' || state === 'stopped' || state === 'created' ? t.cntStopped : t.cntOther);
  const stepKeys = { start: 'cntStart', stop: 'cntStop', restart: 'cntRestart' } as const;
  const confirmKeys = { start: 'cntConfirmStart', stop: 'cntConfirmStop', restart: 'cntConfirmRestart' } as const;

  const stepsFor = (state: string): ContainerStep[] => (state === 'running' ? ['stop', 'restart'] : ['start']);

  // The engine does one thing at a time: a step waits for the list that is read.
  let reading: Promise<void> = Promise.resolve();
  function load(): Promise<void> {
    reading = readList();
    return reading;
  }
  async function change<T>(send: () => Promise<T>, refused: (x: T) => boolean): Promise<T | null> {
    await reading;
    return withAdmin(send, refused);
  }

  async function readList(): Promise<void> {
    const r = await fetchContainers(plugin.id);
    if (!alive) return;
    list = r.ok ? r.value : null;
    // Once a day, with the update notice on, Oarfish looks by itself.
    if (r.ok && r.value.list_check_due && !looked) {
      looked = true;
      void search(false);
    }
    // Apart from the error of a step: the next load that works takes it away.
    loadError = r.ok ? null : fmt('appsLoadError', { reason: errorText(r.code) });
    if (r.ok && r.value.work) pickUp(r.value.work);
  }

  // A work that was started before this page was opened, here or in another tab.
  function pickUp(w: AppWork): void {
    if (phase !== null || busy || w.operation === followed || w.operation === closedWork()) return;
    const known = knownTemplate(w.app);
    subject = known ? appTemplate(known).name : (w.own ?? t.appsApp);
    work = w.step;
    ownRun = w.step === 'create' ? 'create' : w.own && w.step === 'update' ? 'update' : null;
    if (w.result) {
      followed = w.operation;
      failed(w.operation, w.result);
    } else {
      phase = t.appsPhaseChecking;
      schedule(w.operation);
    }
  }

  function failed(operation: string, code: string): void {
    failure = { operation, step: work, code, text: ownRun === 'create' ? (code === 'app_setup_failed' ? t.ownEnded : ownError(code)) : work === 'settings_set' && (code === 'update_rolled_back' || code === 'update_failed') ? t[code === 'update_failed' ? 'appsSettingsBroken' : 'appsSettingsBack'] : deployError(code) };
  }

  const closedKey = 'oarfish.appWorkClosed';
  function closedWork(): string | null {
    try {
      return localStorage.getItem(closedKey);
    } catch {
      return null;
    }
  }
  function closeFailure(): void {
    try {
      if (failure) localStorage.setItem(closedKey, failure.operation);
    } catch {
      // Not kept: it is shown again on the next visit.
    }
    failure = null;
  }

  $effect(() => {
    void generation;
    untrack(() => void load());
  });

  const engines = $derived(list?.engines ?? []);
  // The first reading takes a moment; the cards do not wait for it.
  const waiting = $derived(list === null && loadError === null);
  const framed = $derived(waiting || engines.length > 0);
  const rows = $derived(engines.flatMap((e) => e.rows.map((row) => ({ engine: e.engine, row }))));
  const running = $derived(rows.filter((r) => r.row.state === 'running').length);
  const stopped = $derived(rows.filter((r) => stateText(r.row.state) === t.cntStopped).length);
  const shown = $derived(
    rows.filter((r) => (only === '' || r.engine === only) && `${called(r.row)} ${r.row.name} ${r.row.image}`.toLowerCase().includes(filter.trim().toLowerCase())),
  );

  // The app that is being set up, for the sentence of an error.
  let subject = $state('');
  const canAdd = $derived(engines.some((e) => e.engine === 'podman' && e.usable && !e.code));
  const missing = $derived((Object.keys(appTemplates) as TemplateId[]).filter((id) => !rows.some((r) => r.row.template === id)));
  const mayAdd = $derived(canAdd && ((!!list?.deploy && missing.length > 0) || !!list?.create));
  // The first port of the accepted ones that no listed app uses.
  const freePort = $derived(Array.from({ length: 20 }, (_, i) => 8080 + i).find((p) => !rows.some((r) => r.row.port === p)) ?? 8080);
  // The app speaks plain HTTP on its own port of this hardware; where its page
  // needs HTTPS, the service answers that port with it on the home network.
  function appAddress(port: number, template?: string): string {
    // Pi-hole has no page at its root.
    const u = new URL(template === 'pihole' ? '/admin/' : '/', location.href);
    const known = knownTemplate(template);
    u.protocol = known && appTemplate(known).https && location.protocol === 'https:' ? 'https:' : 'http:';
    u.port = String(port);
    return u.href;
  }
  const phaseKeys: Record<string, 'appsPhaseChecking' | 'appsPhaseDownloading' | 'appsPhaseCopying' | 'appsPhaseStarting' | 'appsPhaseRemoving'> = {
    checking: 'appsPhaseChecking',
    downloading: 'appsPhaseDownloading',
    copying: 'appsPhaseCopying',
    starting: 'appsPhaseStarting',
    removing: 'appsPhaseRemoving',
  };

  function deployError(code: string): string {
    if (code === 'host_port_in_use') return t.appsPortInUse;
    if (code === 'already_in_state') return t.appsExists;
    return has('hostErr.' + code) ? fmt('hostErr.' + code, { object: subject }) : general(code);
  }

  // A sentence for the wizard of an own container and the sign-ins.
  const ownError = (code: string): string =>
    code === 'already_in_state' ? t.ownExists : code === 'image_name_invalid' ? t.ownImageWrong : code === 'invalid_request' ? t.ownRefused : code === 'host_port_in_use' ? t.appsPortInUse : has('hostErr.' + code) ? fmt('hostErr.' + code, { object: t.appsImageHeading }) : general(code);

  // The first app asks for the place of its data before anything else.
  function startAdding(): void {
    if (list?.place === null) openPlace('add');
    else adding = list?.deploy ? 'app' : 'own';
  }
  function openPlace(why: 'change' | 'add'): void {
    placeError = null;
    changing = why;
  }

  async function savePlace(place: string): Promise<void> {
    busy = true;
    placeError = null;
    const r = await change(
      () => chooseAppPlace(plugin.id, place),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null || !alive) return;
    if (!r.ok) {
      placeError = errorText(r.code);
      return;
    }
    const next = changing;
    changing = false;
    await load();
    if (alive && next === 'add') startAdding();
  }

  async function saveLimits(limits: Limits): Promise<void> {
    busy = true;
    error = null;
    const r = await change(
      () => setAppLimits(plugin.id, limits),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null || !alive) return;
    if (!r.ok) error = errorText(r.code);
    await load();
  }

  async function add(template: TemplateId, port: number, account?: NewAppChoices): Promise<void> {
    subject = appTemplate(template).name;
    work = 'deploy';
    ownRun = null;
    busy = true;
    error = null;
    const r = await change(
      () => deployApp(plugin.id, template, port, account),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    adding = null;
    if (r === null || !alive) return;
    if (!r.ok) {
      error = deployError(r.code);
      return;
    }
    follow(r.value);
  }

  async function update(row: Container, step: UpdateStep): Promise<void> {
    subject = called(row);
    work = step;
    busy = true;
    error = null;
    current = false;
    const r = await change(
      () => updateApp(plugin.id, row.id, step),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    updating = null;
    reverting = null;
    ownRun = row.own && step === 'update' ? 'update' : null;
    if (r === null || !alive) return;
    if (!r.ok) {
      error = deployError(r.code);
      return;
    }
    follow(r.value);
  }

  // The values are read in the administration mode; then the dialog opens.
  async function openSettings(row: Container): Promise<void> {
    busy = true;
    error = null;
    const r = await change(
      () => fetchAppSettings(plugin.id, row.id),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null || !alive) return;
    if (!r.ok) {
      subject = called(row);
      error = deployError(r.code);
      return;
    }
    detailed = null;
    setting = { row, view: r.value };
  }

  let ownEdit = $state<{ spec: OwnSpec; place: string } | null>(null);
  async function openOwnSettings(row: Container): Promise<void> {
    busy = true;
    error = null;
    const r = await change(
      () => fetchOwnSettings(row.own!),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null || !alive) return;
    if (!r.ok) {
      subject = called(row);
      error = ownError(r.code);
      return;
    }
    detailed = null;
    ownEdit = r.value;
  }

  async function saveSettings(row: Container, wanted: AppSettingsChange): Promise<void> {
    subject = called(row);
    work = 'settings_set';
    ownRun = null;
    busy = true;
    error = null;
    const r = await change(
      () => saveAppSettings(plugin.id, row.id, wanted),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    setting = null;
    if (r === null || !alive) return;
    if (!r.ok) {
      error = deployError(r.code);
      return;
    }
    follow(r.value);
  }

  // The consent to automatic updates of one app.
  let allowing = $state<Container | null>(null);
  async function allow(row: Container, on: boolean): Promise<void> {
    busy = true;
    error = null;
    const r = await change(
      () => setAutoUpdate(plugin.id, row.id, on),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    allowing = null;
    if (r === null || !alive) return;
    if (!r.ok) error = deployError(r.code);
    await load();
  }

  async function create(plan: OwnPlan, name: string, changing = false): Promise<void> {
    subject = name;
    work = changing ? 'settings_set' : 'create';
    ownRun = changing ? null : 'create';
    busy = true;
    error = null;
    const r = await change(
      () => createOwn(plan.id),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null || !alive) return;
    adding = null;
    ownEdit = null;
    if (!r.ok) {
      error = ownError(r.code);
      return;
    }
    follow(r.value);
  }

  // A work was accepted: what failed before is over.
  function follow(operation: string): void {
    failure = null;
    phase = t.appsPhaseChecking;
    schedule(operation);
  }

  function schedule(operation: string): void {
    clearTimeout(timer);
    timer = setTimeout(() => void ask(operation), pollMs);
  }

  async function ask(operation: string): Promise<void> {
    const r = await fetchPackageOperation(plugin.id, operation);
    if (!alive) return;
    if (!r.ok) {
      // The service or the broker may be gone for a moment; the setup runs on.
      if (['network', 'unavailable', 'rate_limited'].includes(r.code)) return schedule(operation);
      failed(operation, r.code);
    } else if (!r.value.done) {
      phase = t[phaseKeys[r.value.phase ?? ''] ?? 'appsPhaseChecking'];
      return schedule(operation);
    } else if (r.value.result === 'already_in_state' && ownRun === 'update') {
      current = true;
    } else if (r.value.result !== 'success') {
      // Nothing to change is not a failure.
      if (!(r.value.result === 'already_in_state' && work === 'settings_set')) failed(operation, r.value.result ?? 'internal');
    }
    followed = operation;
    // The list first: an app that was added is there when the progress goes.
    await load();
    phase = null;
  }

  async function remove(): Promise<void> {
    if (!removing) return;
    const row = removing;
    // With its data the removal takes longer: it runs beside the page, as an update does.
    if (removeData) {
      removing = null;
      await update(row, 'remove_data');
      return;
    }
    busy = true;
    error = null;
    const r = await change(
      () => removeApp(plugin.id, row.id),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    removing = null;
    if (r === null || !alive) return;
    if (!r.ok) error = errorText(r.code);
    await load();
  }

  async function run(): Promise<void> {
    if (!asked) return;
    const { engine, row, step } = asked;
    busy = true;
    error = null;
    const r = await change(
      () => sendContainerStep(plugin.id, engine, row.id, step),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    asked = null;
    if (r === null || !alive) return;
    if (!r.ok) error = errorText(r.code, engine);
    await load();
  }

  async function confirmUse(): Promise<void> {
    if (using === null) return;
    const preflight = using;
    busy = true;
    error = null;
    const r = await change(
      () => useDocker(plugin.id, preflight),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    using = null;
    if (r === null || !alive) return;
    if (!r.ok) error = errorText(r.code, 'docker');
    await load();
  }
</script>

{#if failure}
  <Notice tone="critical" role="alert" data-testid="apps-failure">
    <div class="failure">
      <div>
        <p class="name">{fmt(failure.step === 'deploy' || failure.step === 'create' ? 'appsFailedAdd' : failure.step === 'update' ? 'appsFailedUpdate' : failure.step === 'settings_set' ? 'appsFailedSettings' : 'appsFailedStep', { name: subject })}</p>
        <p>{failure.text}</p>
        {#if failure.code === 'app_folder_unusable'}<p><a href="#/storage">{t.appsPlaceLook}</a></p>{/if}
        {#if framed && ['image_rate_limited', 'image_auth_required', 'image_login_failed'].includes(failure.code)}<button type="button" onclick={() => (tab = 'settings')} data-testid="apps-failure-signin">{t.appsSignInLook}</button>{/if}
      </div>
      <button type="button" class="close" aria-label={t.setDismiss} title={t.setDismiss} onclick={closeFailure} data-testid="apps-failure-close"><Icon name="close" /></button>
    </div>
  </Notice>
{/if}
{#if framed}
  <div class="bar">
    <div class="areas">
      <button type="button" aria-pressed={tab === 'apps'} onclick={() => (tab = 'apps')}>{t.appsTotal}</button>
      <button type="button" aria-pressed={tab === 'settings'} onclick={() => (tab = 'settings')} data-testid="apps-settings">{t.appsSettings}</button>
    </div>
    {#if tab === 'apps'}
      <div class="tools">
        {#if engines.length > 1}
          <div class="areas">
            {#each ['', ...engines.map((e) => e.engine)] as name (name)}
              <button type="button" aria-pressed={only === name} onclick={() => (only = name)}>{name === '' ? t.appsAll : engineName(name)}</button>
            {/each}
          </div>
        {/if}
        <input type="search" bind:value={filter} placeholder={t.appsFilter} aria-label={t.appsFilter} />
        {#if mayAdd}
          <button type="button" class="primary" disabled={busy || phase !== null} onclick={startAdding} data-testid="apps-add">{t.appsAdd}</button>
        {/if}
      </div>
    {/if}
  </div>
  {#if tab === 'apps'}
    <div class="tiles">
      {#each [{ id: 'total', title: t.appsTotal, value: rows.length }, { id: 'running', title: t.appsRunning, value: running }, { id: 'stopped', title: t.appsStopped, value: stopped }] as tile (tile.id)}
        <Card id="apps-{tile.id}" title={tile.title} tile>
          <p class="tile-value">{waiting ? '–' : tile.value}</p>
        </Card>
      {/each}
    </div>
  {:else}
    <AppsUsage {plugin} rows={engines.filter((e) => e.engine === 'podman').flatMap((e) => e.rows)} docker={engines.some((e) => e.engine === 'docker' && e.rows.length > 0)} onopen={(row) => (detailed = { engine: 'podman', row })} />
  {/if}
  {#if tab === 'apps'}
    <Card id="apps-list" title={t.appsTotal} plain>
      {#if phase !== null}
        <div role="status" data-testid="apps-progress">
          <p>{phase}</p>
          <progress aria-label={phase}></progress>
          <p class="secondary">{t.pkgTakesTime}</p>
        </div>
      {/if}
      {#if list?.deploy === false && canAdd && plugin.state !== 'needs_approval'}
        <p class="secondary">{t.appsAllow} <a href="#/plugins">{t.plgBackToList}</a></p>
      {/if}
      {#each engines as e (e.engine)}
        {#if !e.usable}
          <div class="note">
            <p>{t.cntDockerFound}</p>
            {#if list?.control}
              <button type="button" disabled={busy} onclick={() => (using = e.preflight ?? '')} data-testid="cnt-use">{t.cntUseButton}</button>
            {/if}
          </div>
        {:else if e.code}
          <Notice tone="warning"><p>{errorText(e.code, e.engine)}</p></Notice>
        {/if}
      {/each}
      {#if shown.length === 0 && phase !== null && rows.length === 0}
        <!-- The progress above says what comes. -->
      {:else if shown.length === 0}
        <p class="secondary" role={waiting ? 'status' : undefined}>{waiting ? t.appsReading : rows.length === 0 ? t.cntNone : t.appsNoMatch}</p>
      {:else}
        <ul>
          {#each shown as { engine, row } (engine + row.id)}
            <li class="entry" data-testid="cnt-row">
              <button type="button" class="app" title={t.appsDetails} onclick={() => (detailed = { engine, row })} data-testid="apps-details">
                <AppMark template={row.template} name={called(row)} />
                <span class="name">{called(row)}</span>
              </button>
              <span class="marks">
                <!-- Only with two engines is it of interest which one runs an app. -->
                {#if engines.length > 1}<span class="engine" data-engine={engine}>{engineName(engine)}</span>{/if}
                {#if row.own}<Badge tone="warning">{t.ownMark}</Badge>{/if}
                <!-- A running app needs no mark: what does not run has one. -->
                {#if row.state !== 'running'}<Badge tone="warning">{stateText(row.state)}</Badge>{/if}
              </span>
              <!-- Wide windows see the two parts as they are; a phone keeps them together. -->
              <span class="tail">
                {#if row.port && row.state === 'running'}
                  <a class="open-button" href={appAddress(row.port, row.template)} target="_blank" rel="noopener noreferrer" data-testid="apps-open"><Icon name="open" /><span class="word">{t.appsOpen}</span></a>
                {/if}
                {#if list?.control}
                  <span class="buttons">
                    {#each stepsFor(row.state) as step (step)}
                      <button type="button" class="act" title={t[stepKeys[step]]} disabled={busy} onclick={() => (asked = { engine, row, step })} data-testid="cnt-{step}"><Icon name={step} /><span class="label">{t[stepKeys[step]]}</span></button>
                    {/each}
                    {#if row.settable && list?.deploy}
                      <button type="button" class="gear" title={t.appsSettings} aria-label={fmt('appsSettingsOf', { name: called(row) })} disabled={busy || phase !== null} onclick={() => void openSettings(row)} data-testid="apps-row-settings"><Icon name="settings" /></button>
                    {/if}
                    {#if row.own && list?.create}
                      <button type="button" class="gear" title={t.appsSettings} aria-label={fmt('appsSettingsOf', { name: called(row) })} disabled={busy || phase !== null} onclick={() => void openOwnSettings(row)} data-testid="apps-row-own-settings"><Icon name="settings" /></button>
                    {/if}
                    {#if (row.template && list?.deploy) || (row.own && list?.create)}
                      {#if row.update || row.own}
                        <button type="button" class="act" title={t.appsUpdate} disabled={busy || phase !== null} onclick={() => (updating = row)} data-testid="apps-update"><Icon name="download" /><span class="label">{t.appsUpdate}</span></button>
                      {/if}
                      <button type="button" class="act" title={t.appsRemove} disabled={busy} onclick={() => ((removeData = false), (removing = row))} data-testid="apps-remove"><Icon name="trash" /><span class="label">{t.appsRemove}</span></button>
                    {/if}
                  </span>
                {/if}
              </span>
            </li>
          {/each}
        </ul>
      {/if}
      {#if engines.some((e) => e.more)}
        <p class="secondary">{t.cntMore}</p>
      {/if}
    </Card>
  {/if}
{/if}
<!-- The engine stays mounted, so that a running installation keeps its state. -->
<div class="settings" hidden={framed && tab !== 'settings'}>
  {#if engines.length > 0 && tab === 'settings' && list?.deploy && list.limits}
    <AppLimits
      limits={list.limits}
      place={typeof list.place === 'string' ? placeText(list.place) : t.appsPlaceUnset}
      {busy}
      onsave={(l) => void saveLimits(l)}
      onplace={() => openPlace('change')}
    />
  {/if}
  {#if list?.deploy || (list?.registries && tab === 'settings')}
    {@const signIns = list.registries && tab === 'settings'}
    <Card id="apps-updates" title={signIns ? t.appsUpdatesSignIns : t.appsUpdates}>
      <div>
        {#if list.deploy}
          <ActionRow title={t.appsList} text={listText}>
            <button type="button" disabled={searching} onclick={() => void search()} data-testid="apps-check">{t.appsListCheck}</button>
          </ActionRow>
        {/if}
        {#if signIns}<RegistryCard errorText={ownError} />{/if}
      </div>
    </Card>
  {/if}
  {#if settings}
    <Card id="apps-engine" title={t.appsEngine}>
      {@render settings()}
    </Card>
  {/if}
  {#if tab === 'settings' && canAdd}
    <ImagesCard
      {plugin}
      rows={engines.filter((e) => e.engine === 'podman').flatMap((e) => e.rows)}
      errorText={ownError}
      onupdate={phase === null && !busy && list?.control ? (row) => (updating = row) : undefined}
    />
  {/if}
</div>
{#if current}
  <Notice tone="information" role="status"><p>{fmt('ownCurrent', { name: subject })}</p></Notice>
{/if}
{#if loadError}
  <Notice tone="critical" role="alert"><p>{loadError}</p></Notice>
{/if}
{#if error}
  <Notice tone="critical" role="alert">
    <div class="failure">
      <p>{error}</p>
      <button type="button" class="close" aria-label={t.setDismiss} title={t.setDismiss} onclick={() => (error = null)} data-testid="apps-error-close"><Icon name="close" /></button>
    </div>
  </Notice>
{/if}

{#if updating}
  <Dialog id="apps-update-{plugin.id}" title={t.appsUpdate} {busy} onclose={() => (updating = null)}>
    <p>{fmt(updating.own ? 'ownUpdateText' : 'appsUpdateText', { name: called(updating) })}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && updating && void update(updating, 'update')} data-testid="apps-update-confirm">{t.appsUpdate}</button>
      <button type="button" disabled={busy} onclick={() => (updating = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if reverting}
  {@const back = reverting.step === 'update_back'}
  <Dialog id="apps-previous-{plugin.id}" title={back ? t.appsGoBack : t.appsForget} {busy} onclose={() => (reverting = null)}>
    <p>{fmt(back ? (reverting.row.own ? 'ownBackText' : 'appsBackText') : 'appsForgetText', { name: called(reverting.row) })}</p>
    {#if !back && reverting.size}<p>{fmt('appsForgetFrees', { size: reverting.size })}</p>{/if}
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && reverting && void update(reverting.row, reverting.step)} data-testid="apps-previous-confirm">{back ? t.appsBackConfirm : t.appsForgetConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (reverting = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if using !== null}
  <Dialog id="cnt-use-{plugin.id}" title={t.cntUseButton} {busy} onclose={() => (using = null)}>
    <p>{t.cntUseText}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void confirmUse()} data-testid="cnt-use-confirm">{t.cntUseConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (using = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if changing && list}
  <AppPlace id="apps-place-{plugin.id}" place={list.place ?? null} {busy} error={placeError} onchoose={(p) => void savePlace(p)} onclose={() => (changing = false)} />
{/if}

{#if adding === 'app'}
  <AddApp
    id="apps-add-{plugin.id}"
    choices={missing}
    port={freePort}
    place={list?.place ?? ''}
    {busy}
    address={appAddress}
    verified={list?.verified}
    findSticks={() => fetchSticks(plugin.id)}
    onadd={(template, port, account) => void add(template, port, account)}
    onown={list?.create ? () => (adding = 'own') : undefined}
    onclose={() => (adding = null)}
  />
{:else if adding === 'own'}
  <OwnContainer
    id="apps-own-{plugin.id}"
    port={freePort}
    place={list?.place ?? ''}
    {busy}
    address={appAddress}
    errorText={ownError}
    oncreate={(plan, name) => void create(plan, name)}
    onback={list?.deploy ? () => (adding = 'app') : undefined}
    onclose={() => (adding = null)}
  />
{/if}

{#if ownEdit}
  <OwnContainer
    id="apps-own-set-{plugin.id}"
    port={freePort}
    place={ownEdit.place}
    edit={ownEdit.spec}
    {busy}
    address={appAddress}
    errorText={ownError}
    oncreate={(plan, name) => void create(plan, name, true)}
    onclose={() => (ownEdit = null)}
  />
{/if}

{#if setting}
  <AppSettings
    id="apps-set-{plugin.id}"
    name={called(setting.row)}
    view={setting.view}
    {busy}
    onsave={(wanted) => setting && void saveSettings(setting.row, wanted)}
    onclose={() => (setting = null)}
  />
{/if}

{#if detailed}
  <!-- The row of the newest list: the one clicked may be of the last visit. -->
  {@const open = detailed}
  {@const row = rows.find((r) => r.engine === open.engine && r.row.id === open.row.id)?.row ?? open.row}
  <AppDetails
    id="apps-details-{plugin.id}"
    plugin={plugin.id}
    engine={open.engine}
    {row}
    verified={list?.verified}
    address={appAddress}
    onprevious={phase === null && !busy && (row.own ? list?.create : list?.deploy) && list?.control
      ? (step, size) => {
          // Read before the dialog that holds the row closes.
          reverting = { row, step, size };
          detailed = null;
        }
      : undefined}
    checked={list?.list_checked_at}
    {searching}
    searched={searched ? t[searchedKeys[searched]] : null}
    onsearch={list?.deploy ? () => void search() : undefined}
    onupdate={phase === null && !busy && list?.deploy && list?.control
      ? () => {
          updating = row;
          detailed = null;
        }
      : undefined}
    onauto={list?.auto && !busy
      ? (on) => {
          if (on) {
            allowing = row;
            detailed = null;
          } else void allow(row, false);
        }
      : undefined}
    onclose={() => (detailed = null)}
  />
{/if}

{#if allowing}
  <Dialog id="apps-auto-{plugin.id}" title={t.appsAuto} {busy} onclose={() => (allowing = null)}>
    <p>{fmt('appsAutoConfirm', { name: called(allowing) })}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && allowing && void allow(allowing, true)} data-testid="apps-auto-confirm">{t.appsAutoOn}</button>
      <button type="button" disabled={busy} onclick={() => (allowing = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if removing}
  {@const id = knownTemplate(removing.template)}
  {@const data = removing.own || (!!id && appTemplate(id).data)}
  <Dialog id="apps-remove-{plugin.id}" title={fmt('appsRemoveTitle', { name: called(removing) })} {busy} onclose={() => (removing = null)}>
    <p>{t.appsRemoveText}</p>
    {#if data}
      <label class="choice">
        <input type="checkbox" bind:checked={removeData} disabled={busy} data-testid="apps-remove-data" />
        <span>{t.appsRemoveData}</span>
      </label>
      <p class="secondary" data-testid="apps-remove-note">{removeData ? t.appsRemoveGone : removing.own ? t.appsRemoveKeptOwn : t.appsRemoveKept}</p>
      {#if removeData && removing.own}<p class="secondary">{t.appsRemoveGiven}</p>{/if}
    {:else}
      <p class="secondary">{t.appsRemoveNoData}</p>
    {/if}
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void remove()} data-testid="apps-remove-confirm">{data && removeData ? t.appsRemoveWithData : t.appsRemove}</button>
      <button type="button" disabled={busy} onclick={() => (removing = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if asked}
  <Dialog id="cnt-confirm-{plugin.id}" title={t[stepKeys[asked.step]]} {busy} onclose={() => (asked = null)}>
    <p>{fmt(confirmKeys[asked.step], { name: called(asked.row) })}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void run()} data-testid="cnt-confirm">{t[stepKeys[asked.step]]}</button>
      <button type="button" disabled={busy} onclick={() => (asked = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  .tiles {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--grid-gap);
  }

  @media (max-width: 30rem) {
    .tiles {
      gap: var(--space-2);
    }

    .tiles :global(.card) {
      padding: var(--space-2);
    }

    .tiles :global(h2) {
      letter-spacing: 0;
    }
  }

  .tile-value {
    font-size: var(--text-2xl);
    font-weight: var(--weight-bold);
  }

  .bar,
  .tools,
  .choice {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    font-weight: var(--weight-medium);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .bar {
    justify-content: space-between;
  }

  .settings {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 22rem), 1fr));
    gap: var(--grid-gap);
  }

  /* Every card starts the same way: its title, then the first line without a rule above it. */
  .settings :global(.action-row:first-child) {
    padding-top: 0;
    border-top: 0;
  }

  .settings[hidden] {
    display: none;
  }

  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  li,
  .note {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
    padding: var(--space-2) 0;
  }

  li + li {
    border-top: 1px solid var(--color-border);
  }

  .marks,
  .tail {
    display: contents;
  }

  /* Wide windows keep the words. */
  .open-button :global(.icon),
  .act :global(.icon) {
    display: none;
  }

  /* A round button with its icon only, at every width. */
  .gear {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 2.25rem;
    min-height: 2.25rem;
    padding: 0;
    border-radius: var(--radius-full);
  }

  .engine {
    padding: 0 var(--space-2);
    font-size: var(--text-xs);
    font-weight: var(--weight-semibold);
    border-radius: var(--radius-full);
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
  }

  .engine[data-engine='docker'] {
    color: var(--color-information-fg);
    background: var(--color-information-bg);
  }

  /* The app itself opens its details; it looks like a line, not like a button. */
  .app {
    display: flex;
    flex: 1 1 12rem;
    align-items: center;
    gap: var(--space-3);
    min-width: 0;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    text-align: start;
  }

  .app:hover .name {
    text-decoration: underline;
  }

  .name {
    overflow-wrap: anywhere;
    font-weight: var(--weight-semibold);
  }

  .failure {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .close {
    flex: none;
    padding: var(--space-1);
    border: 0;
    background: none;
    box-shadow: none;
    color: inherit;
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }

  /* Phone (D-C174): the switch, then search and "add" in their own line; a row of an app keeps its buttons together. */
  @media (max-width: 39.999rem) {
    .bar,
    .tools {
      flex-direction: column;
      align-items: stretch;
    }

    .tools input {
      width: 100%;
    }

    /* One line per app: mark and name, the actions as icons, then "Öffnen".
       A name too long for that line is cut with "…"; the details show it whole. */
    li.entry {
      display: grid;
      grid-template-columns: minmax(0, 1fr) auto;
      gap: 0 var(--space-2);
    }

    .app {
      grid-column: 1;
      gap: var(--space-2);
      overflow: hidden;
    }

    .name {
      min-width: 0;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    /* What is marked stands below the name, so that the name keeps the width. */
    .marks {
      display: flex;
      grid-column: 1;
      flex-wrap: wrap;
      gap: var(--space-1);
    }

    .marks:not(:has(*)) {
      display: none;
    }

    .tail {
      display: flex;
      grid-column: 2;
      grid-row: 1 / span 2;
      align-items: center;
      gap: var(--space-2);
    }

    .entry .buttons {
      flex-wrap: nowrap;
      gap: 0.125rem;
    }

    .open-button {
      order: 1;
      flex: none;
    }

    .act {
      justify-content: center;
      width: var(--target-touch);
      padding: 0;
    }

    .act :global(.icon) {
      display: block;
      margin: auto;
    }

    .label {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  }

  /* Narrow phones: "Öffnen" is an icon too, so that a name keeps its room. */
  @media (max-width: 25.999rem) {
    li.entry {
      column-gap: var(--space-1);
    }

    .app {
      gap: var(--space-1);
    }

    .tail {
      gap: var(--space-1);
    }

    .open-button {
      justify-content: center;
      width: var(--target-touch);
      padding: 0;
    }

    .open-button :global(.icon) {
      display: block;
      margin: auto;
    }

    .word {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  }
</style>
