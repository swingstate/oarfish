<script lang="ts">
  import { onMount } from 'svelte';
  import Card from '../components/Card.svelte';
  import FormMessage from '../components/FormMessage.svelte';
  import KeyValueList from '../components/KeyValueList.svelte';
  import LanguageSwitch from '../components/LanguageSwitch.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PluginParts from '../components/plugin/PluginParts.svelte';
  import AdminTimeCard from '../components/AdminTimeCard.svelte';
  import TrashCard from '../components/TrashCard.svelte';
  import ThemeChoice from '../components/ThemeChoice.svelte';
  import Switch from '../components/Switch.svelte';
  import Update from './Update.svelte';
  import { formatDateTime } from '../lib/format';
  import { t } from '../lib/i18n';
  import { fetchAbout, fetchSettings, setUpdateNotice, type About, type SettingsView } from '../lib/settings';
  import { settingsErrorText } from '../lib/settingsErrors';
  import type { KeyValueItem } from '../lib/ui';
  import { SETTINGS_GENERAL_HASH, SETTINGS_UPDATE_HASH, settingsArea } from '../lib/settingsArea';
  import { askUpdateNotice, clearUpdateNotice } from '../lib/updateNotice.svelte';

  // SET1 (docs/UI.md, "Settings page"). The settings of the network side are
  // on the page Netzwerk (D-C171); here stay the look, the administration mode,
  // About and the switch of the update notice.
  // The area follows the address (D-C135); a click on an area link changes only the fragment.
  let hash = $state(location.hash);
  const area = $derived(settingsArea(hash));
  let phase = $state<'loading' | 'error' | 'ready'>('loading');
  let view = $state<SettingsView | null>(null);
  let about = $state<About | null>(null);
  let aboutFailed = $state(false);

  let noticeMessage = $state<{ text: string; seq: number } | null>(null);
  let seq = 0;
  let alive = true;

  function adopt(v: SettingsView): void {
    view = v;
  }

  // Only the switch of the update notice needs the settings here: without them
  // it is not shown.
  async function load(): Promise<void> {
    const r = await fetchSettings();
    if (alive && r.ok) adopt(r.value);
  }

  async function loadAbout(): Promise<void> {
    const r = await fetchAbout();
    if (!alive) return;
    if (r.ok) about = r.value;
    else aboutFailed = true;
  }

  async function switchNotice(on: boolean): Promise<void> {
    noticeMessage = null;
    const r = await setUpdateNotice(on);
    if (!alive) return;
    if (!r.ok) {
      noticeMessage = { text: settingsErrorText(r.code), seq: ++seq };
      return;
    }
    adopt(r.view);
    if (on) void askUpdateNotice();
    else clearUpdateNotice();
  }

  const aboutItems = $derived<KeyValueItem[]>(
    about
      ? [
          { label: t.setAboutVersion, value: about.version, mono: true },
          { label: t.setAboutBuilt, value: formatDateTime(about.build_date) },
          { label: t.setAboutProfile, value: about.board_profile || null, mono: true },
        ]
      : [],
  );
  const buildItems = $derived<KeyValueItem[]>(
    about
      ? [
          { label: t.setAboutArch, value: about.architecture || null, mono: true },
          { label: t.setAboutCommit, value: about.commit, mono: true },
          { label: t.setAboutKeys, value: about.release_keys.join(', ') || null, mono: true, testid: 'about-keys' },
        ]
      : [],
  );

  onMount(() => {
    void load();
    void loadAbout();
    return () => {
      alive = false;
    };
  });
</script>

{#snippet updateHint()}
  {#if view}
    <div id="update-notice">
      <Switch label={t.setNoticeSwitch} checked={view.update_notice === 'on'} onchange={(on) => void switchNotice(on)} />
      <p class="hint">{t.setNoticeHint}</p>
      {#if noticeMessage}
        {#key noticeMessage.seq}<FormMessage tone="critical"><p>{noticeMessage.text}</p></FormMessage>{/key}
      {/if}
    </div>
  {/if}
{/snippet}

<svelte:window onhashchange={() => (hash = location.hash)} />

<PageHeader title={t.settingsTitle} />

<!-- The areas are addresses, so a link to the update area works from anywhere (the update notice). -->
<ul class="areas" aria-label={t.setAreasLabel}>
  <li><a href={SETTINGS_GENERAL_HASH} aria-current={area === 'general' ? 'page' : undefined}>{t.setAreaGeneral}</a></li>
  <li><a href={SETTINGS_UPDATE_HASH} aria-current={area === 'update' ? 'page' : undefined}>{t.setAreaUpdate}</a></li>
</ul>

{#if area === 'update'}
  <Update embedded footer={view ? updateHint : undefined} />
{:else}
<div data-testid="settings-page" class="stack">
  <div class="settings-grid">
    <div class="column">
    <Card id="appearance" title={t.themeHeading} icon="settings">
      <div class="setting">
        <span class="key">{t.setThemeMode}</span>
        <div class="seg"><ThemeChoice /></div>
      </div>
      <div class="setting">
        <span class="key">{t.langLabel}</span>
        <div class="seg"><LanguageSwitch /></div>
      </div>
    </Card>

    <AdminTimeCard />
    <TrashCard />

    </div>

    <div class="column">
    <Card id="about" title={t.setAboutHeading} icon="info">
      {#if about}
        <KeyValueList lined items={aboutItems} />
        <details>
          <summary>{t.technicalDetails}</summary>
          <KeyValueList lined items={buildItems} />
        </details>
      {:else}
        <p class="secondary">{aboutFailed ? t.setAboutError : t.setLoading}</p>
      {/if}
    </Card>
    <PluginParts point="settings.section" />
    </div>
  </div>
</div>
{/if}

<style>
  /* Two columns, as in the design. */
  .areas {
    margin-bottom: var(--space-3);
  }

  .settings-grid {
    display: grid;
    gap: var(--grid-gap);
    grid-template-columns: minmax(0, 1fr);
    align-items: start;
  }

  /* One column: the two column boxes dissolve. */
  .column {
    display: contents;
  }

  /* Two columns that fill up on their own, so that a tall card leaves no gap beside it. */
  @media (min-width: 70rem) {
    .settings-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .settings-grid {
      align-items: stretch;
    }

    /* Both columns end on one line: the last card of the shorter one grows. */
    .column {
      display: flex;
      flex-direction: column;
      gap: var(--grid-gap);
    }

    .column > :global(:last-child) {
      flex: 1 0 auto;
    }
  }

  /* The card's own edge closes its last row. */
  .settings-grid .setting:last-child {
    padding-bottom: 0;
    border-bottom: 0;
  }

  /* One setting: its name, its value, its state or control. */
  .setting {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1) var(--space-4);
    padding-bottom: var(--space-2);
    font-size: var(--text-sm);
    border-bottom: 1px solid var(--color-border);
  }

  .key {
    flex: 0 0 8.75rem;
    color: var(--color-text-secondary);
  }

  .seg {
    flex: 1 1 15rem;
  }

  /* One track with the chosen entry raised. The buttons and their state stay as they are. */
  .seg :global([role='group']) {
    display: flex;
    gap: 2px;
    padding: 3px;
    background: var(--color-surface-muted);
    border-radius: var(--radius-full);
  }

  .seg :global(button) {
    /* As wide as its word at least: equal shares cut the longest one. */
    flex: 1 0 auto;
    border-color: transparent;
    background: transparent;
    border-radius: var(--radius-full);
    box-shadow: none;
  }

  .seg :global(button[aria-pressed='true']) {
    color: var(--color-text);
    background: var(--color-surface);
    border-color: var(--color-border-strong);
  }

  .secondary {
    color: var(--color-text-secondary);
  }
</style>
