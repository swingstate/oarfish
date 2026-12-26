<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { withAdmin } from '../../../lib/admin.svelte';
  import { fmt, t } from '../../../lib/i18n';
  import { addRegistry, fetchRegistries, removeRegistry, type RegistrySignIn } from '../../../lib/ownContainer';
  import ActionRow from '../../ActionRow.svelte';
  import AdminField from '../../AdminField.svelte';
  import Dialog from '../../Dialog.svelte';
  import FormField from '../../FormField.svelte';
  import Notice from '../../Notice.svelte';

  // The sign-ins at registries (ADR 0023 E). The token goes to the root side
  // once and is never shown again.
  let { errorText }: { errorText: (code: string) => string } = $props();

  let list = $state<RegistrySignIn[] | null>(null);
  let adding = $state(false);
  let removing = $state<RegistrySignIn | null>(null);
  let registry = $state('docker.io');
  let user = $state('');
  let token = $state('');
  let busy = $state(false);
  let error = $state<string | null>(null);
  let alive = true;
  onDestroy(() => (alive = false));
  onMount(() => void load());

  async function load(): Promise<void> {
    const r = await fetchRegistries();
    if (!alive) return;
    if (r.ok) list = r.value;
    else error = errorText(r.code);
  }

  async function add(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || !registry.trim() || !user.trim() || !token) return;
    if ((await auth?.confirm()) === false) return;
    busy = true;
    error = null;
    const r = await withAdmin(
      () => addRegistry(registry.trim().toLowerCase(), user.trim(), token),
      (x) => !x.ok && x.code === 'admin_required',
    );
    if (!alive) return;
    busy = false;
    if (r === null) return;
    if (!r.ok) {
      error = errorText(r.code);
      return;
    }
    close();
    await load();
  }

  async function remove(): Promise<void> {
    const id = removing!.id;
    busy = true;
    error = null;
    const r = await withAdmin(
      () => removeRegistry(id),
      (x) => !x.ok && x.code === 'admin_required',
    );
    if (!alive) return;
    busy = false;
    removing = null;
    if (r !== null && !r.ok) error = errorText(r.code);
    await load();
  }

  function close(): void {
    adding = false;
    token = '';
    user = '';
    error = null;
  }
  let auth = $state<ReturnType<typeof AdminField>>();
</script>

<!-- Rows of the card "updates and sign-ins"; the card around them is the page's. -->
<ActionRow title={t.regTitle} text={t.regSub}>
  <button type="button" disabled={busy || list === null || list.length >= 8} onclick={() => (adding = true)} data-testid="reg-add">{t.regAddShort}</button>
</ActionRow>
{#each list ?? [] as r (r.id)}
  <ActionRow title={r.registry} text={r.user}>
    <button type="button" disabled={busy} onclick={() => (removing = r)} data-testid="reg-remove">{t.appsRemove}</button>
  </ActionRow>
{/each}
{#if error && !adding}<Notice tone="critical" role="alert"><p>{error}</p></Notice>{/if}

{#if adding}
  <Dialog id="reg-dialog" title={t.regAdd} {busy} onclose={close}>
    <form novalidate autocomplete="off" onsubmit={(e) => void add(e)}>
      <FormField id="reg-registry" label={t.regRegistry} help={t.regRegistryHelp} autocomplete="off" bind:value={registry} />
      <FormField id="reg-user" label={t.pkgRowUser} autocomplete="off" bind:value={user} />
      <FormField id="reg-token" type="password" label={t.regToken} help={t.regTokenHelp} autocomplete="off" bind:value={token} />
      <AdminField bind:this={auth} />
      {#if error}<Notice tone="critical" role="alert"><p>{error}</p></Notice>{/if}
      <div class="buttons">
        <button type="submit" class="primary" disabled={busy || !registry.trim() || !user.trim() || !token} data-testid="reg-save">{busy ? t.ownChecking : t.regSave}</button>
        <button type="button" disabled={busy} onclick={close}>{t.plgCancel}</button>
      </div>
    </form>
  </Dialog>
{/if}

{#if removing}
  <Dialog id="reg-remove-dialog" title={t.appsRemove} {busy} onclose={() => (removing = null)}>
    <p>{fmt('regConfirmRemove', { name: removing.registry })}</p>
    <AdminField bind:this={auth} />
    <div class="buttons">
      <button type="button" class="primary" disabled={busy} onclick={async () => (await auth?.confirm()) !== false && void remove()} data-testid="reg-remove-confirm">{t.appsRemove}</button>
      <button type="button" disabled={busy} onclick={() => (removing = null)}>{t.plgCancel}</button>
    </div>
  </Dialog>
{/if}

<style>
  form {
    display: grid;
    gap: var(--space-4);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }
</style>
