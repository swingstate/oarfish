<script lang="ts">
  import { onMount } from 'svelte';
  import { loadUserLink, userLink } from '../lib/hardwareUser.svelte';
  import { t } from '../lib/i18n';
  import Card from './Card.svelte';
  import SshAccessCard from './SshAccessCard.svelte';
  import SshKeysCard from './SshKeysCard.svelte';

  // SSH on the page Netzwerk: the access and the keys of the linked user, side
  // by side. The keys are read again after SSH changed.
  const linked = $derived(userLink()?.reason === '' ? userLink()!.name : '');
  let changes = $state(0);

  onMount(() => void loadUserLink());
</script>

<div class="ssh-grid" data-testid="ssh-settings">
  <SshAccessCard onchange={() => changes++} />
  {#if linked}
    {#key `${linked} ${changes}`}<SshKeysCard user={linked} />{/key}
  {:else}
    <Card id="ssh-keys" title={t.skTitle} icon="link">
      {#if userLink()?.reason === ''}
        <p class="secondary" data-testid="ssh-no-user">{t.sshNoUser} <a href="#/account">{t.sshToAccount}</a></p>
      {:else}
        <p class="secondary">{t.sshKeysUnavailable}</p>
      {/if}
    </Card>
  {/if}
</div>

<style>
  .ssh-grid {
    display: grid;
    gap: var(--grid-gap);
    grid-template-columns: minmax(0, 1fr);
    margin-top: var(--grid-gap);
  }

  @media (min-width: 70rem) {
    .ssh-grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }

  .secondary {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }
</style>
