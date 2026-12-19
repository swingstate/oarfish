<script lang="ts">
  import { t } from '../lib/i18n';
  import { setTheme, theme, type ThemeChoice } from '../lib/theme.svelte';

  /** `compact`: the small form for the navigation, with the short word for "automatic". */
  let { compact = false }: { compact?: boolean } = $props();

  const choices: { code: ThemeChoice; label: () => string }[] = [
    { code: 'light', label: () => t.themeLight },
    { code: 'dark', label: () => t.themeDark },
    { code: 'auto', label: () => t.themeAuto },
  ];
</script>

<!-- Three native buttons in the form of LanguageSwitch: the pressed one is announced and also
     marked by a bar, not by colour alone. Nothing is sent to the server. -->
<div class="switch" class:compact role="group" aria-label={t.themeHeading}>
  {#each choices as choice (choice.code)}
    <button
      type="button"
      aria-pressed={theme() === choice.code}
      aria-label={compact && choice.code === 'auto' ? choice.label() : undefined}
      onclick={() => setTheme(choice.code)}
    >
      {compact && choice.code === 'auto' ? t.themeAutoShort : choice.label()}
    </button>
  {/each}
</div>

<style>
  .switch {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
  }

  button {
    flex: 1 1 auto;
    min-height: var(--target-min);
    padding: var(--space-1) var(--space-2);
    font-size: var(--text-sm);
  }

  button[aria-pressed='true'] {
    color: var(--color-accent-subtle-fg);
    background: var(--color-accent-subtle-bg);
    font-weight: var(--weight-semibold);
    box-shadow: inset 0 -3px 0 var(--color-accent);
  }

  .compact button {
    min-height: 1.75rem;
    padding-inline: var(--space-1);
    font-size: var(--text-xs);
  }

  @media (forced-colors: active) {
    button[aria-pressed='true'] {
      border: 2px solid Highlight;
    }
  }
</style>
