<script lang="ts">
  import { hiddenValue, pastedVars, type AppDraft, type EnvProblem } from '../../../lib/appSettings';
  import { fmt, t } from '../../../lib/i18n';
  import { maxArguments, maxVariables } from '../../../lib/ownContainer';
  import AppTable from './AppTable.svelte';

  // The tab "Variablen" of the window of an app: what its program is given. A
  // value that was never shown stands as dots and stays until it is typed anew.
  interface Props {
    draft: AppDraft;
    /** Only an own container is given arguments. */
    own: boolean;
    problem: EnvProblem | null;
    disabled: boolean;
  }
  let { draft = $bindable(), own, problem, disabled }: Props = $props();
  const problemKeys = { line: 'appsEnvLine', twice: 'appsEnvTwice', locked: 'appsEnvLocked', long: 'appsEnvLong' } as const;

  // Lines of NAME=value, as manuals print them, become one entry each.
  function paste(event: ClipboardEvent, i: number): void {
    const found = pastedVars(event.clipboardData?.getData('text') ?? '');
    if (!found) return;
    event.preventDefault();
    const names = new Set(found.map((v) => v.name));
    const kept = draft.env.filter((v, at) => at !== i && !names.has(v.name));
    draft.env = [...kept, ...found].slice(0, maxVariables);
  }
</script>

{#if draft.env.length}
  <AppTable
    label={t.ownVariables}
    count={draft.env.length}
    columns={[
      { label: t.appsImage, width: 'minmax(0, 1fr)' },
      { label: t.ownValue, width: 'minmax(0, 1.4fr)' },
    ]}
    {disabled}
    entry={(i) => draft.env[i]?.name ?? ''}
    onremove={(i) => draft.env.splice(i, 1)}
  >
    {#snippet cell(i, column)}
      {@const v = draft.env[i]!}
      {#if column === 0}
        <!-- Under another name the hidden value is not known any more. -->
        <input type="text" class="mono" bind:value={v.name} oninput={() => (v.keep = false)} onpaste={(e) => paste(e, i)} {disabled} maxlength="128" autocapitalize="off" autocomplete="off" spellcheck="false" aria-label={t.appsImage} data-testid="apps-var-name" />
      {:else}
        <input type="text" class="mono" bind:value={v.value} oninput={() => (v.keep = false)} placeholder={v.keep ? hiddenValue : undefined} {disabled} maxlength="1024" autocapitalize="off" autocomplete="off" spellcheck="false" aria-label={t.ownValue} data-testid="apps-var-value" />
      {/if}
    {/snippet}
  </AppTable>
{:else}
  <p class="empty">{t.appsVarsNone}</p>
{/if}
{#if problem}<p class="error" role="alert">{fmt(problemKeys[problem.kind], { text: problem.text })}</p>{/if}
<div class="foot">
  {#if draft.env.length < maxVariables}
    <button type="button" {disabled} onclick={() => draft.env.push({ name: '', value: '' })} data-testid="apps-var-add">{t.ownVariableAdd}</button>
  {/if}
  <span class="help">{t.appsVarsHint}</span>
</div>

{#if own}
  <section>
    {#if draft.args.length}
      <AppTable label={t.ownArguments} count={draft.args.length} columns={[{ label: t.ownArguments, width: 'minmax(0, 1fr)' }]} {disabled} entry={(i) => draft.args[i] ?? ''} onremove={(i) => draft.args.splice(i, 1)}>
        {#snippet cell(i)}
          <input type="text" class="mono" bind:value={draft.args[i]} {disabled} maxlength="256" autocapitalize="off" spellcheck="false" aria-label="{t.ownArguments} {i + 1}" data-testid="apps-arg" />
        {/snippet}
      </AppTable>
    {/if}
    <div class="foot">
      {#if draft.args.length < maxArguments}
        <button type="button" {disabled} onclick={() => draft.args.push('')} data-testid="apps-arg-add">{t.ownArgumentAdd}</button>
      {/if}
      <span class="help">{t.ownArgumentsHelp}</span>
    </div>
  </section>
{/if}

<style>
  .mono {
    font-family: var(--font-mono);
    font-size: var(--text-sm);
  }

  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
  }

  .help,
  .empty {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .empty {
    padding-block: var(--space-3);
  }

  .error {
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
  }

  section {
    display: grid;
    gap: var(--space-4);
    margin-top: var(--space-2);
  }

  /* iOS zooms the page for a smaller text in a field. */
  @media (max-width: 39.999rem) {
    input.mono {
      font-size: 1rem;
    }
  }
</style>
