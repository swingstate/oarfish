<script lang="ts">
  import { getContext, onMount, type Snippet } from 'svelte';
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

  /* Phone: the title first, the indicator and the user menu on the next line. */
  @media (max-width: 39.999rem) {
    .end {
      width: 100%;
      justify-content: space-between;
    }
  }
</style>
