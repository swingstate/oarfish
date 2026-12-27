<script lang="ts">
  import { withAdmin } from '../lib/admin.svelte';
  import { t } from '../lib/i18n';
  import { qrPath } from '../lib/qr';
  import { colonHex, lanUrl, setOwnCa, type SettingsView } from '../lib/settings';
  import { settingsErrorText } from '../lib/settingsErrors';
  import Badge from './Badge.svelte';
  import Card from './Card.svelte';
  import FormMessage from './FormMessage.svelte';

  // The own certificate authority (ADR 0012 A9): one switch, the download, the
  // QR code for a phone and the steps. The service serves /ca.crt.
  let { view, onview }: { view: SettingsView; onview: (v: SettingsView) => void } = $props();

  let busy = $state(false);
  let asking = $state(false);
  let error = $state<string | null>(null);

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

<Card id="own-ca" title={t.caHeading} icon="lock" data-testid="own-ca-card">
  <div class="stack">
    <div class="line">
      <span>{view.own_ca === 'on' ? t.caOnHint : t.caOffHint}</span>
      <Badge tone={view.own_ca === 'on' ? 'success' : 'neutral'}>{view.own_ca === 'on' ? t.setOn : t.setOff}</Badge>
    </div>

    {#if view.own_ca === 'on'}
      <p class="secondary covered" data-testid="ca-covered">{t.caValidFor} {covered.join(' · ')}</p>
      <div class="buttons">
        <a class="download" href="/ca.crt" download="oarfish-ca.crt">{t.caDownload}</a>
      </div>
      {#if picture}
        <p class="secondary">{t.caScan}</p>
        <svg class="qr" viewBox={`0 0 ${picture.size} ${picture.size}`} role="img" aria-label={t.caQrLabel}>
          <rect width={picture.size} height={picture.size} fill="var(--color-qr-paper)" />
          <path d={picture.path} fill="var(--color-qr-ink)" />
        </svg>
      {/if}
      <details>
        <summary>{t.caSteps}</summary>
        <dl>
          <dt>iPhone, iPad</dt>
          <dd>{t.caStepsIos}</dd>
          <dt>Mac</dt>
          <dd>{t.caStepsMac}</dd>
          <dt>Windows</dt>
          <dd>{t.caStepsWindows}</dd>
          <dt>Firefox</dt>
          <dd>{t.caStepsFirefox}</dd>
        </dl>
      </details>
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

  .download {
    display: inline-flex;
    align-items: center;
    min-height: 2.25rem;
    font-weight: var(--weight-semibold);
  }

  .qr {
    width: min(10rem, 100%);
    height: auto;
    border-radius: var(--radius-lg);
  }

  dt,
  .secondary {
    color: var(--color-text-secondary);
  }

  dd {
    margin: 0 0 var(--space-2);
  }

  .covered,
  .fingerprint {
    overflow-wrap: anywhere;
  }
</style>
