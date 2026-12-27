<script lang="ts">
  import { onMount } from 'svelte';
  import { withAdmin } from '../lib/admin.svelte';
  import { changeDns, dnsErrorText, fetchDns, splitServers, type DnsChange, type DnsLink, type DnsState } from '../lib/dns';
  import { fmt, t } from '../lib/i18n';
  import Card from './Card.svelte';
  import Dialog from './Dialog.svelte';
  import FormMessage from './FormMessage.svelte';

  // DNS servers per interface (ORB-NET-006, -007; ADR 0028 W3). A change holds
  // for 3 minutes and is taken back by the hardware unless it is kept here. The
  // countdown only shows that time; the page decides nothing.
  let info = $state<DnsState | null>(null);
  let left = $state(0);
  let busy = $state(false);
  let error = $state<string | null>(null);
  let expired = $state(false);
  let editing = $state<DnsLink | null>(null);
  let own = $state(false);
  let servers = $state('');
  let alive = true;

  async function load(): Promise<void> {
    const r = await fetchDns();
    if (!alive || !r) return;
    info = r;
    left = r.pending?.remaining_seconds ?? 0;
    expired ||= r.expired;
  }

  onMount(() => {
    void load();
    let over = 0;
    const tick = setInterval(() => {
      if (!info?.pending || busy) return;
      if (left > 0) left -= 1;
      // Ask again when the time is over, every 5 seconds, until the hardware has
      // taken it back.
      if (left === 0 && over++ % 5 === 0) void load();
    }, 1000);
    return () => {
      alive = false;
      clearInterval(tick);
    };
  });

  async function run(c: DnsChange): Promise<boolean> {
    busy = true;
    error = null;
    expired = false;
    const r = await withAdmin(() => changeDns(c), (x) => !x.ok && x.code === 'admin_required');
    if (alive) await load();
    busy = false;
    if (r && !r.ok) error = dnsErrorText(r.code, r.retryAfter);
    return !!r?.ok;
  }

  function edit(link: DnsLink): void {
    error = null;
    own = link.own;
    servers = link.own ? link.dns.join(', ') : '';
    editing = link;
  }

  function close(): void {
    if (!busy) editing = null;
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || !editing || (own && splitServers(servers).length === 0)) return;
    await run({ action: 'dns', interface: editing.name, servers: own ? splitServers(servers) : [] });
    editing = null;
  }

  const clock = $derived(`${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`);
  const kind = (l: DnsLink) => (l.wifi ? t.dnsWifi : t.dnsCable);
</script>

<Card id="dns" title={t.dnsTitle} icon="network" data-testid="dns-card">
  {#if info === null}
    <p class="secondary">{t.setLoading}</p>
  {:else if info.reason !== ''}
    <p class="secondary" data-testid="dns-unavailable">{info.reason === 'needs_component_set' ? t.dnsNeedsUpdate : t.dnsUnavailable}</p>
  {:else if info.backend === '' || info.links.length === 0}
    <p class="secondary" data-testid="dns-unsupported">{t.dnsUnsupported}</p>
  {:else}
    {#if info.pending}
      <div class="pending" role="status" data-testid="dns-pending">
        <p>{fmt('dnsPending', { name: info.pending.interface, time: clock })}</p>
        <div class="buttons">
          <button type="button" disabled={busy} onclick={() => void run({ action: 'revert' })}>{t.dnsRevert}</button>
          <button type="button" class="primary" disabled={busy || left === 0} onclick={() => void run({ action: 'confirm' })}>{t.dnsKeep}</button>
        </div>
      </div>
    {/if}
    {#each info.links as link (link.name)}
      <div class="row">
        <span class="key">{kind(link)} <span class="secondary">{link.name}</span></span>
        <span class="num" data-testid="dns-{link.name}">{link.dns.join(', ') || t.dnsNone}</span>
        <span class="secondary">{link.own ? t.dnsOwn : t.dnsAutomatic}</span>
        <button type="button" disabled={busy || !!info.pending} onclick={() => edit(link)} aria-label={fmt('dnsChangeFor', { name: link.name })}>{t.dnsChange}</button>
      </div>
    {/each}
  {/if}
  {#if expired}<FormMessage tone="warning" testid="dns-expired">{t.dnsExpired}</FormMessage>{/if}
  {#if error}<FormMessage tone="critical" testid="dns-error">{error}</FormMessage>{/if}
</Card>

{#if editing}
  <Dialog id="dns-change" title={fmt('dnsDialogTitle', { name: editing.name })} {busy} onclose={close}>
    <form novalidate onsubmit={submit} autocomplete="off">
      <label class="check"><input type="radio" name="dns-mode" checked={!own} onchange={() => (own = false)} disabled={busy} />{t.dnsUseAutomatic}</label>
      <label class="check"><input type="radio" name="dns-mode" checked={own} onchange={() => (own = true)} disabled={busy} />{t.dnsUseOwn}</label>
      {#if own}
        <label for="dns-servers">{t.dnsServers}</label>
        <input id="dns-servers" type="text" inputmode="decimal" spellcheck="false" bind:value={servers} disabled={busy} />
        <p class="secondary">{t.dnsServersHint}</p>
      {/if}
      <p>{t.dnsTrial}</p>
      <div class="end">
        <button type="button" onclick={close} disabled={busy}>{t.accCancel}</button>
        <button type="submit" class="primary" disabled={busy || (own && splitServers(servers).length === 0)}>{busy ? t.huWorking : t.dnsApply}</button>
      </div>
    </form>
  </Dialog>
{/if}

<style>
  .row,
  .pending {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .row {
    padding: var(--space-2) 0;
    font-size: var(--text-sm);
    border-bottom: 1px solid var(--color-border);
  }

  .key {
    flex: 1;
  }

  .pending {
    padding: var(--space-2) var(--space-3);
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  .pending p {
    margin: 0;
  }

  .buttons,
  .end {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  .secondary {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  form {
    display: grid;
    gap: var(--space-2);
  }

  .check {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  input[type='text'] {
    width: 100%;
    padding: var(--space-2) var(--space-3);
    font: inherit;
    color: var(--color-text);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  button {
    flex: none;
    white-space: nowrap;
  }
</style>
