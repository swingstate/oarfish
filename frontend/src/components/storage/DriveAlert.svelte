<script lang="ts">
  import { logText, type Problem } from '../../lib/driveFaults';
  import { fmt, t } from '../../lib/i18n';
  import Icon from '../Icon.svelte';

  // One problem of the drives (ADR 0018 A4): what is wrong, what to do in
  // numbered steps, and the kernel's lines below, closed at first. The lines are
  // text from the system, never markup.
  interface Props {
    problem: Problem;
    disabled: boolean;
    onreplace: () => void;
  }
  let { problem, disabled, onreplace }: Props = $props();
  const log = $derived(logText(problem.log));
  let copied = $state(false);

  async function copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(log);
      copied = true;
    } catch {
      copied = false; // no secure context: the text can still be marked
    }
  }
</script>

<section class="alert" data-tone={problem.tone} aria-labelledby="problem-{problem.id}" data-testid="problem-{problem.id}">
  <div class="top">
    <Icon name={problem.tone === 'critical' ? 'critical' : 'warning'} />
    <div class="what">
      <h2 id="problem-{problem.id}">{problem.title}</h2>
      <p>{problem.text}</p>
    </div>
  </div>
  <div class="todo">
    <h3>{t.drvTodo}</h3>
    <ol>{#each problem.steps as s (s)}<li>{s}</li>{/each}</ol>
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
</section>

<style>
  .alert {
    --tone-bg: var(--color-warning-bg);
    --tone-fg: var(--color-warning-fg);
    --tone-border: var(--color-warning-border);
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    min-width: 0;
    background: var(--color-surface);
    border: 1px solid var(--tone-border);
    border-radius: var(--radius-lg);
    overflow: hidden;
  }
  .alert[data-tone='critical'] {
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
  .what {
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
</style>
