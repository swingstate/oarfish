<script lang="ts">
  import { getContext, onMount, type Snippet } from 'svelte';
  import { t } from '../lib/i18n';
  import { isPhone } from '../lib/phone.svelte';
  import { takeRouteFocus } from '../lib/routeFocus';
  import { SHELL_HEADER, type ShellHeader } from '../lib/shellHeader';

  interface Props {
    title: string;
    /** A short line of facts under the title. */
    subtitle?: string;
    /** Something small at the right: the connection indicator on pages with a stream. */
    aside?: Snippet;
    /** The header of a page that is still loading: it leaves the focus for the page itself. */
    holdFocus?: boolean;
  }
  let { title, subtitle, aside, holdFocus = false }: Props = $props();

  const shell = getContext<ShellHeader | undefined>(SHELL_HEADER);
  let heading: HTMLElement | undefined = $state();

  onMount(() => {
    if (holdFocus || !takeRouteFocus()) return;
    // Only now a focus target: the heading is not an interactive element.
    heading?.setAttribute('tabindex', '-1');
    heading?.focus();
  });
</script>

<!-- The header strip of the main column: the title, the connection indicator, the user menu,
     and directly below it the update notice. Nothing here is sticky. -->
<div class="page-header">
  {#if isPhone() && shell?.back}
    <a class="back" href={shell.back} aria-label={t.navBack}><span aria-hidden="true">‹</span></a>
  {/if}
  <div class="titles">
    <h1 bind:this={heading}>{title}</h1>
    {#if subtitle}<p class="subtitle">{subtitle}</p>{/if}
  </div>
  {#if aside || shell?.account}
    <div class="end">
      {#if aside}{@render aside()}{/if}
      {#if shell?.account}{@render shell.account()}{/if}
    </div>
  {/if}
</div>
{#if shell?.notice}{@render shell.notice()}{/if}

<style>
  .page-header {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--space-2) var(--space-4);
    margin-bottom: var(--grid-gap);
  }

  .titles {
    min-width: 0;
  }

  .subtitle {
    color: var(--color-text-secondary);
  }

  h1 {
    min-width: 0;
    min-height: 2.25rem;
    font-size: var(--text-2xl);
    font-weight: var(--weight-bold);
    letter-spacing: -0.02em;
    overflow-wrap: anywhere;
  }

  /* Focused by the app after a page change so that it is announced. It cannot be operated or reached
     with Tab, so it draws no ring. */
  h1:focus {
    outline: none;
  }

  .end {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: flex-end;
    gap: var(--space-2) var(--space-3);
    min-width: 0;
    margin-inline-start: auto;
  }

  /* Phone (D-C174): one slim bar that stays at the top: back, title, state, user. */
  @media (max-width: 39.999rem) {
    .page-header {
      position: sticky;
      inset-block-start: 0;
      z-index: 16; /* its menu is a sheet over the tab bar */
      flex-wrap: nowrap;
      align-items: center;
      gap: var(--space-2);
      min-height: 3.25rem;
      margin: 0 calc(-1 * var(--space-3)) var(--space-2);
      padding: var(--space-1) var(--space-3);
      background: var(--color-page);
    }

    .back {
      display: grid;
      flex: none;
      place-items: center;
      width: var(--target-touch);
      height: var(--target-touch);
      margin-inline-start: calc(-1 * var(--space-2));
      font-size: 1.75rem;
      line-height: 1;
      text-decoration: none;
    }

    .titles {
      flex: 1;
    }

    h1 {
      min-height: 0;
    }

    /* The facts of the subtitle stand in the cards below; the bar stays one line. */
    .subtitle {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }

    .end {
      flex: none;
      flex-wrap: nowrap;
      align-items: center;
    }
  }

  /* Laptop window (base.css): the facts stand beside the title. */
  @media (min-width: 60rem) and (max-height: 56rem) {
    .titles {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      column-gap: var(--space-3);
    }

    h1 {
      min-height: 2rem;
      font-size: var(--text-xl);
    }
  }
</style>
