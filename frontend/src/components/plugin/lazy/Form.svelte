<script lang="ts">
  import { fmt, t } from '../../../lib/i18n';
  import { fieldProblem, pluginName, ptext, type Elem, type FormFieldWire, type PluginEntry } from '../../../lib/plugins.svelte';

  // The element form of contract table C-4: fields of the closed kinds, the
  // closed validators, one submit button that runs the plugin's action. A
  // secret field is write-only: never filled from the plugin, emptied after
  // sending, and marked with the core's line "Dieses Feld gehört zur
  // Erweiterung <name>". No field takes the Oarfish password.
  interface Props {
    e: Elem;
    plugin: PluginEntry;
    prefix: string;
    busy?: boolean;
    onaction: (e: Elem, args: Record<string, string>) => void;
  }
  let { e, plugin, prefix, busy = false, onaction }: Props = $props();

  function initial(): Record<string, string> {
    const v: Record<string, string> = {};
    for (const f of e.fields ?? []) v[f.name] = f.kind === 'secret' ? '' : f.kind === 'toggle' ? (f.value === 'true' ? 'true' : 'false') : (f.value ?? '');
    return v;
  }
  let values = $state<Record<string, string>>(initial());
  let problems = $state<Record<string, string>>({});
  const pt = (key: string | undefined) => ptext(plugin, key);
  const fieldId = (f: FormFieldWire) => `${prefix}-${f.name}`;

  function describedBy(f: FormFieldWire): string | undefined {
    const ids = [f.help_key ? fieldId(f) + '-help' : null, f.kind === 'secret' ? fieldId(f) + '-owner' : null, problems[f.name] ? fieldId(f) + '-error' : null];
    return ids.filter(Boolean).join(' ') || undefined;
  }

  function submit(event: SubmitEvent): void {
    event.preventDefault();
    const found: Record<string, string> = {};
    for (const f of e.fields ?? []) {
      const p = fieldProblem(f, values[f.name] ?? '');
      if (p) found[f.name] = fmt(p.key, p.params ?? {});
    }
    problems = found;
    const first = (e.fields ?? []).find((f) => found[f.name]);
    if (first) {
      document.getElementById(fieldId(first))?.focus();
      return;
    }
    const args: Record<string, string> = {};
    for (const f of e.fields ?? []) if (f.kind === 'toggle' || (values[f.name] ?? '') !== '') args[f.name] = values[f.name] ?? '';
    for (const f of e.fields ?? []) if (f.kind === 'secret') values[f.name] = '';
    onaction(e, args);
  }
</script>

<form class="form" novalidate onsubmit={submit}>
  {#each e.fields ?? [] as f (f.name)}
    {@const id = fieldId(f)}
    {@const problem = problems[f.name]}
    <div class="field">
      {#if f.kind === 'toggle'}
        <label class="toggle">
          <input {id} type="checkbox" checked={values[f.name] === 'true'} onchange={(ev) => (values[f.name] = ev.currentTarget.checked ? 'true' : 'false')} aria-describedby={describedBy(f)} disabled={busy} />
          <span>{pt(f.label_key)}</span>
        </label>
      {:else}
        <label for={id}>{pt(f.label_key)}</label>
        {#if f.kind === 'select'}
          <select {id} bind:value={values[f.name]} aria-describedby={describedBy(f)} aria-invalid={problem ? 'true' : undefined} disabled={busy}>
            {#each f.options ?? [] as o (o.value)}<option value={o.value}>{pt(o.label_key)}</option>{/each}
          </select>
        {:else}
          <input
            {id}
            type={f.kind === 'secret' ? 'password' : 'text'}
            inputmode={f.kind === 'number' ? 'numeric' : undefined}
            autocomplete={f.kind === 'secret' ? 'new-password' : 'off'}
            spellcheck="false"
            bind:value={values[f.name]}
            aria-describedby={describedBy(f)}
            aria-invalid={problem ? 'true' : undefined}
            aria-required={f.required ? 'true' : undefined}
            disabled={busy}
          />
        {/if}
      {/if}
      {#if f.help_key}<p class="help" id="{id}-help">{pt(f.help_key)}</p>{/if}
      {#if f.kind === 'secret'}<p class="help" id="{id}-owner">{fmt('plgSecretLine', { name: pluginName(plugin) })}</p>{/if}
      {#if problem}<p class="error" id="{id}-error">{problem}</p>{/if}
    </div>
  {/each}
  <div><button type="submit" class="primary" disabled={busy}>{pt(e.submit_key) || t.plgConfirmRun}</button></div>
</form>

<style>
  .form,
  .field {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    min-width: 0;
  }

  .form {
    gap: var(--space-3);
  }

  label {
    font-weight: var(--weight-medium);
  }

  .toggle {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: var(--target-min);
  }

  input:not([type='checkbox']),
  select {
    min-height: 2.5rem;
    padding: var(--space-2) var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  input[aria-invalid='true'],
  select[aria-invalid='true'] {
    border-color: var(--color-critical-border);
    border-width: 2px;
  }

  .help {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .error {
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
    font-weight: var(--weight-medium);
  }

  @media (forced-colors: active) {
    input,
    select {
      border-color: CanvasText;
    }
  }

  /* Phone: 44 CSS px and 1rem text, so that iOS does not zoom the page on focus. */
  @media (max-width: 39.999rem) {
    input:not([type='checkbox']),
    select {
      min-height: var(--target-touch);
      font-size: 1rem;
    }
  }
</style>
