<script lang="ts">
  import { tick } from 'svelte';
  import { logText, type Problem, type View } from '../../lib/driveFaults';
  import { fmt, t } from '../../lib/i18n';
  import Icon from '../Icon.svelte';

  // One problem of the drives (ADR 0018 A4): what is wrong, what to do in
  // numbered steps, and the kernel's lines below, closed at first. The lines are
  // text from the system, never markup. It can be folded to its title, and
  // closed to one line that stays while the problem does.
  interface Props {
    problem: Problem;
    view: View;
    onview: (view: View) => void;
    disabled: boolean;
    onreplace: () => void;
  }
  let { problem, view, onview, disabled, onreplace }: Props = $props();
  const log = $derived(logText(problem.log));
  // A single hint needs no numbers and less room.
  const brief = $derived(problem.steps.length === 1);
  let copied = $state(false);
  let box = $state<HTMLElement>();

  /** The button that was pressed may be gone: the focus stays on this alert. */
  async function show(to: View): Promise<void> {
    onview(to);
    await tick();
    box?.querySelector('button')?.focus();
  }

  async function copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(log);
      copied = true;
    } catch {
      copied = false; // no secure context: the text can still be marked
    }
  }
</script>

{#if view === 'closed'}
  <div class="line" bind:this={box} data-tone={problem.tone} data-testid="hidden-{problem.id}">
    <Icon name={problem.tone === 'critical' ? 'critical' : 'warning'} />
    <span>{problem.title}</span>
    <button type="button" onclick={() => void show('open')}>{t.skShow}</button>
  </div>
{:else}
<section class="alert" class:brief bind:this={box} data-tone={problem.tone} aria-labelledby="problem-{problem.id}" data-testid="problem-{problem.id}">
  <div class="top">
    <Icon name={problem.tone === 'critical' ? 'critical' : 'warning'} />
    <div class="what">
      <h2 id="problem-{problem.id}">{problem.title}</h2>
      {#if view === 'open'}<p>{problem.text}</p>{/if}
    </div>
    <button type="button" class="sign" aria-expanded={view === 'open'} aria-label={t.drvAlertFold} title={t.drvAlertFold} onclick={() => onview(view === 'open' ? 'folded' : 'open')} data-testid="problem-fold"><span class="chevron" class:down={view !== 'open'}></span></button>
    <button type="button" class="sign" aria-label={t.drvAlertClose} title={t.drvAlertClose} onclick={() => void show('closed')} data-testid="problem-close"><Icon name="close" /></button>
  </div>
  {#if view === 'open'}
  <div class="todo">
    <h3>{t.drvTodo}</h3>
    {#if brief}
      <p>{problem.steps[0]}</p>
    {:else}
      <ol>{#each problem.steps as s (s)}<li>{s}</li>{/each}</ol>
    {/if}
    {#if problem.replace}<button type="button" class="primary" {disabled} onclick={onreplace} data-testid="problem-replace">{t.drvReplace} …</button>{/if}
  </div>
  {#if problem.log.length > 0}
    <details data-testid="problem-log">
      <summary>{fmt('drvLog', { count: problem.log.length })}</summary>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <pre class="num" tabindex="0" role="region" aria-label={t.drvLogLabel}>{log}</pre>
      <button type="button" onclick={() => void copy()}>{copied ? t.netCopied : t.netCopy}</button>
    </details>
  {/if}
  {/if}
</section>
{/if}

<style>
  .alert,
  .line {
    --tone-bg: var(--color-warning-bg);
    --tone-fg: var(--color-warning-fg);
    --tone-border: var(--color-warning-border);
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    padding: var(--space-1) var(--space-2) var(--space-1) 1.125rem;
    font-size: var(--text-sm);
    color: var(--tone-fg);
    background: var(--tone-bg);
    border: 1px solid var(--tone-border);
    border-radius: var(--radius-full);
  }
  .line span {
    flex: 1 1 auto;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .alert {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    min-width: 0;
    background: var(--color-surface);
    border: 1px solid var(--tone-border);
    border-radius: var(--radius-lg);
    overflow: hidden;
  }
  .alert[data-tone='critical'],
  .line[data-tone='critical'] {
    --tone-bg: var(--color-critical-bg);
    --tone-fg: var(--color-critical-fg);
    --tone-border: var(--color-critical-border);
  }
  .top {
    display: flex;
    gap: var(--space-3);
    padding: var(--space-3) 1.125rem;
    color: var(--tone-fg);
    background: var(--tone-bg);
  }
  .top :global(.icon) {
    margin-top: 0.2em;
  }
  .sign {
    display: grid;
    flex: none;
    place-items: center;
    width: 2rem;
    height: 2rem;
    min-height: 0;
    padding: 0;
    color: inherit;
    background: transparent;
    border-color: transparent;
  }
  .sign + .sign {
    margin-inline-start: calc(-1 * var(--space-2));
  }
  .sign :global(.icon) {
    margin: 0;
  }
  .chevron {
    width: 0.55rem;
    height: 0.55rem;
    border: solid currentColor;
    border-width: 2px 0 0 2px;
    transform: translateY(25%) rotate(45deg);
  }
  .chevron.down {
    transform: translateY(-25%) rotate(225deg);
  }
  .what {
    flex: 1 1 auto;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  h2 {
    font-size: var(--text-lg);
    font-weight: var(--weight-bold);
  }
  .todo {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    justify-items: start;
    align-content: start;
    gap: var(--space-2);
    padding: var(--space-3) 1.125rem;
  }
  h3 {
    font-size: var(--text-md);
    font-weight: var(--weight-bold);
  }
  ol {
    display: grid;
    gap: var(--space-1);
    margin: 0;
    padding-inline-start: 1.5rem;
    list-style: decimal;
  }
  details {
    padding: var(--space-1) 1.125rem var(--space-2);
    border-top: 1px solid var(--color-border);
  }
  pre {
    max-height: 16rem;
    margin: var(--space-2) 0;
    padding: var(--space-3);
    overflow: auto;
    font-family: var(--font-mono);
    font-size: var(--text-xs);
    line-height: 1.6;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    background: var(--color-surface-muted);
    border-radius: var(--radius-md);
  }

  /* Phone: the buttons are touch targets of at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    .sign {
      width: var(--target-touch);
      height: var(--target-touch);
    }
  }

  /* A wide window: what is wrong on the left, what to do on the right. */
  @media (min-width: 75rem) {
    .alert {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    }

    .alert details {
      grid-column: 1 / -1;
    }

    .top:only-child {
      grid-column: 1 / -1;
    }

    .alert.brief {
      grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
      justify-self: start;
      width: 100%;
      max-width: 60rem;
    }
  }
</style>
