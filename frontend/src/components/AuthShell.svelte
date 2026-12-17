<script lang="ts">
  import type { Snippet } from 'svelte';
  import { t } from '../lib/i18n';
  import BrandMark from './BrandMark.svelte';

  interface Props {
    children: Snippet;
  }
  let { children }: Props = $props();
</script>

<!-- The frame of the pages shown before sign-in (loading, setup, login) and of the
     power status: the brand and one centred card, no navigation and no device data. -->
<div class="auth">
  <header>
    <span class="brand"><BrandMark /><span>{t.brandName}</span></span>
  </header>
  <main id="main" tabindex="-1">
    <div class="panel">{@render children()}</div>
  </main>
</div>

<style>
  /* One centred card at every width, the brand above it. */
  .auth {
    min-height: 100vh;
    display: grid;
    grid-template-rows: auto 1fr;
  }

  header {
    display: flex;
    justify-content: center;
    padding: var(--space-5) var(--space-4) 0;
  }

  .brand {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 2.5rem;
    font-size: var(--text-lg);
    font-weight: var(--weight-semibold);
  }

  main {
    padding: var(--space-4) var(--space-4) var(--space-7);
  }

  main:focus {
    outline: none;
  }

  .panel {
    max-width: 30rem;
    margin-inline: auto;
    padding: var(--space-5);
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-card);
  }

  /* A state without data sits in this card and needs no frame of its own. */
  .panel :global(.empty) {
    padding: var(--space-3) 0;
    background: none;
    border: 0;
  }

  @media (forced-colors: active) {
    .panel {
      border-color: CanvasText;
    }
  }
</style>
