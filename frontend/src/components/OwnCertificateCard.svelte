<script lang="ts">
  import { withAdmin } from '../lib/admin.svelte';
  import { t } from '../lib/i18n';
  import { qrPath } from '../lib/qr';
  import { colonHex, lanUrl, setOwnCa, type SettingsView } from '../lib/settings';
  import { settingsErrorText } from '../lib/settingsErrors';
  import Badge from './Badge.svelte';
  import Card from './Card.svelte';
  import FormMessage from './FormMessage.svelte';
  import CopyButton from './CopyButton.svelte';
  import { caSystemOf, caSystems, fetchCaBase64, linuxChromeCommand, linuxCommand, macCommand, windowsCommand, type CaSystem } from '../lib/caCommands';

  // The own certificate authority (ADR 0012 A9): one switch and, per system,
  // the shortest way to trust it. A browser cannot set trust itself, so a
  // computer gets a command to copy and a phone gets steps. The service serves
  // /ca.crt.
  let { view, onview }: { view: SettingsView; onview: (v: SettingsView) => void } = $props();

  let busy = $state(false);
  let asking = $state(false);
  let error = $state<string | null>(null);

  const names: Record<CaSystem, string> = { mac: 'Mac', iphone: 'iPhone', windows: 'Windows', linux: 'Linux', android: 'Android' };
  let system = $state<CaSystem>(caSystemOf(navigator.userAgent));
  let der = $state<string | null>(null);
  $effect(() => {
    der = null;
    if (view.own_ca !== 'on' || !view.ca_sha256) return;
    void fetchCaBase64().then((v) => (der = v));
  });

  // IPv4 first: it is the address a phone types and reaches most surely.
  const address = $derived(view.addresses.find((a) => !a.includes(':')) ?? view.addresses[0]);
  // Over plain HTTP: a phone does not load a file over HTTPS it does not trust yet.
  const picture = $derived(view.own_ca === 'on' && address ? qrPath(`${lanUrl(address).replace(/^https/, 'http')}/ca.crt`) : null);
  // One certificate for every way in: the name, the LAN and the tailnet addresses.
  const covered = $derived([
    ...(view.hostname?.name ? [`${view.hostname.name}.local`] : []),
    ...view.addresses,
    ...(view.tailnet?.addresses ?? []),
  ]);

  async function change(on: boolean): Promise<void> {
    if (busy) return;
    busy = true;
    error = null;
    const r = await withAdmin(
      () => setOwnCa(on),
      (x) => !x.ok && x.code === 'admin_required',
    );
    busy = false;
    if (r === null) return;
    asking = false;
    if (r.ok) onview(r.view);
    else error = settingsErrorText(r.code);
  }
</script>

{#snippet download()}<a class="download" href="/ca.crt" download="oarfish-ca.crt">{t.caDownload}</a>{/snippet}

{#snippet command(text: string)}
  <div class="command">
    <code data-testid="ca-command">{text}</code>
    <CopyButton value={text} label={t.caCopy} />
  </div>
{/snippet}

<Card id="own-ca" title={t.caHeading} icon="lock" data-testid="own-ca-card">
  <div class="stack">
    <div class="line">
      <span>{view.own_ca === 'on' ? t.caOnHint : t.caOffHint}</span>
      <Badge tone={view.own_ca === 'on' ? 'success' : 'neutral'}>{view.own_ca === 'on' ? t.setOn : t.setOff}</Badge>
    </div>

    {#if view.own_ca === 'on'}
      <p class="secondary covered" data-testid="ca-covered">{t.caValidFor} {covered.join(' · ')}</p>
      <div class="seg" role="group" aria-label={t.caSystemLabel}>
        {#each caSystems as s (s)}
          <button type="button" aria-pressed={system === s} onclick={() => (system = s)}>{names[s]}</button>
        {/each}
      </div>

      {#if system === 'mac'}
        {#if der}{@render command(macCommand(der))}{/if}
        <ol>
          <li>{t.caMac1}</li>
          <li>{t.caMac2}</li>
          <li>{t.caRestartMac}</li>
        </ol>
        <details>
          <summary>{t.caByHand}</summary>
          <div>{@render download()}</div>
          <ol>
            <li>{t.caMacHand1}</li>
            <li>{t.caMacHand2}</li>
            <li>{t.caMacHand3}</li>
            <li>{t.caMacHand4}</li>
            <li>{t.caRestartMac}</li>
          </ol>
        </details>
      {:else if system === 'iphone'}
        <div class="phone">
          {#if picture}
            <svg class="qr" viewBox={`0 0 ${picture.size} ${picture.size}`} role="img" aria-label={t.caQrLabel}>
              <rect width={picture.size} height={picture.size} fill="var(--color-qr-paper)" />
              <path d={picture.path} fill="var(--color-qr-ink)" />
            </svg>
          {/if}
          <div class="beside">
            <p>{t.caIosScan}</p>
            <p class="secondary">{t.caIosAirdrop}</p>
            <div>{@render download()}</div>
          </div>
        </div>
        <ol>
          <li>{t.caIos1}</li>
          <li>{t.caIos2}</li>
          <li>{t.caIos3}</li>
        </ol>
      {:else if system === 'windows'}
        {#if der}{@render command(windowsCommand(der))}{/if}
        <ol>
          <li>{t.caWin1}</li>
          <li>{t.caWin2}</li>
          <li>{t.caWin3}</li>
        </ol>
        <details>
          <summary>{t.caByHand}</summary>
          <div>{@render download()}</div>
          <p>{t.caWinHand}</p>
        </details>
      {:else if system === 'linux'}
        <p>{t.caLinux1}</p>
        {#if der}{@render command(linuxCommand(der))}{/if}
        <p>{t.caLinux2}</p>
        {@render command(linuxChromeCommand)}
        <p class="secondary">{t.caLinuxFirefox}</p>
        <div>{@render download()}</div>
      {:else}
        <div>{@render download()}</div>
        <ol>
          <li>{t.caAndroid1}</li>
          <li>{t.caAndroid2}</li>
        </ol>
        <p class="secondary">{t.caAndroidNote}</p>
      {/if}

      <details>
        <summary>{t.caFingerprint}</summary>
        <p class="fingerprint num" data-testid="ca-fingerprint">{colonHex(view.ca_sha256 ?? '')}</p>
      </details>
    {/if}

    {#if asking}
      <p data-testid="ca-off-confirm">{t.caOffWarning}</p>
      <div class="buttons">
        <button type="button" class="primary" disabled={busy} onclick={() => void change(false)}>{t.caSwitchOff}</button>
        <button type="button" disabled={busy} onclick={() => (asking = false)}>{t.setCancel}</button>
      </div>
    {:else if view.own_ca === 'on'}
      <div><button type="button" disabled={busy || view.pending !== null} onclick={() => (asking = true)}>{t.caSwitchOff}</button></div>
    {:else}
      <div><button type="button" disabled={busy || view.pending !== null} onclick={() => void change(true)}>{t.caSwitchOn}</button></div>
    {/if}

    {#if error}<FormMessage tone="critical" testid="ca-message">{error}</FormMessage>{/if}
  </div>
</Card>

<style>
  .stack {
    font-size: var(--text-sm);
  }

  .line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .seg {
    display: flex;
    flex-wrap: wrap;
    gap: 2px;
    padding: 3px;
    background: var(--color-surface-muted);
    border-radius: 1.25rem;
  }

  .seg button {
    flex: 1 0 auto;
    border-color: transparent;
    background: transparent;
    border-radius: var(--radius-full);
    box-shadow: none;
  }

  .seg button[aria-pressed='true'] {
    background: var(--color-surface);
    border-color: var(--color-border-strong);
    font-weight: var(--weight-semibold);
  }

  .command {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  code {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    padding: var(--space-2);
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-md);
    font-size: var(--text-xs);
  }

  .command :global(button) {
    flex: none;
  }

  ol {
    margin: 0;
    padding-left: var(--space-5);
    display: grid;
    gap: var(--space-1);
  }

  .download {
    display: inline-flex;
    align-items: center;
    min-height: 2.25rem;
    font-weight: var(--weight-semibold);
  }

  .phone {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    gap: var(--space-3);
  }

  .beside {
    flex: 1 1 12rem;
  }

  .qr {
    width: 8rem;
    height: auto;
    border-radius: var(--radius-md);
  }

  .secondary {
    color: var(--color-text-secondary);
  }

  .covered,
  .fingerprint {
    overflow-wrap: anywhere;
  }

  /* Phone: the download link is a touch target of at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    .download {
      min-height: var(--target-touch);
    }
  }
</style>
