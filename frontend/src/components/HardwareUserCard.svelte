<script lang="ts">
  import { withAdmin } from '../lib/admin.svelte';
  import { filesAvailable, keepPlace } from '../lib/files.svelte';
  import { ownPlace, unlinkUser, userErrorText, userLink } from '../lib/hardwareUser.svelte';
  import { fmt, t } from '../lib/i18n';
  import Card from './Card.svelte';
  import FormMessage from './FormMessage.svelte';
  import UserChoice from './UserChoice.svelte';

  // The card "Lokaler Benutzer" of the page Konto (ADR 0021 section 6).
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

<Card id="hardware-user" title={t.huTitle} icon="user">
  {#if name === ''}
    <UserChoice />
  {:else}
    <div class="line" data-testid="hardware-user">
      <strong>{name}</strong>
      <span class="secondary">{fmt(userLink()?.made ? 'huMade' : 'huExisting', { name })}</span>
      <span class="buttons">
        {#if asking}
          <button type="button" disabled={busy} onclick={() => void unlink()}>{t.huUnlinkYes}</button>
          <button type="button" onclick={() => (asking = false)}>{t.accCancel}</button>
        {:else}
          {#if filesAvailable()}<button type="button" onclick={openFolder}>{t.huOpenFolder}</button>{/if}
          <button type="button" onclick={() => (asking = true)}>{t.huUnlink}</button>
        {/if}
      </span>
    </div>
    {#if asking}<p class="secondary" role="status">{t.huUnlinkAsk}</p>{/if}
    {#if error}<FormMessage tone="critical">{error}</FormMessage>{/if}
  {/if}
</Card>

<style>
  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2) var(--space-3);
    font-size: var(--text-sm);
  }

  .line .secondary {
    flex: 1;
    min-width: 9rem;
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .secondary {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }
</style>
