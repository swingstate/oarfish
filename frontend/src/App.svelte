<script lang="ts">
  import { reloadIfNewVersion, updatedSinceStarted } from './lib/version';
  import { onMount } from 'svelte';
  import AppShell from './components/AppShell.svelte';
  import AuthShell from './components/AuthShell.svelte';
  import EmptyState from './components/EmptyState.svelte';
  import UpdateNotice from './components/UpdateNotice.svelte';
  import UserMenu from './components/UserMenu.svelte';
  import Lazy from './components/plugin/Lazy.svelte';
  import Login from './pages/Login.svelte';
  import Onboarding from './pages/Onboarding.svelte';
  import Network from './pages/Network.svelte';
  import PowerStatus from './pages/PowerStatus.svelte';
  import Setup from './pages/Setup.svelte';
  import { parseSectionHash } from './lib/connectivity';
  import { requestRouteFocus } from './lib/routeFocus';
  import { takeSetupToken } from './lib/setupLink';
  import { t } from './lib/i18n';
  import { displayName } from './lib/profile.svelte';
  import { fetchSession, logout, onSessionLost, sessionUser, type SessionInfo } from './lib/session';
  import { forgetBackupState, loadBackupState } from './lib/backupState.svelte';
  import { filesAvailable, forgetFiles, loadFilesAvailable } from './lib/files.svelte';
  import { onPowerAccepted, type PowerAction, type PowerHost } from './lib/power';
  import type { NavItem } from './lib/ui';
  import More from './pages/More.svelte';
  import { MORE_HREF, phoneTabs } from './lib/phoneNav';
  import { appsPage, backupPage, contributions, forgetPlugins, loadPlugins, parsePluginHash, pluginName, pluginsOverview } from './lib/plugins.svelte';
  import { routeFromHash, routes } from './routes';

  // Nothing of the app is shown before the session state is known (ADR 0009):
  // first "checking", then setup, login or the app.
  type Phase = 'checking' | 'unreachable' | 'setup' | 'login' | 'onboarding' | 'app';
  // The fragment of a setup link leaves the address bar at once (ADR 0012 N4).
  const linkToken = takeSetupToken();
  let phase = $state<Phase>('checking');
  let loginNotice = $state<'expired' | 'loggedOut' | null>(null);
  let username = $state('');
  let loggingOut = $state(false);
  // Set when the account was created in this browser session: the steps after
  // it are shown once and kept in memory only, so a reload leads to the
  // Dashboard (ONB1).
  let firstStart = false;
  // The page of the plugin Files is a page of the core (contract C-8).
  const currentHash = (): string => (parsePluginHash(location.hash)?.id === 'files' ? '#/files' : location.hash);
  let hash = $state(currentHash());
  // After an accepted reboot or shutdown (ADR 0011 B6) the status view replaces
  // the shell for good: no navigation, no page and no request except /healthz.
  let power = $state<PowerAction | null>(null);
  let powerOf = $state<PowerHost | null>(null);

  function enter(session: SessionInfo): void {
    if (session.state === 'authenticated') {
      username = session.username ?? '';
      phase = firstStart ? 'onboarding' : 'app';
      // From memory: this starts no plugin (ADR 0015 P6).
      void loadPlugins();
      void loadFilesAvailable();
    } else {
      firstStart = false;
      phase = session.state === 'setup_required' ? 'setup' : 'login';
    }
  }

  async function check(): Promise<void> {
    phase = 'checking';
    const result = await fetchSession();
    if (!result.ok) {
      phase = 'unreachable';
      return;
    }
    enter(result.session);
  }

  async function authenticated(session: SessionInfo | null): Promise<void> {
    loginNotice = null;
    if (await updatedSinceStarted()) {
      // After an update the person lands on the Dashboard, on the new page.
      history.replaceState(null, '', location.pathname + location.search + '#/');
      hash = '#/';
      if ((await reloadIfNewVersion()).kind === 'reload') return;
    }
    if (session) enter(session);
    else await check();
  }

  function accountCreated(session: SessionInfo | null): void {
    firstStart = true;
    history.replaceState(null, '', location.pathname + location.search + '#/');
    hash = '#/';
    void authenticated(session);
  }

  function leaveFirstStart(): void {
    requestRouteFocus();
    firstStart = false;
    phase = 'app';
  }

  async function signOut(): Promise<void> {
    loggingOut = true;
    await logout();
    loggingOut = false;
    loginNotice = 'loggedOut';
    username = '';
    forgetPlugins();
    forgetFiles();
    phase = 'login';
  }

  onMount(() => {
    const onHash = () => {
      if (currentHash() === hash) return;
      requestRouteFocus();
      hash = currentHash();
      // A link of the first start leads into the app.
      if (phase === 'onboarding') leaveFirstStart();
    };
    window.addEventListener('hashchange', onHash);
    // A 401 from any request, or the end of the event stream's session, comes
    // back here once; the page that saw it is unmounted with the app.
    const stop = onSessionLost((reason) => {
      username = '';
      firstStart = false;
      forgetPlugins();
      forgetFiles();
      if (reason === 'setup_required') {
        phase = 'setup';
      } else {
        loginNotice = 'expired';
        phase = 'login';
      }
    });
    const stopPower = onPowerAccepted((action, host) => {
      powerOf = host;
      power = action;
    });
    void check();
    return () => {
      window.removeEventListener('hashchange', onHash);
      stop();
      stopPower();
    };
  });

  // The page "Erweiterungen" exists only while a plugin fits this device
  // (specification 7.2); a plugin's page only while the plugin is active
  // (contract 2.1). An address of a page that does not exist shows the first page.
  const anyPlugin = $derived(pluginsOverview()?.any_available === true);
  const coreRoutes = $derived(routes.filter((r) => (r.id !== 'plugins' || anyPlugin) && (r.id !== 'files' || filesAvailable())));
  const pluginView = $derived.by(() => {
    const target = parsePluginHash(hash);
    if (!target) return null;
    const found = target.id === 'containers' ? appsPage() : contributions('page', (c) => c.view !== undefined).find(({ plugin }) => plugin.id === target.id);
    return found ? { plugin: found.plugin, view: target.view } : null;
  });
  // #/network/<id> opens the page Netzwerk with the tab of that plugin (D-C156).
  const sectionId = $derived(pluginView ? null : parseSectionHash(hash));
  const route = $derived(sectionId ? routes.find((r) => r.id === 'network')! : routeFromHash(hash, coreRoutes));

  // A derived list: the labels follow the chosen language. The menu is flat
  // (D-C135): the core pages, and Apps (D-C141).
  // The plugins with an entry of their own: Apps (D-C141) and Sicherung, while they run.
  const apps = $derived(appsPage());
  const backup = $derived(backupPage());
  // The notice "not saved yet" is asked again with every page.
  $effect(() => {
    void hash;
    if (phase === 'app' && backup) void loadBackupState();
    else forgetBackupState();
  });
  const items = $derived.by<NavItem[]>(() => {
    const list: NavItem[] = coreRoutes.filter((r) => r.nav !== false).map((r) => ({ id: r.id, href: r.path, label: t[r.labelKey], icon: r.icon }));
    if (apps) {
      const at = list.findIndex((i) => i.id === 'storage');
      list.splice(at < 0 ? list.length : at, 0, { id: 'apps', href: `#/x/containers/${apps.c.view}`, label: pluginName(apps.plugin), icon: 'apps' });
    }
    if (backup) {
      const at = list.findIndex((i) => i.id === 'storage');
      list.splice(at < 0 ? list.length : at + 1, 0, { id: 'backup', href: `#/x/backup/${backup.c.view}`, label: pluginName(backup.plugin), icon: 'archive' });
    }
    return list;
  });
  // A plugin's page is reached from Erweiterungen, which stays the current entry.
  const currentId = $derived(
    pluginView ? (apps && pluginView.plugin.id === 'containers' ? 'apps' : backup && pluginView.plugin.id === 'backup' ? 'backup' : 'plugins') : route.id,
  );
  const accountRoute = routes.find((r) => r.id === 'account')!;
  // Where "back" leads on a phone: a plugin's own page to Erweiterungen, every page without a tab to "Mehr".
  const back = $derived(
    route.id === 'more' && !pluginView ? undefined : currentId === 'plugins' && pluginView ? '#/plugins' : phoneTabs(items).some((i) => i.id === currentId) ? undefined : MORE_HREF,
  );

  const title = $derived(
    power === 'reboot'
      ? t.pwrStatusReboot
      : power === 'poweroff'
        ? t.pwrStatusPoweroff
        : phase === 'app'
          ? pluginView
            ? pluginName(pluginView.plugin)
            : t[route.labelKey]
          : phase === 'setup' || phase === 'onboarding'
            ? t.setupTitle
            : phase === 'login'
              ? t.loginTitle
              : t.brandName,
  );
  $effect(() => {
    document.title = power !== null || phase === 'app' || phase === 'setup' || phase === 'onboarding' || phase === 'login' ? `${title} · ${t.brandName}` : t.brandName;
  });
</script>

{#if power !== null && powerOf !== null}
  <AuthShell>
    <PowerStatus action={power} host={powerOf} />
  </AuthShell>
{:else if phase === 'app'}
  <!-- Loaded once per opening of the app; the header strip of the page shows it. -->
  <UpdateNotice part="load" />
  <AppShell {items} current={currentId} {back}>
    {#snippet account()}
      <UserMenu username={displayName() || username || (sessionUser() ?? '')} accountHref={accountRoute.path} current={route.id === 'account'} onLogout={signOut} busy={loggingOut} />
    {/snippet}
    {#snippet notice()}<UpdateNotice part="show" />{/snippet}
    {#if pluginView && backup && pluginView.plugin.id === 'backup'}
      <Lazy name="BackupPage" title={pluginName(backup.plugin)} props={{ title: pluginName(backup.plugin) }} />
    {:else if pluginView && pluginView.plugin.id === 'monitor'}
      <!-- The page of the plugin Überwachung is a compiled core page (contract
           table C-8): the core renders it, no plugin process runs for it. -->
      {#key pluginView.plugin.id}
        <Lazy name="MonitorPage" title={pluginName(pluginView.plugin)} props={{ plugin: pluginView.plugin, view: pluginView.view }} />
      {/key}
    {:else if pluginView}
      {#key pluginView.plugin.id}
        <Lazy name="PluginPage" title={pluginName(pluginView.plugin)} props={{ plugin: pluginView.plugin, view: pluginView.view }} />
      {/key}
    {:else if route.id === 'network'}
      <Network section={sectionId} />
    {:else if route.id === 'more'}
      <More {items} username={displayName() || username || (sessionUser() ?? '')} accountHref={accountRoute.path} />
    {:else}
      <route.component />
    {/if}
  </AppShell>
{:else}
  <AuthShell>
    {#if phase === 'setup'}
      <Setup onAuthenticated={accountCreated} {linkToken} />
    {:else if phase === 'onboarding'}
      <Onboarding onLeave={leaveFirstStart} />
    {:else if phase === 'login'}
      <Login notice={loginNotice} onAuthenticated={authenticated} />
    {:else if phase === 'unreachable'}
      <EmptyState icon="warning" tone="warning" title={t.sessionError} description={t.dashboardLoadErrorHint} role="alert">
        <button type="button" onclick={() => void check()}>{t.dashboardRetry}</button>
      </EmptyState>
    {:else}
      <EmptyState icon="clock" title={t.sessionLoading} />
    {/if}
  </AuthShell>
{/if}
