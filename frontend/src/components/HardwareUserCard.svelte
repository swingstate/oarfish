<script lang="ts">
  import type { Snippet } from 'svelte';
  import { withAdmin } from '../lib/admin.svelte';
  import { filesAvailable, keepPlace } from '../lib/files.svelte';
  import { ownPlace, unlinkUser, userErrorText, userLink } from '../lib/hardwareUser.svelte';
  import { t } from '../lib/i18n';
  import Card from './Card.svelte';
  import FormMessage from './FormMessage.svelte';
  import UserChoice from './UserChoice.svelte';

  // The card "Lokaler Benutzer" of the page Konto (ADR 0021 section 6).
  // Its children are further rows, shown below the user.
  interface Props {
    wide?: boolean;
    children?: Snippet;
  }
  let { wide = false, children }: Props = $props();

  let asking = $state(false);
  let busy = $state(false);
  let error = $state<string | null>(null);

  const name = $derived(userLink()?.name ?? '');

  function openFolder(): void {
    const own = ownPlace();
    if (!own) return;
    keepPlace(0, own);
    location.hash = '#/files';
  }

  async function unlink(): Promise<void> {
    busy = true;
    error = null;
    const r = await withAdmin(() => unlinkUser(), (x) => !x.ok && x.code === 'admin_required');
    busy = false;
    if (r === null) return;
    asking = false;
    if (!r.ok) error = userErrorText(r.code, r.retryAfter);
  }
</script>

<Card id="hardware-user" title={t.huTitle} icon="user" {wide}>
  {#if name === ''}
    <UserChoice />
  {:else}
    <div data-testid="hardware-user">
      <div class="acc-row">
        <span class="acc-key">{t.huUser}</span>
        <span class="acc-value"><strong>{name}</strong>{userLink()?.made ? ` · ${t.huMadeShort}` : ''}</span>
        <span class="acc-actions">
          {#if asking}
            <button type="button" disabled={busy} onclick={() => void unlink()}>{t.huUnlinkYes}</button>
            <button type="button" onclick={() => (asking = false)}>{t.accCancel}</button>
          {:else}
            <button type="button" onclick={() => (asking = true)}>{t.huUnlink}</button>
          {/if}
        </span>
      </div>
      {#if asking}<p class="secondary" role="status">{t.huUnlinkAsk}</p>{/if}
      <div class="acc-row">
        <span class="acc-key">{t.accStartOwn}</span>
        <span class="acc-value">/home/{name}</span>
        {#if filesAvailable()}<span class="acc-actions"><button type="button" onclick={openFolder}>{t.huOpenFolder}</button></span>{/if}
      </div>
    </div>
    {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}
  {/if}
  {@render children?.()}
</Card>

<style>
  .secondary {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }
</style>
