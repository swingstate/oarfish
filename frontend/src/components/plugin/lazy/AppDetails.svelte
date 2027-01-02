<script module lang="ts">
  export type AppTab = 'overview' | 'settings' | 'folders' | 'variables' | 'log';
</script>

<script lang="ts">
  import { onMount, tick, untrack } from 'svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { changeOfApp, draftOfApp, draftOfOwn, draftProblems, fixedPaths, specOfOwn, type AppDraft } from '../../../lib/appSettings';
  import { appName, appTemplate, knownTemplate } from '../../../lib/appTemplates';
  import { testedText } from '../../../lib/appTested';
  import { formatBytes } from '../../../lib/format';
  import { fmt, t } from '../../../lib/i18n';
  import { fetchOwnSettings, planOwn, type OwnPlan, type OwnSpec } from '../../../lib/ownContainer';
  import {
    fetchAppSettings,
    fetchContainerDetails,
    fetchContainerLog,
    fetchContainerSizes,
    type AppSettingsChange,
    type AppSettingsView,
    type Container,
    type ContainerDetails,
    type ContainerLog,
    type ContainerSize,
    type ContainerStep,
    type Fetched,
    type VerifiedApps,
  } from '../../../lib/plugins.svelte';
  import type { KeyValueItem } from '../../../lib/ui';
  import AdminField from '../../AdminField.svelte';
  import Badge from '../../Badge.svelte';
  import Dialog from '../../Dialog.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import AppFields from './AppFields.svelte';
  import AppFolders from './AppFolders.svelte';
  import AppLog from './AppLog.svelte';
  import AppMark from './AppMark.svelte';
  import AppOverview from './AppOverview.svelte';
  import AppVariables from './AppVariables.svelte';

  // The one window of an app, the same for every container: what it is, its
  // settings, folders, variables and log. An app of the list and an own container
  // are changed here; any other container shows the same tabs to look at. What is
  // read in the administration mode is read when its tab is opened.
  interface Props {
    id: string;
    plugin: string;
    engine: string;
    row: Container;
    /** The tab it opens with. */
    start?: AppTab;
    /** Settles when the page has read its list: the engine does one thing at a time. */
    before: () => Promise<void>;
    /** Its settings may be changed by this person. */
    editable: boolean;
    /** This person may give it existing folders of the hardware. */
    gives: boolean;
    /** A work runs: nothing can be saved until it has ended. */
    working: boolean;
    /** Which apps were tested on this hardware. */
    verified?: VerifiedApps;
    address: (port: number, template?: string) => string;
    errorText: (code: string, own: boolean) => string;
    /** Save, and answer why it was refused; null when the window may close. */
    onsave: (change: AppSettingsChange) => Promise<string | null>;
    onplan: (plan: OwnPlan, name: string) => Promise<string | null>;
    onstep?: (step: ContainerStep) => void;
    onremove?: () => void;
    /** Set when the person may go back to the version before the last update. */
    onprevious?: (step: 'update_back' | 'update_forget', size: string | null) => void;
    onclose: () => void;
    /** When the app list was last checked. */
    checked?: string;
    /** The list is being checked; what the last look said. */
    searching?: boolean;
    searched?: string | null;
    onsearch?: () => void;
    /** Set when the person may update now. */
    onupdate?: () => void;
    /** Set when automatic updates can be switched on or off. */
    onauto?: (on: boolean) => void;
  }
  let { id, plugin, engine, row, start = 'overview', before, editable, gives, working, verified, address, errorText, onsave, onplan, onstep, onremove, onprevious, onclose, checked, searching = false, searched = null, onsearch, onupdate, onauto }: Props = $props();

  const kind = untrack(() => (!editable ? null : row.own ? 'own' : row.settable ? 'list' : null));
  const name = $derived(appName(row));
  const running = $derived(row.state === 'running');
  const stateText = $derived(running ? t.cntRunning : ['exited', 'stopped', 'created'].includes(row.state) ? t.cntStopped : t.cntOther);
  // The mark holds for the listed version only, so an older one is not asked for.
  const listed = $derived(row.current ? row.template : undefined);
  const template = $derived(knownTemplate(row.template));

  // The values of variables are not told of a container that is only looked at.
  const tabs: { id: AppTab; label: string }[] = [
    { id: 'overview', label: t.appsStepReview },
    { id: 'settings', label: t.appsSettings },
    { id: 'folders', label: t.ownFolders },
    ...(kind ? [{ id: 'variables' as const, label: t.ownVariables }] : []),
    { id: 'log', label: t.appsLog },
  ];
  let tab = $state<AppTab>(untrack(() => start));

  let size = $state<ContainerSize | null>(null);
  let measuring = $state(untrack(() => engine === 'podman'));
  let view = $state<AppSettingsView>();
  let own = $state<{ spec: OwnSpec; place: string } | null>(null);
  let draft = $state<AppDraft | null>(null);
  let first = $state('');
  let details = $state<ContainerDetails | null>(null);
  let log = $state<ContainerLog | null>(null);
  let lines = $state<100 | 500>(100);
  let reading = $state(false);
  let saving = $state(false);
  let error = $state<string | null>(null);
  let auth = $state<ReturnType<typeof AdminField>>();

  // The engine answers "busy" to a second question: they wait for each other.
  let turn: Promise<unknown> = Promise.resolve();
  function queued<T>(ask: () => Promise<T>): Promise<T> {
    const mine = turn.then(before).then(ask);
    turn = mine.catch(() => undefined);
    return mine;
  }

  // Null when it was refused; the reason stands in the tab.
  async function read<T>(ask: () => Promise<Fetched<T>>): Promise<T | null> {
    const r = await queued(() => withAdmin(ask, (x) => !x.ok && x.code === 'admin_required'));
    if (r?.ok) return r.value;
    if (r) error = errorText(r.code, kind === 'own');
    return null;
  }

  async function readSettings(): Promise<void> {
    if (kind === 'own') {
      const r = await read(() => fetchOwnSettings(row.own!));
      if (!r) return;
      own = r;
      draft = draftOfOwn(r.spec);
    } else {
      const r = await read(() => fetchAppSettings(plugin, row.id));
      if (!r) return;
      view = r;
      draft = draftOfApp(r);
    }
    first = JSON.stringify(draft);
  }
  async function readDetails(): Promise<void> {
    details = (await read(() => fetchContainerDetails(plugin, engine, row.id))) ?? details;
  }
  async function readLog(count: 100 | 500): Promise<void> {
    const r = await read(() => fetchContainerLog(plugin, engine, row.id, count));
    if (r) {
      log = r;
      lines = count;
    }
  }

  // What the tab shows comes from the settings where they can change, else from the engine.
  // The folders of an app of the list come from both.
  const fromDraft = $derived(!!kind && (tab === 'settings' || tab === 'variables' || (tab === 'folders' && (kind === 'own' || gives))));
  const fromEngine = $derived(tab === 'log' || (tab === 'folders' && kind !== 'own') || (tab === 'settings' && !kind));
  const missing = $derived((fromDraft && !draft) || (fromEngine && !details) || (tab === 'log' && !log));
  // An app of the list: what the list sets. An older system does not know folders of the person.
  const fixed = $derived((details?.mounts ?? []).filter((m) => !view?.folders?.some((f) => f.inside === m.path)));

  async function fill(again = false): Promise<void> {
    if (reading || (!missing && !again)) return;
    reading = true;
    error = null;
    // What was read stays, and with it what was typed.
    if (fromDraft && !draft) await readSettings();
    if (!error && (!fromDraft || draft) && fromEngine && (!details || again)) await readDetails();
    if (!error && tab === 'log' && details) await readLog(lines);
    reading = false;
  }

  async function open(to: AppTab): Promise<void> {
    tab = to;
    error = null;
    while (reading && tab === to) await new Promise((r) => setTimeout(r, 50));
    if (tab === to) await fill();
  }

  onMount(() => {
    // The tab that was asked for is read before the sizes, which can take long.
    if (start !== 'overview') void fill();
    if (engine !== 'podman') return;
    void queued(() => fetchContainerSizes(plugin)).then((r) => {
      if (r.ok) size = r.value.find((s) => s.id === row.id) ?? null;
      measuring = false;
    });
  });

  async function onKey(event: KeyboardEvent): Promise<void> {
    const at = tabs.findIndex((x) => x.id === tab);
    const to = { ArrowRight: (at + 1) % tabs.length, ArrowLeft: (at + tabs.length - 1) % tabs.length, Home: 0, End: tabs.length - 1 }[event.key];
    if (to === undefined) return;
    event.preventDefault();
    void open(tabs[to]!.id);
    await tick();
    document.getElementById(`${id}-tab-${tabs[to]!.id}`)?.focus();
  }

  const wrong = $derived(draft && kind ? draftProblems(draft, kind, view?.locked, fixedPaths(fixed)) : null);
  const changed = $derived(draft !== null && JSON.stringify(draft) !== first);
  const savable = $derived(changed && !!wrong && !wrong.ports && !wrong.host && !wrong.folders && !wrong.args && !wrong.env);
  // A tab with a mistake is marked: the button to save is the same on all of them.
  const faulty = $derived<Partial<Record<AppTab, boolean>>>(changed && wrong ? { settings: wrong.ports || wrong.host, folders: wrong.folders, variables: !!wrong.env || wrong.args } : {});

  async function save(): Promise<void> {
    if (!draft || !savable || saving || (await auth?.confirm()) === false) return;
    saving = true;
    error = null;
    const wanted = $state.snapshot(draft) as AppDraft;
    if (view) error = await queued(() => onsave(changeOfApp(wanted, view!)));
    else if (own) {
      const { spec, place } = $state.snapshot(own) as { spec: OwnSpec; place: string };
      // The root side checks the description and makes the plan; only that plan runs.
      const plan = await read(() => planOwn(specOfOwn(wanted, spec), place));
      if (plan) error = await queued(() => onplan(plan, spec.name));
    }
    saving = false;
  }
  function discard(): void {
    draft = JSON.parse(first) as AppDraft;
    error = null;
  }

  const stepKeys = { start: 'cntStart', stop: 'cntStop', restart: 'cntRestart' } as const;
  const steps = $derived<ContainerStep[]>(running ? ['stop', 'restart'] : ['start']);

  const ports = $derived<KeyValueItem[]>([
    ...(details?.ports ?? []).map((p) => ({ label: `${p.port}/${p.proto.toUpperCase()}`, value: p.host ? fmt('appsPortAt', { port: String(p.host) }) : t.appsPortClosed, mono: true })),
    ...(details?.ports?.length ? [] : [{ label: t.appsPorts, value: t.appsNone }]),
  ]);
  const limits = $derived<KeyValueItem[]>([
    { label: t.appsMemoryLimit, value: details?.memory_limit_kib ? formatBytes(details.memory_limit_kib * 1024) : t.appsNone, mono: true },
    ...(details?.memory_kib ? [{ label: t.appsMemoryNow, value: formatBytes(details.memory_kib * 1024), mono: true }] : []),
  ]);
</script>

<Dialog {id} title={name} {onclose} busy={saving} wide>
  {#snippet mark()}<AppMark template={row.template} {name} />{/snippet}
  {#snippet aside()}
    <Badge tone={running ? 'success' : 'warning'}>{stateText}</Badge>
    {#if row.own}<Badge tone="neutral">{t.ownMark}</Badge>{/if}
    {#if verified && row.template}
      <p class="help" data-testid="apps-tested">{#if listed && verified.apps[listed]}<Badge tone="success">{t.appsVerified}</Badge>{/if} {testedText(verified, listed)}</p>
    {/if}
  {/snippet}

  <div class="areas" role="tablist" tabindex="-1" aria-label={name} onkeydown={(e) => void onKey(e)}>
    {#each tabs as x (x.id)}
      <button type="button" role="tab" id="{id}-tab-{x.id}" aria-selected={tab === x.id} aria-controls="{id}-panel" tabindex={tab === x.id ? 0 : -1} disabled={saving} onclick={() => void open(x.id)} data-testid="apps-tab-{x.id}">
        {x.label}{#if faulty[x.id]}<span class="fault"><span class="visually-hidden">{t.appsTabFault}</span></span>{/if}
      </button>
    {/each}
  </div>

  <div class="panel" role="tabpanel" id="{id}-panel" aria-labelledby="{id}-tab-{tab}">
    {#if tab === 'overview'}
      <AppOverview {engine} {row} {size} {measuring} address={row.port ? address(row.port, row.template) : null} {checked} {searching} {searched} {onsearch} {onupdate} {onauto} {onprevious} />
    {:else if missing}
      {#if reading}
        <p class="help" role="status">{t.appsTabReading}</p>
      {:else if !error}
        <!-- The password was not given: nothing is shown until it is. -->
        <div class="locked">
          <p class="help">{t.appsTabLocked}</p>
          <button type="button" onclick={() => void fill()} data-testid="apps-tab-unlock">{t.appsTabUnlock}</button>
        </div>
      {:else}
        <button type="button" onclick={() => void fill()} data-testid="apps-tab-again">{t.appsReload}</button>
      {/if}
    {:else if tab === 'log'}
      <AppLog {details} {log} {lines} busy={reading} onread={(n) => { lines = n; void fill(true); }} />
    {:else if tab === 'folders'}
      {#if kind === 'own' && draft}
        <AppFolders bind:draft place={own?.place} disabled={saving} errorText={(code) => errorText(code, true)} />
      {:else if draft && gives && view?.folders}
        <AppFolders bind:draft mounts={fixed} listed disabled={saving} errorText={(code) => errorText(code, true)} />
      {:else}
        <AppFolders mounts={details?.mounts} listed={!!template} disabled={false} errorText={(code) => errorText(code, false)} />
      {/if}
    {:else if draft && wrong && tab === 'settings'}
      <AppFields bind:draft {view} {name} fixedPorts={template ? appTemplate(template).ports : []} {wrong} disabled={saving} />
    {:else if draft && wrong && tab === 'variables'}
      <AppVariables bind:draft own={kind === 'own'} problem={wrong.env} disabled={saving} />
    {:else}
      <div class="columns">
        <section>
          <h3 class="overline">{t.appsPorts}</h3>
          <KeyValueList lined items={ports} />
        </section>
        <section>
          <h3 class="overline">{t.appsOperation}</h3>
          <KeyValueList lined items={limits} />
        </section>
      </div>
      {#if !row.template && !row.own}<p class="help">{t.appsViewOnly}</p>{/if}
    {/if}
  </div>

  {#if error}<p class="error" role="alert" data-testid="apps-details-error">{error}</p>{/if}
  {#if changed}
    <AdminField bind:this={auth} />
  {/if}
  <div class="foot">
    {#if changed}
      <p class="help note">{t.appsSettingsNote}</p>
    {:else}
      <span class="steps">
        {#if onstep}
          {#each steps as step (step)}
            <button type="button" onclick={() => onstep(step)} data-testid="apps-details-{step}">{t[stepKeys[step]]}</button>
          {/each}
        {/if}
        {#if onremove}<button type="button" onclick={onremove} data-testid="apps-details-remove">{t.appsRemove}</button>{/if}
      </span>
    {/if}
    <span class="steps">
      {#if changed}
        <button type="button" disabled={saving} onclick={discard} data-testid="apps-set-discard">{t.appsDiscard}</button>
        <button type="button" class="primary" disabled={!savable || saving || working} onclick={() => void save()} data-testid="apps-set-save">{t.appsSettingsSave}</button>
      {:else}
        <button type="button" onclick={onclose} data-testid="apps-details-close">{t.appsDetailClose}</button>
        {#if row.port && running}
          <a class="open-button" href={address(row.port, row.template)} target="_blank" rel="noopener noreferrer" data-testid="apps-details-open">{t.appsOpen}</a>
        {/if}
      {/if}
    </span>
  </div>
</Dialog>

<style>
  /* One height for every tab, so that neither the tabs nor the buttons move. */
  .panel {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    min-width: 0;
    height: clamp(16rem, calc(100dvh - 21rem), 24rem);
    padding-block: var(--space-1);
    /* Room for the focus ring, which the scrolled area would cut. */
    padding-inline: var(--space-1);
    margin-inline: calc(-1 * var(--space-1));
    overflow-y: auto;
  }

  .columns {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr));
    gap: var(--space-4) var(--space-6);
  }

  .overline {
    padding-bottom: var(--space-1);
    border-bottom: 1px solid var(--color-border);
  }

  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .locked {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
  }

  .fault {
    width: 0.5rem;
    height: 0.5rem;
    margin-inline-start: var(--space-2);
    background: var(--color-critical-fg);
    border-radius: var(--radius-full);
  }

  .error {
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
  }

  .foot,
  .steps {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .foot {
    justify-content: space-between;
    padding-top: var(--space-3);
    border-top: 1px solid var(--color-border);
  }

  /* Takes the place of the steps, so that the window keeps its height. */
  .note {
    flex: 1 1 20rem;
  }

  /* Phone: the sheet itself scrolls. */
  @media (max-width: 39.999rem) {
    .panel {
      height: auto;
      min-height: 16rem;
      overflow: visible;
    }
  }
</style>
