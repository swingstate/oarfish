<script lang="ts">
  import { untrack } from 'svelte';
  import { envText, parseEnv } from '../../../lib/appSettings';
  import { fmt, t } from '../../../lib/i18n';
  import type { AppSettingsChange, AppSettingsView } from '../../../lib/plugins.svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';

  // The settings of one app that is set up (ADR 0019 A30). The dialog opens with
  // what was read; saving makes the app anew and is followed on the page.
  interface Props {
    id: string;
    name: string;
    view: AppSettingsView;
    busy?: boolean;
    onsave: (change: AppSettingsChange) => void;
    onclose: () => void;
  }
  let { id, name, view, busy = false, onsave, onclose }: Props = $props();

  const first = untrack(() => view);
  let port = $state<number | null>(first.port);
  let memory = $state(first.memory);
  let log = $state(first.log_mb);
  let host = $state(first.host ?? '');
  let text = $state(envText(first.env));
  let auth = $state<ReturnType<typeof AdminField>>();

  const portOk = $derived(typeof port === 'number' && Number.isInteger(port) && port >= 8080 && port <= 8099);
  // The same form the root side takes: a name or an IPv4 address.
  const hostOk = $derived(!view.host || /^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$/.test(host.trim()));
  const parsed = $derived(parseEnv(text, view));
  const problem = $derived('problem' in parsed ? parsed.problem : null);
  const problemKeys = { line: 'appsEnvLine', twice: 'appsEnvTwice', locked: 'appsEnvLocked', long: 'appsEnvLong' } as const;
  const changed = $derived(port !== view.port || memory !== view.memory || log !== view.log_mb || host.trim() !== (view.host ?? '') || text.trim() !== envText(view.env).trim());

  async function save(): Promise<void> {
    if (!portOk || !hostOk || !changed || 'problem' in parsed || (await auth?.confirm()) === false) return;
    onsave({ port: port as number, memory, log_mb: log, env: parsed.env, ...(view.host ? { host: host.trim() } : {}) });
  }
</script>

<Dialog {id} title={fmt('appsSettingsOf', { name })} {busy} {onclose} medium>
  <div class="rows">
    {#if view.host}
      <label class="row">
        <span><span class="head">{t.appsSettingsHost}</span><span class="hint">{fmt('appsSettingsHostHint', { name })}</span></span>
        <input type="text" bind:value={host} disabled={busy} spellcheck="false" autocapitalize="off" aria-invalid={hostOk ? undefined : 'true'} data-testid="apps-set-host" />
      </label>
    {/if}
    <label class="row">
      <span><span class="head">{t.appsPort}</span><span class="hint">{t.appsSettingsPortHint}</span></span>
      <input type="number" min="8080" max="8099" bind:value={port} disabled={busy} aria-invalid={portOk ? undefined : 'true'} data-testid="apps-set-port" />
    </label>
    <label class="row">
      <span><span class="head">{t.appsSettingsMemory}</span><span class="hint">{t.appsSettingsMemoryHint}</span></span>
      <select bind:value={memory} disabled={busy} data-testid="apps-set-memory">
        {#each [1, 2, 4] as times (times)}
          <option value={times} disabled={times > 1 && view.memory_mb * times > view.hardware_mb}>
            {fmt('appsMiB', { n: String(view.memory_mb * times) })}{times === 1 ? ` (${t.appsSettingsDefault})` : ''}
          </option>
        {/each}
      </select>
    </label>
    <label class="row">
      <span><span class="head">{t.appsLimitLog}</span><span class="hint">{t.appsSettingsLogHint}</span></span>
      <select bind:value={log} disabled={busy} data-testid="apps-set-log">
        {#each [1, 5, 10, 50] as v (v)}<option value={v}>{fmt('appsMiB', { n: String(v) })}</option>{/each}
      </select>
    </label>
  </div>
  <details open={view.env.length > 0}>
    <summary>{t.appsSettingsAdvanced}</summary>
    <p class="hint">{t.appsSettingsEnvHint}</p>
    <textarea rows="6" bind:value={text} disabled={busy} spellcheck="false" autocapitalize="off" autocomplete="off" aria-label={t.appsSettingsEnv} aria-invalid={problem ? 'true' : undefined} data-testid="apps-set-env"></textarea>
    {#if problem}<p class="error" role="alert">{fmt(problemKeys[problem.kind], { text: problem.text })}</p>{/if}
  </details>
  <p class="hint">{t.appsSettingsNote}</p>
  <AdminField bind:this={auth} />
  <div class="buttons">
    <button type="button" disabled={busy} onclick={onclose}>{t.plgCancel}</button>
    <button type="button" class="primary" disabled={busy || !changed || !portOk || !hostOk || !!problem} onclick={() => void save()} data-testid="apps-set-save">{t.appsSettingsSave}</button>
  </div>
</Dialog>

<style>
  .rows {
    display: grid;
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-4);
    padding: var(--space-2) 0;
    border-top: 1px solid var(--color-border);
  }

  .row > span {
    display: grid;
    flex: 1 1 12rem;
  }

  .head {
    font-weight: var(--weight-semibold);
  }

  .hint {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  input,
  select {
    width: 12rem;
    max-width: 100%;
  }

  summary {
    cursor: pointer;
  }

  textarea {
    width: 100%;
    margin-top: var(--space-2);
    font-family: var(--font-mono);
    font-size: var(--text-sm);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
    color: var(--color-text);
    background: var(--color-surface);
    resize: vertical;
  }

  [aria-invalid='true'] {
    border-color: var(--color-critical-border);
    border-width: 2px;
  }

  .error {
    margin: 0;
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
  }

  .buttons {
    display: flex;
    justify-content: end;
    gap: var(--space-2);
  }

  @media (max-width: 39.999rem) {
    input,
    textarea {
      font-size: 1rem;
    }
  }
</style>
