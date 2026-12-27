<script lang="ts">
  import { onMount } from 'svelte';
  import AdminDialog from '../components/AdminDialog.svelte';
  import Badge from '../components/Badge.svelte';
  import DeviceName from '../components/DeviceName.svelte';
  import KeyValueList from '../components/KeyValueList.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import StepLine from '../components/StepLine.svelte';
  import UserChoice from '../components/UserChoice.svelte';
  import { fetchDevice, type Device } from '../lib/device';
  import { userLink } from '../lib/hardwareUser.svelte';
  import { has, msg, t } from '../lib/i18n';
  import { fetchMetrics } from '../lib/metrics';
  import { onboardingSteps } from '../lib/onboardingSteps';
  import { loadPlugins, pluginName, ptext, type PluginsOverview } from '../lib/plugins.svelte';
  import { requestRouteFocus } from '../lib/routeFocus';
  import { fetchSettings, lanUrl, type SettingsView } from '../lib/settings';
  import { tierTone } from '../lib/ui';

  // Steps 2 to 6 of the first start (ORB-ONB-001). Step 1 is the page Setup.
  // Everything here only reads, except the user of the hardware (ORB-ONB-007)
  // and the device name (ORB-ONB-006, ONB2), which the person can choose and
  // change; nothing is installed or switched.
  let { onLeave }: { onLeave: () => void } = $props();

  /** undefined while loading, null when it could not be read. */
  let settings = $state<SettingsView | null | undefined>(undefined);
  let device = $state<Device | null | undefined>(undefined);
  let hostname = $state<string | null | undefined>(undefined);
  let overview = $state<PluginsOverview | null | undefined>(undefined);

  let step = $state(1);
  const names = $derived(onboardingSteps());
  const title = $derived(step === 5 ? t.onbDoneTitle : names[step]!);
  // The plugins that fit this device; an unavailable one is not offered here.
  const fitting = $derived(overview?.plugins.filter((p) => p.state !== 'unavailable') ?? []);

  // The step Benutzer still offers a choice: going on is the third one, "later".
  const noUser = $derived(step === 1 && userLink()?.reason === '' && userLink()?.name === '');

  function go(to: number): void {
    // The heading of the new step takes the focus, so that it is announced.
    requestRouteFocus();
    step = to;
    // A name that waits: its seconds left are the service's, not those of the first visit.
    if (to === 3 && settings?.pending?.kind === 'hostname') readSettings();
  }

  function readSettings(): void {
    void fetchSettings().then((r) => {
      // What is shown stays when the state cannot be read again.
      if (r.ok) settings = r.value;
      else settings ??= null;
    });
  }

  // Before the header of the first step is mounted.
  requestRouteFocus();

  onMount(() => {
    readSettings();
    void fetchDevice().then((r) => (device = r.ok ? r.device : null));
    void fetchMetrics().then((r) => (hostname = r.ok ? r.metrics.hostname : null));
    void loadPlugins(true).then((o) => (overview = o));
  });
</script>

{#snippet pending(value: unknown)}
  {#if value === undefined}
    <p role="status">{t.onbLoading}</p>
  {:else}
    <p role="alert">{t.onbError}</p>
  {/if}
{/snippet}

<!-- The assistant is outside AppShell, which has this dialog for the pages. -->
<AdminDialog />

<div data-testid="onboarding">
  <StepLine label={t.onbStepsLabel} steps={names} current={step} />
  {#key step}
    <PageHeader {title} />
  {/key}
  <div class="stack">
    {#if step === 1}
      <UserChoice />
      {#if noUser}<p class="secondary" data-testid="onb-user-later">{t.onbUserLater}</p>{/if}
    {:else if step === 2}
      {#if settings}
        {#if settings.lan === 'off'}
          <p data-testid="onb-access">{t.onbLanOff}</p>
        {:else}
          <div data-testid="onb-access">
            {#if settings.addresses.length > 0}
              <p>{t.onbLanOn}</p>
              <ul class="plain">
                {#each settings.addresses as a (a)}<li><code>{lanUrl(a)}</code></li>{/each}
              </ul>
            {:else}
              <p>{t.onbLanOnNoAddress}</p>
            {/if}
          </div>
        {/if}
      {:else}
        {@render pending(settings)}
      {/if}
      <p><a href="#/network/settings">{t.onbSettingsLink}</a></p>
    {:else if step === 3}
      {#if settings?.hostname}
        <DeviceName view={{ ...settings, hostname: settings.hostname }} onview={(v) => (settings = v)} onreload={readSettings} />
      {:else}
        <KeyValueList items={[{ label: t.onbDeviceName, value: hostname ?? null, placeholder: hostname === undefined ? t.onbLoading : t.unknownValue, testid: 'onb-hostname' }]} />
      {/if}
      {#if device}
        <KeyValueList
          items={[
            { label: t.onbModel, value: device.hardware.model, placeholder: t.unknownValue },
            { label: t.onbOs, value: device.os.pretty_name, placeholder: t.unknownValue },
          ]}
        />
        <div data-testid="onb-support">
          <p class="support"><span>{t.onbSupport}</span> <Badge tone={tierTone(device.support.tier)}>{msg('tier.' + device.support.tier)}</Badge></p>
          <p class="secondary">{msg(device.support.explanation_key)}</p>
          {#if device.support.tier === 'generic'}<p class="secondary" data-testid="onb-generic">{t.onbGeneric}</p>{/if}
        </div>
      {:else}
        {@render pending(device)}
      {/if}
      <p><a href="#/hardware">{t.onbHardwareLink}</a></p>
    {:else if step === 4}
      {#if overview}
        {#if overview.system === 'disabled'}
          <p role="alert">{t.plgDisabled}</p>
        {:else if fitting.length > 0}
          <ul class="plain plugins">
            {#each fitting as p (p.id)}
              <li data-testid="onb-plugin-{p.id}">
                <p class="support"><strong>{pluginName(p)}</strong> <Badge>{has('plgState.' + p.state) ? msg('plgState.' + p.state) : p.state}</Badge></p>
                <p class="secondary">{ptext(p, p.summary_key)}</p>
              </li>
            {/each}
          </ul>
          <p><a href="#/plugins">{t.onbPluginsLink}</a></p>
        {:else if overview.system === 'ok'}
          <p data-testid="onb-no-plugin">{t.plgNone}</p>
        {:else}
          <p role="alert">{t.plgUnreachable}</p>
        {/if}
      {:else}
        {@render pending(overview)}
      {/if}
    {/if}

    <div class="actions">
      {#if step === 5}
        <button type="button" class="primary" onclick={onLeave}>{t.onbToDashboard}</button>
      {:else}
        <button type="button" class="skip" onclick={onLeave}>{t.onbSkip}</button>
        {#if step > 1}<button type="button" onclick={() => go(step - 1)}>{t.onbBack}</button>{/if}
        <button type="button" class="primary" onclick={() => go(step + 1)}>{noUser ? t.onbNextNoUser : t.onbNext}</button>
      {/if}
    </div>
  </div>
</div>

<style>
  .plain {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .plugins {
    display: grid;
    gap: var(--space-3);
  }

  code {
    overflow-wrap: anywhere;
  }

  .secondary {
    color: var(--color-text-secondary);
  }

  .support {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: var(--space-1) var(--space-3);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  .skip {
    margin-inline-end: auto;
  }
</style>
