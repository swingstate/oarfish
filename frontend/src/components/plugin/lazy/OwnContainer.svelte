<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { hiddenValue } from '../../../lib/appSettings';
  import { driveTitle } from '../../../lib/driveNames.svelte';
  import { imageSource, placeText } from '../../../lib/appTemplates';
  import { fmt, t } from '../../../lib/i18n';
  import {
    foldersValid,
    insideValid,
    maxArguments,
    maxFolders,
    maxPorts,
    maxVariables,
    memoryChoices,
    nameValid,
    planOwn,
    portsValid,
    suggestName,
    variablesValid,
    type OwnPlan,
    type OwnSpec,
  } from '../../../lib/ownContainer';
  import type { KeyValueItem } from '../../../lib/ui';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import KeyValueList from '../../KeyValueList.svelte';
  import Notice from '../../Notice.svelte';
  import Badge from '../../Badge.svelte';
  import FolderPick from './FolderPick.svelte';
  import WizardSteps from './WizardSteps.svelte';

  // The wizard of an own container (ADR 0023 D): the image, what it gets, and
  // the plan the root side made of it. Only that plan can be created.
  interface Props {
    id: string;
    /** The first free port. */
    port: number;
    /** The place for app data: "" is the system card. */
    place: string;
    busy: boolean;
    /** The container that is changed; without it a new one is made. */
    edit?: OwnSpec;
    address: (port: number) => string;
    errorText: (code: string) => string;
    oncreate: (plan: OwnPlan, name: string) => void;
    onback?: () => void;
    onclose: () => void;
  }
  let { id, port, place, busy, edit, address, errorText, oncreate, onback, onclose }: Props = $props();

  const steps = [t.ownStepImage, t.appsStepSetup, t.appsStepReview];
  // The page: image, setup, storage, overview. Storage is the second part of the
  // step "Einrichten", so the line of steps above shows three.
  // svelte-ignore state_referenced_locally
  const first = edit ? 1 : 0;
  let step = $state(first);
  const parts = [t.ownPartGeneral, t.ownStepStorage];
  // svelte-ignore state_referenced_locally
  let named = $state(!!edit);
  // svelte-ignore state_referenced_locally
  let spec = $state<OwnSpec>(edit ? structuredClone($state.snapshot(edit)) : { image: '', name: '', ports: [{ host: port, inside: 80, proto: 'tcp' }], folders: [], env: [], args: [], memory_mb: 256, boot: true });
  let plan = $state<OwnPlan | null>(null);
  let checking = $state(false);
  let error = $state<string | null>(null);
  let heading: HTMLElement | undefined = $state();
  let alive = true;
  onDestroy(() => (alive = false));

  const name = $derived(named ? spec.name : suggestName(spec.image));
  const portsOk = $derived(portsValid(spec.ports));
  const foldersOk = $derived(foldersValid(spec.folders));
  const variablesOk = $derived(variablesValid(spec.env));
  const ready = $derived(step === 0 ? spec.image.trim() !== '' && nameValid(name) : step === 1 ? portsOk && variablesOk && spec.args.every((a) => a !== '') : step === 2 ? foldersOk : plan !== null);
  const writes = $derived(spec.folders.some((f) => f.existing && f.write));

  const setup = $derived<KeyValueItem[]>([
    { label: t.appsImage, value: name },
    ...spec.ports.map((p) => ({ label: p.proto === 'tcp' ? t.appsAddress : t.ownPortUdp, value: p.proto === 'tcp' ? address(p.host ?? 0) : String(p.host), mono: true })),
    ...spec.folders.map((f) => ({
      label: f.inside,
      value: !f.existing ? fmt('ownFolderOwnAt', { place: placeText(place) }) : `${driveTitle(f.drive) ? `${driveTitle(f.drive)} / ${f.path}` : `${f.drive}/${f.path}`} (${f.write ? t.ownWrites : t.ownReads})`,
    })),
    ...(spec.env.length ? [{ label: t.ownVariables, value: spec.env.map((v) => v.name).join(', '), mono: true }] : []),
    ...(spec.args.length ? [{ label: t.ownArguments, value: spec.args.join(' '), mono: true }] : []),
    { label: t.appsMemory, value: fmt('appsMemoryMost', { n: spec.memory_mb }) },
    { label: t.ownBoot, value: spec.boot ? t.ownYes : t.ownNo },
  ]);
  const image = $derived<KeyValueItem[]>(
    plan
      ? [
          { label: t.appsImage, value: plan.image.slice(plan.image.indexOf('/') + 1), mono: true },
          { label: t.appsSource, value: imageSource(plan.image) },
          { label: t.ownArch, value: plan.arch, mono: true },
          ...(plan.digest ? [{ label: t.ownDigest, value: plan.digest, mono: true }] : []),
        ]
      : [],
  );

  async function go(to: number): Promise<void> {
    step = to;
    error = null;
    await tick();
    heading?.focus();
  }

  async function check(): Promise<void> {
    checking = true;
    error = null;
    const r = await withAdmin(
      () => planOwn({ ...$state.snapshot(spec), image: spec.image.trim(), name }, place),
      (x) => !x.ok && x.code === 'admin_required',
    );
    if (!alive) return;
    checking = false;
    if (r === null) return;
    if (!r.ok) {
      error = errorText(r.code);
      return;
    }
    plan = r.value;
    void go(3);
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || checking || !ready) return;
    if (step !== 0 && (await auth?.confirm()) === false) return;
    if (step < 2) void go(step + 1);
    else if (step === 2) void check();
    else oncreate(plan!, name);
  }
  let auth = $state<ReturnType<typeof AdminField>>();
</script>

<Dialog {id} title={edit ? fmt('appsSettingsOf', { name: edit.name }) : t.ownTitle} busy={busy || checking} {onclose} medium>
  <WizardSteps {steps} step={step < 2 ? step : step - 1} />
  <form novalidate autocomplete="off" onsubmit={(e) => void submit(e)}>
    <div class="page">
      <h3 class="visually-hidden" tabindex="-1" bind:this={heading}>{step === 2 ? t.ownStepStorage : steps[step < 2 ? step : 2]}</h3>
      {#if step === 1 || step === 2}
        <ul class="parts" aria-label={t.appsStepSetup}>
          {#each parts as part, i (part)}
            <li aria-current={step === i + 1 ? 'step' : undefined}>{part}</li>
          {/each}
        </ul>
      {/if}
      {#if step === 0}
        <label class="field">
          <span>{t.appsImageHeading}</span>
          <span class="help" id="{id}-image-help">{t.ownImageHelp}</span>
          <input type="text" bind:value={spec.image} maxlength="255" autocapitalize="off" spellcheck="false" aria-describedby="{id}-image-help" data-testid="own-image" />
        </label>
        <label class="field">
          <span>{t.appsImage}</span>
          <span class="help" id="{id}-name-help">{t.ownNameHelp}</span>
          <input
            type="text"
            value={name}
            maxlength="32"
            autocapitalize="off"
            spellcheck="false"
            oninput={(e) => {
              named = true;
              spec.name = e.currentTarget.value;
            }}
            aria-invalid={name === '' || nameValid(name) ? undefined : 'true'}
            aria-describedby="{id}-name-help"
            data-testid="own-name"
          />
        </label>
        <Notice tone="warning"><p>{t.ownUnchecked}</p></Notice>
      {:else if step === 1}
        <fieldset>
          <legend>{t.ownPorts}</legend>
          <p class="help">{t.ownPortsHelp}</p>
          {#each spec.ports as p, i (p)}
            <div class="row">
              <label class="small"><span>{t.ownPortHost}</span><input type="number" min="1024" max="65535" bind:value={p.host} data-testid="own-port-host" /></label>
              <label class="small"><span>{t.ownPortInside}</span><input type="number" min="1" max="65535" bind:value={p.inside} data-testid="own-port-inside" /></label>
              <label class="small"><span>{t.ownPortKind}</span><select bind:value={p.proto}><option value="tcp">TCP</option><option value="udp">UDP</option></select></label>
              <button type="button" onclick={() => spec.ports.splice(i, 1)}>{t.appsRemove}</button>
            </div>
          {/each}
          {#if !portsOk}<p class="wrong">{t.ownPortsWrong}</p>{/if}
          {#if spec.ports.length < maxPorts}<button type="button" class="more" onclick={() => spec.ports.push({ host: null, inside: null, proto: 'tcp' })} data-testid="own-port-add">{t.ownPortAdd}</button>{/if}
        </fieldset>
        <details>
          <summary>{t.ownMore}</summary>
          <div class="page">
            <fieldset>
              <legend>{t.ownVariables}</legend>
              {#each spec.env as v, i (v)}
                <div class="row">
                  <label class="small wide"><span>{t.appsImage}</span><input type="text" bind:value={v.name} oninput={() => {
                        if (v.keep) v.keep = false;
                      }} maxlength="128" autocapitalize="off" spellcheck="false" data-testid="own-var-name" /></label>
                  <label class="small wide"><span>{t.ownValue}</span><input
                      type="text"
                      bind:value={v.value}
                      oninput={() => {
                        if (v.keep && v.value !== '') v.keep = false;
                      }}
                      placeholder={v.keep ? hiddenValue : undefined}
                      maxlength="1024" autocapitalize="off" spellcheck="false" data-testid="own-var-value" /></label>
                  <button type="button" onclick={() => spec.env.splice(i, 1)}>{t.appsRemove}</button>
                </div>
              {/each}
              {#if !variablesOk}<p class="wrong">{t.ownVariablesWrong}</p>{/if}
              {#if spec.env.length < maxVariables}<button type="button" class="more" onclick={() => spec.env.push({ name: '', value: '' })} data-testid="own-var-add">{t.ownVariableAdd}</button>{/if}
            </fieldset>
            <fieldset>
              <legend>{t.ownArguments}</legend>
              <p class="help">{t.ownArgumentsHelp}</p>
              {#each spec.args as _, i (i)}
                <div class="row">
                  <label class="small wide"><span class="visually-hidden">{t.ownArguments} {i + 1}</span><input type="text" bind:value={spec.args[i]} maxlength="256" autocapitalize="off" spellcheck="false" /></label>
                  <button type="button" onclick={() => spec.args.splice(i, 1)}>{t.appsRemove}</button>
                </div>
              {/each}
              {#if spec.args.length < maxArguments}<button type="button" class="more" onclick={() => spec.args.push('')}>{t.ownArgumentAdd}</button>{/if}
            </fieldset>
            <label class="field">
              <span>{t.appsMemory}</span>
              <select bind:value={spec.memory_mb} data-testid="own-memory">
                {#each memoryChoices as m (m)}<option value={m}>{fmt('appsMemoryMost', { n: m })}</option>{/each}
              </select>
            </label>
            {#if edit}
              <label class="field">
                <span>{t.appsLimitLog}</span>
                <select bind:value={spec.log_mb} data-testid="own-log">
                  {#each [1, 5, 10, 50] as v (v)}<option value={v}>{fmt('appsMiB', { n: String(v) })}</option>{/each}
                </select>
              </label>
            {/if}
            <label class="check"><input type="checkbox" bind:checked={spec.boot} /> {t.ownBoot}</label>
          </div>
        </details>
      {:else if step === 2}
        <fieldset>
          <legend>{t.ownFolders}</legend>
          <p class="help">{t.ownFoldersHelp}</p>
          {#each spec.folders as f, i (f)}
            <div class="folder">
              <div class="row">
                <label class="small wide">
                  <span><strong>{fmt('ownFolderNumber', { n: i + 1 })} · {f.existing ? t.ownFolderExisting : t.ownFolderNew}</strong> · {t.ownFolderInside}</span>
                  <input type="text" bind:value={f.inside} placeholder="/data" autocapitalize="off" spellcheck="false" aria-invalid={f.inside === '' || insideValid(f.inside) ? undefined : 'true'} data-testid="own-folder-inside" />
                </label>
                <button type="button" onclick={() => spec.folders.splice(i, 1)}>{t.appsRemove}</button>
              </div>
              {#if !f.existing}
                <p class="place" data-testid="own-where"><span>{fmt('ownFolderOn', { place: placeText(place) })}</span> <Badge tone="neutral">{t.ownPlaceDefault}</Badge></p>
              {:else}
                <FolderPick
                  drive={f.drive}
                  path={f.path}
                  {errorText}
                  onpick={(d, p) => {
                    f.drive = d;
                    f.path = p;
                  }}
                />
                <label class="check"><input type="checkbox" bind:checked={f.write} data-testid="own-folder-write" /> {t.ownFolderWrite}</label>
                {#if f.write}<p class="wrong">{t.ownFolderWriteWarn}</p>{/if}
              {/if}
            </div>
          {/each}
          <!-- The next folder is offered once the ones before it are filled in. -->
          {#if spec.folders.length < maxFolders && foldersOk}
            <div class={['row', 'add', spec.folders.length > 0 && 'next']} data-testid="own-folder-add">
              {#if spec.folders.length > 0}<span class="help">{t.ownFolderMore}</span>{/if}
              <button type="button" onclick={() => spec.folders.push({ inside: '', existing: false, drive: '', path: '', write: false })} data-testid="own-folder-new">{t.ownFolderNew}</button>
              <button type="button" onclick={() => spec.folders.push({ inside: '', existing: true, drive: '', path: '', write: false })} data-testid="own-folder-existing">{t.ownFolderExisting}</button>
            </div>
          {/if}
        </fieldset>
      {:else}
        <div data-testid="own-review">
          <KeyValueList lined items={setup} />
          <h4 class="overline">{t.appsImageHeading}</h4>
          <KeyValueList lined items={image} />
        </div>
        {#if edit}<p class="help">{t.appsSettingsNote}</p>{/if}
        <Notice tone="warning">
          <p>{t.ownUnchecked}</p>
          {#if writes}<p>{t.ownFolderWriteWarn}</p>{/if}
        </Notice>
        {#if spec.ports.length > 0}<p class="help">{t.ownNetwork}</p>{/if}
        <AdminField bind:this={auth} />
      {/if}
      {#if checking}<p role="status">{t.ownChecking}</p>{/if}
      {#if error}<Notice tone="critical" role="alert"><p>{error}</p></Notice>{/if}
    </div>
    <div class="buttons">
      <button type="button" disabled={busy || checking} onclick={onclose}>{t.plgCancel}</button>
      <span class="gap"></span>
      {#if step > first || onback}<button type="button" disabled={busy || checking} onclick={() => (step === 0 ? onback?.() : void go(step - 1))} data-testid="own-back">{t.appsBack}</button>{/if}
      <button type="submit" class="primary" disabled={busy || checking || !ready} data-testid={step === 3 ? 'own-create' : 'own-next'}>{step === 3 ? (edit ? t.appsSettingsSave : t.appsAddConfirm) : t.appsNext}</button>
    </div>
  </form>
</Dialog>

<style>
  form,
  .page {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: start;
    gap: var(--space-4);
  }

  /* The same height in the short steps, so the buttons stay where they are. */
  form > .page {
    min-height: 16rem;
    padding-top: var(--space-2);
  }

  fieldset {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    border: 0;
  }

  legend,
  summary,
  .field {
    font-weight: var(--weight-medium);
  }

  legend {
    padding: 0;
  }

  summary {
    cursor: pointer;
  }

  details {
    padding-top: var(--space-3);
    border-top: 1px solid var(--color-border);
  }

  details .page {
    padding-top: var(--space-3);
  }

  /* The two parts of the step "Einrichten". */
  .parts {
    display: flex;
    gap: var(--space-4);
    margin: 0;
    padding: 0;
    border-bottom: 1px solid var(--color-border);
    list-style: none;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .parts li {
    padding-bottom: var(--space-1);
    border-bottom: 2px solid transparent;
  }

  .parts [aria-current] {
    font-weight: var(--weight-semibold);
    color: var(--color-text);
    border-color: var(--color-accent);
  }

  .row.add {
    align-items: center;
  }

  /* Further folders stand apart from the ones that are set up. */
  .next {
    padding-top: var(--space-2);
    border-top: 1px dashed var(--color-border);
  }

  .field,
  .folder {
    display: grid;
    gap: var(--space-1);
  }

  .place {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-2);
    margin: 0;
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  .folder {
    gap: var(--space-2);
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--space-2);
  }

  .small {
    display: grid;
    flex: 1 1 5rem;
    gap: var(--space-1);
    min-width: 0;
    font-size: var(--text-sm);
  }

  .wide {
    flex-basis: 9rem;
  }

  .small input,
  .small select {
    width: 100%;
    min-width: 0;
  }

  .more {
    justify-self: start;
  }

  .check {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .help {
    font-size: var(--text-sm);
    font-weight: var(--weight-regular);
    color: var(--color-text-secondary);
  }

  .wrong {
    font-size: var(--text-sm);
    color: var(--color-critical-fg);
  }

  .overline {
    margin-top: var(--space-4);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .gap {
    flex: 1;
  }
</style>
