<script lang="ts">
  import { setContext, type Snippet } from 'svelte';
  import { t } from '../lib/i18n';
  import { isPhone } from '../lib/phone.svelte';
  import { MORE_HREF, MORE_ID, phoneTabs } from '../lib/phoneNav';
  import { SHELL_HEADER, type ShellHeader } from '../lib/shellHeader';
  import type { NavItem } from '../lib/ui';
  import AdminBar from './AdminBar.svelte';
  import AdminDialog from './AdminDialog.svelte';
  import BrandMark from './BrandMark.svelte';
  import Icon from './Icon.svelte';
  import InstallHint from './InstallHint.svelte';
  import VersionLine from './VersionLine.svelte';

  interface Props {
    /** Navigation entries, in order, one flat list. A new page adds one entry to the list, nothing here. */
    items: NavItem[];
    /** The id of the entry whose page is shown. */
    current: string;
    /** The user menu (account and logout), last item of the header strip of the page. */
    account?: Snippet;
    /** The update notice, directly below the header strip. */
    notice?: Snippet;
    children: Snippet;
    /** On a phone, the target of the back link. */
    back?: string;
  }
  let { items, current, account, notice, children, back }: Props = $props();

  // PageHeader renders both; one page header exists at a time, so one user menu.
  setContext<ShellHeader>(SHELL_HEADER, {
    get account() {
      return account;
    },
    get notice() {
      return notice;
    },
    get back() {
      return back;
    },
  });

  let main: HTMLElement | undefined = $state();

  // On a phone the navigation is a tab bar at the bottom (D-C174).
  const tabs = $derived(phoneTabs(items));
  const tabId = $derived(tabs.some((i) => i.id === current) ? current : MORE_ID);

  // The skip link must not change the address: the address is the router.
  function skip(event: MouseEvent): void {
    event.preventDefault();
    main?.focus();
  }
</script>

<a class="skip-link" href="#main" onclick={skip}>{t.skipLink}</a>

<div class="shell">
  {#if isPhone()}
    <header class="phone">
      <AdminBar />
    </header>
  {:else}
    <header>
      <div class="side">
        <a class="brand" href={items[0]?.href ?? '#/'}>
          <BrandMark />
          <span>{t.brandName}</span>
        </a>
        <AdminBar />
        <nav aria-label={t.navLabel}>
          <ul>
            {#each items as item (item.id)}
              <li>
                <a href={item.href} aria-current={item.id === current ? 'page' : undefined}>
                  <Icon name={item.icon} />
                  <span>{item.label}</span>
                </a>
              </li>
            {/each}
          </ul>
        </nav>
        <div class="foot">
          <VersionLine />
        </div>
      </div>
    </header>
  {/if}

  <main id="main" tabindex="-1" bind:this={main}>
    <div class="content">{@render children()}</div>
  </main>
</div>

{#if isPhone()}
  <InstallHint />
  <nav class="tabbar" aria-label={t.navLabel}>
    <ul>
      {#each tabs as item (item.id)}
        <li>
          <a href={item.href} aria-current={item.id === tabId ? 'page' : undefined}>
            <Icon name={item.icon} />
            <span class="truncate">{item.label}</span>
          </a>
        </li>
      {/each}
      <li>
        <a href={MORE_HREF} aria-current={tabId === MORE_ID ? 'page' : undefined}>
          <Icon name="more" />
          <span class="truncate">{t.navMore}</span>
        </a>
      </li>
    </ul>
  </nav>
{/if}

<AdminDialog />

<style>
  .skip-link {
    position: absolute;
    inset-block-start: var(--space-2);
    inset-inline-start: var(--space-2);
    z-index: 10;
    padding: var(--space-2) var(--space-4);
    font-weight: var(--weight-medium);
    color: var(--color-accent-fg);
    background: var(--color-accent);
    border-radius: var(--radius-md);
    /* Out of sight until it has the focus. */
    transform: translateY(-300%);
  }

  .skip-link:focus {
    transform: none;
  }

  .shell {
    display: grid;
    grid-template-columns: var(--sidebar-width) minmax(0, 1fr);
    min-height: 100vh;
  }

  /* The header column is as tall as the page, so its background never ends early. */
  header {
    background: var(--color-panel);
  }

  .side {
    position: sticky;
    inset-block-start: 0;
    display: flex;
    flex-direction: column;
    height: 100vh;
    overflow-y: auto;
    /* env() is 0 except on a notched display in standalone mode, so the desktop
       padding is unchanged there (safe-area insets, viewport-fit=cover). */
    padding-block: max(var(--space-4), env(safe-area-inset-top)) max(var(--space-4), env(safe-area-inset-bottom));
    padding-inline: max(var(--space-3), env(safe-area-inset-left)) max(var(--space-3), env(safe-area-inset-right));
  }

  .brand {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 2.5rem;
    margin-bottom: var(--space-4);
    padding: 0 var(--space-3);
    font-size: var(--text-xl);
    font-weight: var(--weight-bold);
    letter-spacing: -0.02em;
    color: var(--color-text);
    text-decoration: none;
  }

  nav ul {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 2px;
  }

  .foot {
    display: grid;
    gap: var(--space-2);
    margin-top: auto;
    padding: var(--space-4) var(--space-3) 0;
    text-align: center;
  }

  .brand :global(svg) {
    width: 2.25rem;
    height: 2.25rem;
  }

  nav a {
    position: relative;
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-height: 2.375rem;
    padding: var(--space-1) 0.875rem;
    font-weight: var(--weight-medium);
    color: var(--color-text);
    text-decoration: none;
    border-radius: var(--radius-md);
    transition: background-color var(--duration-fast) var(--ease-standard);
  }

  nav a:hover {
    background: var(--color-surface-muted);
  }

  nav a[aria-current='page'] {
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
    font-weight: var(--weight-semibold);
  }

  /* The current entry has a bar besides tint and weight. */
  nav a[aria-current='page']::before {
    content: '';
    position: absolute;
    inset-block: 0.55rem;
    inset-inline-start: 0.25rem;
    width: 3px;
    border-radius: var(--radius-full);
    background: var(--color-accent);
  }

  main {
    min-width: 0;
    padding-block: var(--space-4) max(var(--space-4), env(safe-area-inset-bottom));
    padding-inline: max(var(--space-7), env(safe-area-inset-left)) max(var(--space-7), env(safe-area-inset-right));
  }

  main:focus {
    outline: none;
  }

  /* The content is centred in the space next to the sidebar and at most --content-max wide. The header strip
     (title, connection indicator, user menu) is as wide as the window: the title starts where the content
     starts, the indicator and the user menu sit at the top right edge. */
  .content > :global(*) {
    max-width: var(--content-max);
    margin-inline: auto;
  }

  .content > :global(.page-header) {
    max-width: none;
    margin-inline: 0;
    padding-inline-start: max(0px, calc((100% - var(--content-max)) / 2));
  }

  /* A narrower window gets a narrower sidebar and less air at the sides. */
  @media (min-width: 60rem) and (max-width: 85rem) {
    .shell {
      grid-template-columns: 14rem minmax(0, 1fr);
    }

    main {
      padding-inline: var(--space-6);
    }
  }

  /* Below 60rem the sidebar becomes a top bar: the brand, the administration mode and the version in one
     line, below it the entries without their icons, in one row where they fit. */
  @media (max-width: 59.999rem) {
    .shell {
      display: block;
    }

    header {
      border-block-end: 1px solid var(--color-border);
    }

    .side {
      position: static;
      height: auto;
      overflow: visible;
      flex-direction: row;
      flex-wrap: wrap;
      align-items: center;
      gap: 0 var(--space-4);
      padding-block: max(var(--space-1), env(safe-area-inset-top)) var(--space-1);
      padding-inline: max(var(--space-4), env(safe-area-inset-left)) max(var(--space-4), env(safe-area-inset-right));
    }

    .side > :global(.admin) {
      margin-bottom: 0;
    }

    .brand {
      margin-bottom: 0;
      padding: 0;
    }

    nav {
      flex: 0 0 100%;
      order: 1;
      /* The words start where the brand starts. */
      margin-inline: -0.625rem;
    }

    nav ul {
      display: flex;
      flex-wrap: wrap;
      gap: 0;
    }

    nav a {
      min-height: 2.25rem;
      padding-inline: 0.625rem;
      font-size: var(--text-sm);
    }

    nav a :global(svg) {
      display: none;
    }

    /* The version line sits at the right of the top bar. */
    .foot {
      gap: var(--space-1);
      margin-top: 0;
      margin-inline-start: auto;
      padding: 0;
    }

    nav a[aria-current='page']::before {
      inset-block: auto 0.2rem;
      inset-inline: 0.6rem;
      width: auto;
      height: 3px;
    }

    main {
      padding-block: var(--space-4) max(var(--space-6), env(safe-area-inset-bottom));
      padding-inline: max(var(--space-4), env(safe-area-inset-left)) max(var(--space-4), env(safe-area-inset-right));
    }
  }

  /* Phone (below 40rem): the targets of the top bar grow to 44 CSS px
     (--target-touch, tokens.css), so a finger hits them. */
  @media (max-width: 39.999rem) {
    .skip-link {
      min-height: var(--target-touch);
    }

    .brand {
      min-height: var(--target-touch);
    }

    nav a {
      min-height: var(--target-touch);
    }
  }

  @media (forced-colors: active) {
    header {
      border-inline-end: 1px solid CanvasText;
    }

    nav a[aria-current='page'] {
      border: 1px solid Highlight;
    }
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    .shell {
      grid-template-rows: auto 1fr;
    }

    /* Only the administration mode stands above the page, and only while it is open. */
    header.phone {
      border: 0;
      padding: env(safe-area-inset-top) 0 0;
      background: transparent;
    }

    header.phone :global(.admin) {
      margin: 0;
      padding-inline: var(--space-4);
      border-radius: 0;
    }

    main {
      padding-block: 0 calc(4.5rem + env(safe-area-inset-bottom));
      padding-inline: max(var(--space-3), env(safe-area-inset-left)) max(var(--space-3), env(safe-area-inset-right));
    }

    .tabbar {
      position: fixed;
      inset-inline: 0;
      inset-block-end: 0;
      z-index: 15;
      padding-block-end: env(safe-area-inset-bottom);
      background: var(--color-panel);
      border-top: 1px solid var(--color-border);
    }

    .tabbar ul {
      display: grid;
      grid-auto-flow: column;
      grid-auto-columns: minmax(0, 1fr);
      gap: 0;
    }

    .tabbar a {
      flex-direction: column;
      justify-content: center;
      gap: 2px;
      min-height: 3.25rem;
      padding: var(--space-1) 2px;
      font-size: 0.6875rem;
      color: var(--color-text-secondary);
      border-radius: 0;
    }

    .tabbar a span {
      max-width: 100%;
    }

    .tabbar a :global(svg) {
      display: block;
      width: 1.375rem;
      height: 1.375rem;
      stroke-width: 2.2;
    }

    .tabbar a:hover,
    .tabbar a[aria-current='page'] {
      background: transparent;
    }

    .tabbar a[aria-current='page'] {
      color: var(--color-accent);
    }

    .tabbar a[aria-current='page']::before {
      display: none;
    }
  }
  /* Laptop window (base.css). */
  @media (min-width: 60rem) and (max-height: 56rem) {
    main {
      padding-block: var(--space-2) max(var(--space-2), env(safe-area-inset-bottom));
    }
  }
</style>
