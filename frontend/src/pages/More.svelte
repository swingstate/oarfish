<script lang="ts">
  import Icon from '../components/Icon.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { t } from '../lib/i18n';
  import { isInstalled, proposeInstall } from '../lib/install.svelte';
  import { isPhone } from '../lib/phone.svelte';
  import { moreItems } from '../lib/phoneNav';
  import type { NavItem } from '../lib/ui';

  // "Mehr" (D-C174): on a phone, everything that has no place in the tab bar.
  interface Props {
    items: NavItem[];
    username: string;
    accountHref: string;
  }
  let { items, username, accountHref }: Props = $props();
</script>

<PageHeader title={t.navMore} />

<div class="more" data-testid="more-page">
  <ul>
    <li>
      <a href={accountHref}><Icon name="user" /><span class="label">{username}<small>{t.navAccount}</small></span></a>
    </li>
  </ul>
  <ul>
    {#each moreItems(items) as item (item.id)}
      <li><a href={item.href}><Icon name={item.icon} /><span class="label">{item.label}</span></a></li>
    {/each}
  </ul>
  <ul>
    {#if isPhone() && !isInstalled()}
      <li><button type="button" onclick={proposeInstall}><Icon name="download" /><span class="label">{t.installTitle}</span></button></li>
    {/if}
    <li><a href="#/about"><Icon name="info" /><span class="label">{t.navAbout}</span></a></li>
  </ul>
</div>

<style>
  .more {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--grid-gap);
    max-width: 36rem;
  }

  ul {
    background: var(--color-surface);
    border: 1px solid transparent;
    border-radius: var(--radius-lg);
    overflow: hidden;
  }

  li + li {
    border-top: 1px solid var(--color-border);
  }

  a,
  button {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-height: 3rem;
    padding: var(--space-1) var(--space-4);
    color: var(--color-text);
    text-decoration: none;
  }

  a > :global(svg),
  button > :global(svg) {
    flex: none;
    color: var(--color-accent);
  }

  .label {
    display: grid;
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  small {
    font-size: var(--text-xs);
    color: var(--color-text-secondary);
  }

  button {
    width: 100%;
    font-size: inherit;
    text-align: start;
    background: transparent;
    border: 0;
    border-radius: 0;
  }

  a::after {
    content: '›';
    color: var(--color-text-secondary);
  }

  @media (forced-colors: active) {
    ul {
      border-color: CanvasText;
    }
  }
</style>
