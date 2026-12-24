<script lang="ts">
  import { onDestroy, type Snippet, untrack } from 'svelte';
  import Badge from '../../Badge.svelte';
  import Card from '../../Card.svelte';
  import Notice from '../../Notice.svelte';
  import Dialog from '../../Dialog.svelte';
  import AppPlace from './AppPlace.svelte';
  import AppLimits from './AppLimits.svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { fmt, has, t } from '../../../lib/i18n';
  import {
    chooseAppPlace,
    deployApp,
    fetchContainers,
    fetchPackageOperation,
    removeApp,
    pluginErrorKey,
    sendContainerStep,
    setAppLimits,
    useDocker,
    type AppLimits as Limits,
    type Container,
    type ContainerList,
    type ContainerStep,
    type PluginEntry,
  } from '../../../lib/plugins.svelte';

  // The page Apps: the core's own list of the engines' containers, and behind
  // the second tab the plugin's view with the engine (ADR 0019 C5). The list is
  // read when the page is opened and after a step, never in the background.
  interface Props {
    plugin: PluginEntry;
    /** Counts changes of the engine's software; each one reads the list again. */
    generation?: number;
    settings?: Snippet;
    pollMs?: number;
  }
  let { plugin, generation = 0, settings, pollMs = 1500 }: Props = $props();
  let tab = $state<'apps' | 'settings'>('apps');
  let only = $state('');
  let filter = $state('');

  let list = $state<ContainerList | null>(null);
  let asked = $state<{ engine: string; row: Container; step: ContainerStep } | null>(null);
  // The confirmation to use a Docker that was there before: the id of what was seen.
  let using = $state<string | null>(null);
  let busy = $state(false);
  let error = $state<string | null>(null);
  // The dialog of a new app (its port), the running setup and the app to remove.
  let adding = $state<number | null>(null);
  let phase = $state<string | null>(null);
  let removing = $state<Container | null>(null);
  // The choice of the place for app data is open again.
  let changing = $state(false);
  let alive = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => {
    alive = false;
    clearTimeout(timer);
  });

  const engineName = (engine: string): string => (engine === 'docker' ? 'Docker' : 'Podman');
  const errorText = (code: string, engine = 'podman'): string => (has('hostErr.' + code) ? fmt('hostErr.' + code, { object: engineName(engine) }) : t[pluginErrorKey(code)]);
  const stateText = (state: string): string => (state === 'running' ? t.cntRunning : state === 'exited' || state === 'stopped' || state === 'created' ? t.cntStopped : t.cntOther);
  const stepKeys = { start: 'cntStart', stop: 'cntStop', restart: 'cntRestart' } as const;
  const confirmKeys = { start: 'cntConfirmStart', stop: 'cntConfirmStop', restart: 'cntConfirmRestart' } as const;

  const stepsFor = (state: string): ContainerStep[] => (state === 'running' ? ['stop', 'restart'] : ['start']);

  async function load(): Promise<void> {
    const r = await fetchContainers(plugin.id);
    if (!alive) return;
    if (r.ok) {
      list = r.value;
      return;
    }
    list = null;
    error = errorText(r.code);
  }

  $effect(() => {
    void generation;
    untrack(() => void load());
  });

  const engines = $derived(list?.engines ?? []);
  const rows = $derived(engines.flatMap((e) => e.rows.map((row) => ({ engine: e.engine, row }))));
  const running = $derived(rows.filter((r) => r.row.state === 'running').length);
  const stopped = $derived(rows.filter((r) => stateText(r.row.state) === t.cntStopped).length);
  const shown = $derived(
    rows.filter((r) => (only === '' || r.engine === only) && `${r.row.name} ${r.row.image}`.toLowerCase().includes(filter.trim().toLowerCase())),
  );

  // The templates the broker accepts, with whether the app keeps data.
  const templates = {
    excalidraw: { name: 'Excalidraw', text: 'appsExcalidraw', data: false },
    audiobookshelf: { name: 'Audiobookshelf', text: 'appsAudiobookshelf', data: true },
    jellyfin: { name: 'Jellyfin', text: 'appsJellyfin', data: true },
    navidrome: { name: 'Navidrome', text: 'appsNavidrome', data: true },
    safebucket: { name: 'Safebucket', text: 'appsSafebucket', data: true },
    syncthing: { name: 'Syncthing', text: 'appsSyncthing', data: true },
    adguard: { name: 'AdGuard Home', text: 'appsAdguard', data: true },
    pihole: { name: 'Pi-hole', text: 'appsPihole', data: true },
    'uptime-kuma': { name: 'Uptime Kuma', text: 'appsUptimeKuma', data: true },
  } as const;
  type TemplateId = keyof typeof templates;
  const known = (id: string | undefined): TemplateId | null => (id && Object.hasOwn(templates, id) ? (id as TemplateId) : null);
  let chosen = $state<TemplateId>('excalidraw');
  const canAdd = $derived(engines.some((e) => e.engine === 'podman' && e.usable && !e.code));
  const missing = $derived((Object.keys(templates) as TemplateId[]).filter((id) => !rows.some((r) => r.row.template === id)));
  const choosePlace = $derived(!!list?.deploy && canAdd && (list.place === null || changing));
  // The first port of the accepted ones that no listed app uses.
  const freePort = $derived(Array.from({ length: 20 }, (_, i) => 8080 + i).find((p) => !rows.some((r) => r.row.port === p)) ?? 8080);
  const portValid = $derived(adding !== null && Number.isInteger(adding) && adding >= 8080 && adding <= 8099);
  // Safebucket makes its first account while it is set up.
  let email = $state('');
  let password = $state('');
  const account = $derived(chosen === 'safebucket' ? { email: email.trim(), password } : undefined);
  const accountValid = $derived(!account || (/^[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,185}$/.test(account.email) && /^[!-~]{12,72}$/.test(account.password)));
  // The app speaks plain HTTP on its own port of this hardware.
  function appAddress(port: number, template?: string): string {
    // Pi-hole has no page at its root.
    const u = new URL(template === 'pihole' ? '/admin/' : '/', location.href);
    u.protocol = 'http:';
    u.port = String(port);
    return u.href;
  }
  const phaseKeys: Record<string, 'appsPhaseChecking' | 'appsPhaseDownloading' | 'appsPhaseStarting'> = {
    checking: 'appsPhaseChecking',
    downloading: 'appsPhaseDownloading',
    starting: 'appsPhaseStarting',
  };

  function deployError(code: string): string {
    if (code === 'host_port_in_use') return t.appsPortInUse;
    if (code === 'already_in_state') return t.appsExists;
    return has('hostErr.' + code) ? fmt('hostErr.' + code, { object: templates[chosen].name }) : t[pluginErrorKey(code)];
  }

  async function savePlace(place: string): Promise<void> {
    busy = true;
    error = null;
    const r = await withAdmin(
      () => chooseAppPlace(plugin.id, place),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null || !alive) return;
    changing = false;
    if (!r.ok) error = errorText(r.code);
    await load();
  }

  async function saveLimits(limits: Limits): Promise<void> {
    busy = true;
    error = null;
    const r = await withAdmin(
      () => setAppLimits(plugin.id, limits),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null || !alive) return;
    if (!r.ok) error = errorText(r.code);
    await load();
  }

  async function add(): Promise<void> {
    if (adding === null || !portValid || !accountValid) return;
    const port = adding;
    busy = true;
    error = null;
    const r = await withAdmin(
      () => deployApp(plugin.id, chosen, port, account),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    adding = null;
    password = '';
    if (r === null || !alive) return;
    if (!r.ok) {
      error = deployError(r.code);
      return;
    }
    phase = t.appsPhaseChecking;
    schedule(r.value);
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
      error = deployError(r.code);
    } else if (!r.value.done) {
      phase = t[phaseKeys[r.value.phase ?? ''] ?? 'appsPhaseChecking'];
      return schedule(operation);
    } else if (r.value.result !== 'success') {
      error = deployError(r.value.result ?? 'internal');
    }
    phase = null;
    await load();
  }

  async function remove(): Promise<void> {
    if (!removing) return;
    const row = removing;
    busy = true;
    error = null;
    const r = await withAdmin(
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
    const r = await withAdmin(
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
    const r = await withAdmin(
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

{#if engines.length > 0}
  <div class="tiles">
    {#each [{ id: 'total', title: t.appsTotal, value: rows.length }, { id: 'running', title: t.appsRunning, value: running }, { id: 'stopped', title: t.appsStopped, value: stopped }] as tile (tile.id)}
      <Card id="apps-{tile.id}" title={tile.title} tile>
        <p class="tile-value">{tile.value}</p>
      </Card>
    {/each}
  </div>
  <div class="bar">
    <div class="tabs">
      <button type="button" aria-pressed={tab === 'apps'} onclick={() => (tab = 'apps')}>{t.appsTotal}</button>
      <button type="button" aria-pressed={tab === 'settings'} onclick={() => (tab = 'settings')} data-testid="apps-settings">{t.appsSettings}</button>
    </div>
    {#if tab === 'apps'}
      <div class="tools">
        {#if engines.length > 1}
          <div class="tabs">
            {#each ['', ...engines.map((e) => e.engine)] as name (name)}
              <button type="button" aria-pressed={only === name} onclick={() => (only = name)}>{name === '' ? t.appsAll : engineName(name)}</button>
            {/each}
          </div>
        {/if}
        <input type="search" bind:value={filter} placeholder={t.appsFilter} aria-label={t.appsFilter} />
        {#if list?.deploy && canAdd && list.place !== null && missing.length > 0}
          <button type="button" class="primary" disabled={busy || phase !== null} onclick={() => ((chosen = missing[0]), (adding = freePort))} data-testid="apps-add">{t.appsAdd}</button>
        {/if}
      </div>
    {/if}
  </div>
  {#if choosePlace && list}
    <AppPlace place={list.place ?? null} {busy} onchoose={(p) => void savePlace(p)} oncancel={changing ? () => (changing = false) : undefined} />
  {/if}
  {#if tab === 'settings' && list?.deploy && typeof list.place === 'string' && !changing}
    <p class="note">
      <span>{t.appsPlace}: {list.place === '' ? t.appsPlaceSystem : list.place}</span>
      <button type="button" disabled={busy} onclick={() => (changing = true)} data-testid="apps-place-change">{t.appsPlaceChange}</button>
    </p>
  {/if}
  {#if tab === 'settings' && list?.deploy && list.limits}
    <AppLimits limits={list.limits} {busy} onsave={(l) => void saveLimits(l)} />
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
      {#if list?.deploy === false && canAdd}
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
      {#if shown.length === 0}
        <p class="secondary">{rows.length === 0 ? t.cntNone : t.appsNoMatch}</p>
      {:else}
        <ul>
          {#each shown as { engine, row } (engine + row.id)}
            <li data-testid="cnt-row">
              <span class="avatar" aria-hidden="true">{(row.name || row.id).slice(0, 1).toUpperCase()}</span>
              <span class="what">
                <span class="name">{row.name || row.id.slice(0, 12)}</span>
                <span class="secondary image">{row.image}</span>
              </span>
              <Badge tone="information">{engineName(engine)}</Badge>
              <Badge tone={row.state === 'running' ? 'success' : 'warning'}>{stateText(row.state)}</Badge>
              {#if row.port && row.state === 'running'}
                <a href={appAddress(row.port, row.template)} target="_blank" rel="noopener noreferrer" data-testid="apps-open">{t.appsOpen}</a>
              {/if}
              {#if list?.control}
                <span class="buttons">
                  {#each stepsFor(row.state) as step (step)}
                    <button type="button" disabled={busy} onclick={() => (asked = { engine, row, step })} data-testid="cnt-{step}">{t[stepKeys[step]]}</button>
                  {/each}
                  {#if row.template && list?.deploy}
                    <button type="button" disabled={busy} onclick={() => (removing = row)} data-testid="apps-remove">{t.appsRemove}</button>
                  {/if}
                </span>
              {/if}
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
<!-- Always in the same place, so that a running installation keeps its state. -->
<div class="settings" hidden={engines.length > 0 && tab !== 'settings'}>
  {@render settings?.()}
</div>
{#if error}
  <Notice tone="critical" role="alert"><p>{error}</p></Notice>
{/if}

{#if using !== null}
  <Dialog id="cnt-use-{plugin.id}" title={t.cntUseButton} {busy} onclose={() => (using = null)}>
    <p>{t.cntUseText}</p>
    <p class="secondary">{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={() => void confirmUse()} data-testid="cnt-use-confirm">{t.cntUseConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (using = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if adding !== null}
  <Dialog id="apps-add-{plugin.id}" title={t.appsAdd} {busy} onclose={() => (adding = null)}>
    <fieldset>
      <legend class="secondary">{t.appsTotal}</legend>
      {#each missing as id (id)}
        <label><input type="radio" bind:group={chosen} value={id} data-testid="apps-template-{id}" /> <strong>{templates[id].name}</strong>: {t[templates[id].text]}</label>
      {/each}
    </fieldset>
    <label>{t.appsPort} <input type="number" min="8080" max="8099" bind:value={adding} data-testid="apps-port" /></label>
    {#if chosen === 'safebucket'}
      <label>{t.appsEmail} <input type="email" bind:value={email} autocomplete="off" data-testid="apps-email" /></label>
      <label>{t.appsPassword} <input type="password" bind:value={password} autocomplete="new-password" data-testid="apps-password" /></label>
      <p class="secondary">{t.appsPasswordRule}</p>
      <p class="secondary">{t.appsSafebucketAddress}</p>
    {:else}
      <p class="secondary">{t.appsOpenNetwork}</p>
    {/if}
    <p class="secondary">{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy || !portValid || !accountValid} onclick={() => void add()} data-testid="apps-add-confirm">{t.appsAddConfirm}</button>
      <button type="button" disabled={busy} onclick={() => (adding = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if removing}
  <Dialog id="apps-remove-{plugin.id}" title={t.appsRemove} {busy} onclose={() => (removing = null)}>
    {@const id = known(removing.template)}
    <p>{fmt(id && templates[id].data ? 'appsConfirmRemoveKept' : 'appsConfirmRemove', { name: id ? templates[id].name : removing.name })}</p>
    <p class="secondary">{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={() => void remove()} data-testid="apps-remove-confirm">{t.appsRemove}</button>
      <button type="button" disabled={busy} onclick={() => (removing = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

{#if asked}
  <Dialog id="cnt-confirm-{plugin.id}" title={t[stepKeys[asked.step]]} {busy} onclose={() => (asked = null)}>
    <p>{fmt(confirmKeys[asked.step], { name: asked.row.name || asked.row.id.slice(0, 12) })}</p>
    <p class="secondary">{t.plgDialogAdmin}</p>
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={() => void run()} data-testid="cnt-confirm">{t[stepKeys[asked.step]]}</button>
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
  .tabs,
  .buttons {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .bar {
    justify-content: space-between;
  }

  .tabs button[aria-pressed='true'] {
    font-weight: var(--weight-semibold);
    border-color: currentColor;
  }

  .settings {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-4);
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

  .avatar {
    display: inline-grid;
    place-items: center;
    width: 2.25rem;
    height: 2.25rem;
    border-radius: var(--radius-sm);
    background: var(--color-information-bg);
    color: var(--color-information-fg);
    font-weight: var(--weight-bold);
  }

  .what {
    display: grid;
    flex: 1 1 12rem;
    min-width: 0;
  }

  .name {
    font-weight: var(--weight-semibold);
  }

  .image {
    overflow-wrap: anywhere;
  }

  fieldset {
    display: grid;
    gap: var(--space-2);
    border: 0;
    margin: 0;
    padding: 0;
  }

  .secondary {
    color: var(--color-text-secondary);
    font-size: var(--text-sm);
  }
</style>
