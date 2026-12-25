<script lang="ts">
  import { onMount } from 'svelte';
  import { fetchAccount, saveProfile, type Account } from '../lib/account';
  import { ensureAdmin } from '../lib/admin.svelte';
  import { fmt, t } from '../lib/i18n';
  import Card from './Card.svelte';
  import FormMessage from './FormMessage.svelte';

  // Settings, card Admin-Modus (ADR 0014 A15): how long the mode lasts after the
  // password. Not shown while the installed components do not know the choice.
  const session = 720; // minutes: the longest life of a session
  const choices = [5, 10, 15, 30, 60, session];

  let account = $state<Account | null>(null);
  let busy = $state(false);
  let failed = $state(false);

  onMount(async () => {
    account = await fetchAccount();
  });

  async function change(event: Event): Promise<void> {
    const box = event.currentTarget as HTMLSelectElement;
    const next = Number(box.value);
    failed = false;
    busy = true;
    const saved = (await ensureAdmin()) ? await saveProfile({ admin_minutes: next }) : account;
    busy = false;
    if (saved) account = saved;
    else failed = true;
    box.value = String(account?.admin_minutes);
  }
</script>

{#if account?.admin_choice}
  <Card id="admin-time" title={t.accAdmin} icon="lock" data-testid="admin-time-card">
    <label>
      <span>{t.adminTime}</span>
      <select value={String(account.admin_minutes)} disabled={busy} onchange={(e) => void change(e)}>
        {#each choices as c (c)}
          <option value={String(c)}>{c === session ? t.adminTimeSession : fmt('adminTimeMinutes', { n: c })}</option>
        {/each}
      </select>
    </label>
    <p class="hint">{account.admin_minutes === session ? t.adminTimeRisk : t.adminTimeNext}</p>
    {#if failed}<FormMessage tone="critical"><p>{t.accSaveFailed}</p></FormMessage>{/if}
  </Card>
{/if}

<style>
  label {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .hint {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }
</style>
