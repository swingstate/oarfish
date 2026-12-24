<script lang="ts">
  import { onMount } from 'svelte';
  import AppShell from './components/AppShell.svelte';
  import AuthShell from './components/AuthShell.svelte';
  import EmptyState from './components/EmptyState.svelte';
  import UpdateNotice from './components/UpdateNotice.svelte';
  import UserMenu from './components/UserMenu.svelte';
  import Lazy from './components/plugin/Lazy.svelte';
  import Login from './pages/Login.svelte';
  import Onboarding from './pages/Onboarding.svelte';
  import NetworkSection from './pages/NetworkSection.svelte';
  import PowerStatus from './pages/PowerStatus.svelte';
  import Setup from './pages/Setup.svelte';
  import { parseSectionHash } from './lib/connectivity';
  import { requestRouteFocus } from './lib/routeFocus';
  import { takeSetupToken } from './lib/setupLink';
  import { t } from './lib/i18n';
  import { fetchSession, logout, onSessionLost, sessionUser, type SessionInfo } from './lib/session';
  import { filesAvailable, forgetFiles, loadFilesAvailable } from './lib/files.svelte';
  import { onPowerAccepted, type PowerAction } from './lib/power';
  import type { NavItem } from './lib/ui';
  import { contributions, forgetPlugins, loadPlugins, parsePluginHash, pluginName, pluginsOverview } from './lib/plugins.svelte';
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
  let hash = $state(location.hash);
  // After an accepted reboot or shutdown (ADR 0011 B6) the status view replaces
  // the shell for good: no navigation, no page and no request except /healthz.
  let power = $state<PowerAction | null>(null);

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

  function authenticated(session: SessionInfo | null): void {
    loginNotice = null;
    if (session) enter(session);
    else void check();
  }

  function accountCreated(session: SessionInfo | null): void {
    firstStart = true;
    history.replaceState(null, '', location.pathname + location.search + '#/');
    hash = '#/';
    authenticated(session);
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
      if (location.hash === hash) return;
      requestRouteFocus();
      hash = location.hash;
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
    const stopPower = onPowerAccepted((action) => (power = action));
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
    const found = contributions('page', (c) => c.view !== undefined).find(({ plugin }) => plugin.id === target.id);
    return found ? { plugin: found.plugin, view: target.view } : null;
  });
  // The sub-page of a plugin's section on the page Netzwerk (D-C132): part of that page.
  const sectionId = $derived(pluginView ? null : parseSectionHash(hash));
  const sectionPlugin = $derived(sectionId ? (pluginsOverview()?.plugins.find((p) => p.id === sectionId) ?? null) : null);
  const route = $derived(sectionId ? routes.find((r) => r.id === 'network')! : routeFromHash(hash, coreRoutes));

  // A derived list: the labels follow the chosen language. The menu is flat
  // (D-C135): the core pages, and Apps (D-C141).
  // The one plugin with an entry of its own: Apps, while the plugin is active (D-C141).
  const apps = $derived(contributions('page', (c) => c.view !== undefined).find(({ plugin }) => plugin.id === 'containers' && plugin.state === 'active'));
  const items = $derived.by<NavItem[]>(() => {
    const list: NavItem[] = coreRoutes.filter((r) => r.nav !== false).map((r) => ({ id: r.id, href: r.path, label: t[r.labelKey], icon: r.icon }));
    if (apps) {
      const at = list.findIndex((i) => i.id === 'storage');
      list.splice(at < 0 ? list.length : at, 0, { id: 'apps', href: `#/x/containers/${apps.c.view}`, label: pluginName(apps.plugin), icon: 'apps' });
    }
    return list;
  });
  // A plugin's page is reached from Erweiterungen, which stays the current entry.
  const currentId = $derived(pluginView ? (apps && pluginView.plugin.id === 'containers' ? 'apps' : 'plugins') : route.id);
  const accountRoute = routes.find((r) => r.id === 'account')!;

  const title = $derived(
    power === 'reboot'
      ? t.pwrStatusReboot
      : power === 'poweroff'
        ? t.pwrStatusPoweroff
        : phase === 'app'
          ? pluginView
            ? pluginName(pluginView.plugin)
            : sectionPlugin
              ? pluginName(sectionPlugin)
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

{#if power !== null}
  <AuthShell>
    <PowerStatus action={power} />
  </AuthShell>
{:else if phase === 'app'}
  <!-- Loaded once per opening of the app; the header strip of the page shows it. -->
  <UpdateNotice part="load" />
  <AppShell {items} current={currentId}>
    {#snippet account()}
      <UserMenu username={username || (sessionUser() ?? '')} accountHref={accountRoute.path} current={route.id === 'account'} onLogout={signOut} busy={loggingOut} />
    {/snippet}
    {#snippet notice()}<UpdateNotice part="show" />{/snippet}
    {#if pluginView}
      {#key pluginView.plugin.id}
        <Lazy name="PluginPage" title={pluginName(pluginView.plugin)} props={{ plugin: pluginView.plugin, view: pluginView.view }} />
      {/key}
    {:else if sectionId}
      {#key sectionId}<NetworkSection id={sectionId} />{/key}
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
