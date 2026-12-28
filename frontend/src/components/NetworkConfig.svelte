<script lang="ts">
  import { onMount } from 'svelte';
  import { withAdmin } from '../lib/admin.svelte';
  import { fmt, t } from '../lib/i18n';
  import { changeNetwork, fetchNetwork, isPrivateIPv4, netErrorText, splitServers, testNetwork, type NetChange, type NetLink, type NetState, type NetTest } from '../lib/netconfig';
  import Badge from './Badge.svelte';
  import Card from './Card.svelte';
  import Dialog from './Dialog.svelte';
  import FormMessage from './FormMessage.svelte';

  // Network settings (ORB-NET-006 to -009; ADR 0028 W3, W5). A change of the
  // address, of the DNS servers or of "Wi-Fi off with cable" holds for 3 minutes
  // and is taken back by the hardware unless it is kept here. The countdown only
  // shows that time; the page decides nothing.
  type Edit =
    | { kind: 'dns'; link: NetLink }
    | { kind: 'ipv4'; link: NetLink }
    | { kind: 'wifi' }
    | { kind: 'forget'; id: string; name: string }
    | { kind: 'cable'; on: boolean };

  let info = $state<NetState | null>(null);
  let left = $state(0);
  let busy = $state(false);
  let error = $state<string | null>(null);
  let expired = $state(false);
  let editing = $state<Edit | null>(null);
  let own = $state(false);
  let servers = $state('');
  let address = $state('');
  let prefix = $state('24');
  let router = $state('');
  let name = $state('');
  let hasPassword = $state(false);
  let password: HTMLInputElement | undefined = $state();
  let alive = true;
  let test = $state<NetTest | null>(null);
  let testing = $state(false);
  let testFailed = $state(false);
  let showTest = $state(false);
  // The waiting change that was tested already.
  let tested = '';
  // An answer to an older test is dropped.
  let round = 0;

  async function load(): Promise<void> {
    const r = await fetchNetwork();
    if (!alive || !r) return;
    info = r;
    left = r.pending?.remaining_seconds ?? 0;
    expired ||= r.expired;
    // A change on trial is tested by itself, once.
    const waiting = r.pending ? `${r.pending.kind} ${r.pending.interface}` : '';
    if (waiting !== tested) {
      tested = waiting;
      test = null;
      testFailed = false;
      testing = false;
      round++;
      // The result comes up by itself, in its own window.
      showTest = !!waiting;
      if (waiting) void check();
    }
  }

  async function check(): Promise<void> {
    const mine = ++round;
    testing = true;
    testFailed = false;
    const r = await testNetwork();
    if (!alive || mine !== round) return;
    testing = false;
    test = r;
    testFailed = r === null;
  }

  const good = $derived(!!test && test.resolve && test.internet && test.servers.every((s) => s.ok));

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

  async function run(c: NetChange): Promise<void> {
    // Out of the way of the password window.
    showTest = false;
    busy = true;
    error = null;
    expired = false;
    const r = await withAdmin(() => changeNetwork(c), (x) => !x.ok && x.code === 'admin_required');
    if (alive) await load();
    busy = false;
    // After a new address the answer of this request cannot arrive: that is not
    // a failure, the dialog has named the new address.
    if (r && !r.ok && !(c.action === 'ipv4' && r.code === 'network')) error = netErrorText(r.code, r.retryAfter);
  }

  function open(what: Edit): void {
    error = null;
    hasPassword = false;
    name = '';
    if (what.kind === 'dns') {
      own = what.link.own;
      servers = what.link.own ? what.link.dns.join(', ') : '';
    } else if (what.kind === 'ipv4') {
      own = what.link.fixed;
      const [a, p] = what.link.address.split('/');
      address = a ?? '';
      prefix = p ?? '24';
      router = what.link.router;
      servers = what.link.dns.filter((s) => !s.includes(':')).join(', ');
    }
    editing = what;
  }

  function close(): void {
    if (!busy) editing = null;
  }

  const ready = $derived.by(() => {
    if (!editing) return false;
    switch (editing.kind) {
      case 'dns':
        return !own || splitServers(servers).length > 0;
      case 'ipv4':
        return !own || (isPrivateIPv4(address.trim()) && isPrivateIPv4(router.trim()) && /^([89]|[12]\d|30)$/.test(prefix.trim()) && splitServers(servers).length > 0);
      case 'wifi':
        return name !== '' && hasPassword;
      default:
        return true;
    }
  });

  function change(e: Edit): NetChange {
    switch (e.kind) {
      case 'dns':
        return { action: 'dns', interface: e.link.name, servers: own ? splitServers(servers) : [] };
      case 'ipv4':
        return own
          ? { action: 'ipv4', interface: e.link.name, address: `${address.trim()}/${prefix.trim()}`, router: router.trim(), servers: splitServers(servers) }
          : { action: 'ipv4', interface: e.link.name, address: '', router: '', servers: [] };
      case 'wifi':
        return { action: 'wifi_add', name, password: password?.value ?? '' };
      case 'forget':
        return { action: 'wifi_forget', id: e.id };
      case 'cable':
        return { action: 'cable_only', on: e.on };
    }
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (busy || !editing || !ready) return;
    const c = change(editing);
    if (password) password.value = '';
    hasPassword = false;
    await run(c);
    editing = null;
  }

  function testNow(): void {
    showTest = true;
    void check();
  }

  const clock = $derived(`${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`);
  const pendingText = $derived(
    !info?.pending ? '' : info.pending.kind === 'cable' ? fmt('wfPendingCable', { time: clock }) : fmt(info.pending.kind === 'ipv4' ? 'ipPending' : 'dnsPending', { name: info.pending.interface, time: clock }),
  );
  const kind = (l: NetLink) => (l.wifi ? t.dnsWifi : t.dnsCable);
  const bare = (a: string) => a.split('/')[0] ?? '';
  // Where the page is found after a new address.
  const newPage = $derived(typeof location === 'undefined' ? '' : `${location.protocol}//${address.trim()}${location.port ? ':' + location.port : ''}/`);
  const pendingPage = $derived(info?.pending?.address ? `${location.protocol}//${bare(info.pending.address)}${location.port ? ':' + location.port : ''}/#/network/settings` : '');

  const title = $derived(
    !editing
      ? ''
      : editing.kind === 'dns'
        ? fmt('dnsDialogTitle', { name: editing.link.name })
        : editing.kind === 'ipv4'
          ? fmt('ipDialogTitle', { name: editing.link.name })
          : editing.kind === 'wifi'
            ? t.wfAddTitle
            : editing.kind === 'forget'
              ? fmt('wfForgetTitle', { name: editing.name })
              : editing.on
                ? t.wfCableOnTitle
                : t.wfCableOffTitle,
  );
  const action = $derived(!editing ? '' : editing.kind === 'wifi' ? t.wfAdd : editing.kind === 'forget' ? t.wfForget : t.dnsApply);
</script>

{#snippet step(ok: boolean, label: string, note = '')}
  <li><Badge tone={ok ? 'success' : 'critical'}>{ok ? t.ntOk : t.ntFail}</Badge> <span>{label}</span> <span class="secondary">{note}</span></li>
{/snippet}

{#snippet decide()}
  <button type="button" disabled={busy} onclick={() => void run({ action: 'revert' })}>{t.dnsRevert}</button>
  <button type="button" class="primary" disabled={busy || left === 0} onclick={() => void run({ action: 'confirm' })}>{t.dnsKeep}</button>
{/snippet}

{#if info?.pending}
  <div class="pending head" role="status" data-testid="net-pending">
    <p>
      {pendingText}
      {#if pendingPage}<a href={pendingPage}>{pendingPage}</a>{/if}
    </p>
    <div class="buttons">
      {#if test && !testing}<Badge tone={good ? 'success' : 'critical'}>{good ? t.ntOk : t.ntFail}</Badge>{/if}
      <button type="button" onclick={() => (showTest = true)}>{t.ntShow}</button>
      {@render decide()}
    </div>
  </div>
{/if}
{#if expired}<FormMessage tone="warning" testid="net-expired">{t.dnsExpired}</FormMessage>{/if}
{#if error}<FormMessage tone="critical" testid="net-error">{error}</FormMessage>{/if}

<div class="grid">
  <Card id="connections" title={t.ipTitle} icon="network" data-testid="connections-card">
    {#snippet aside()}
      {#if info && info.reason === '' && info.backend !== '' && info.links.length > 0 && !info.pending}
        <button type="button" disabled={busy} onclick={testNow}>{t.ntRun}</button>
      {/if}
    {/snippet}
    {#if info === null}
      <p class="secondary">{t.setLoading}</p>
    {:else if info.reason !== ''}
      <p class="secondary" data-testid="net-unavailable">{info.reason === 'needs_component_set' ? t.dnsNeedsUpdate : t.dnsUnavailable}</p>
    {:else if info.backend === '' || info.links.length === 0}
      <p class="secondary" data-testid="net-unsupported">{t.dnsUnsupported}</p>
    {:else}
      {#each info.links as link (link.name)}
        <div class="link">
          <p class="key">{kind(link)} <span class="secondary">{link.name}</span></p>
          <div class="row">
            <span class="label">{t.ipAddress}</span>
            <span class="value num" data-testid="address-{link.name}">{bare(link.address) || t.dnsNone}</span>
            <span class="secondary">{link.locked ? t.ipLocked : link.fixed ? t.ipFixed : t.dnsAutomatic}</span>
            {#if !link.locked}
              <button type="button" disabled={busy || !!info.pending} onclick={() => open({ kind: 'ipv4', link })} aria-label={fmt('ipChangeFor', { name: link.name })}>{t.dnsChange}</button>
            {/if}
          </div>
          <div class="row">
            <span class="label">{t.dnsTitle}</span>
            <span class="value num" data-testid="dns-{link.name}">{link.dns.join(', ') || t.dnsNone}</span>
            <span class="secondary">{info.pending?.kind === 'dns' && info.pending.interface === link.name ? t.ntOnTrial : link.own ? t.dnsOwn : t.dnsAutomatic}</span>
            <button type="button" disabled={busy || !!info.pending} onclick={() => open({ kind: 'dns', link })} aria-label={fmt('dnsChangeFor', { name: link.name })}>{t.dnsChange}</button>
          </div>
        </div>
      {/each}
    {/if}
  </Card>

  <Card id="wifi" title={t.dnsWifi} icon="network" data-testid="wifi-card">
    {#if info === null}
      <p class="secondary">{t.setLoading}</p>
    {:else if info.reason !== '' || info.backend === ''}
      <p class="secondary">{info.reason === 'needs_component_set' ? t.dnsNeedsUpdate : t.wfUnavailable}</p>
    {:else if !info.hasWifi}
      <p class="secondary" data-testid="wifi-none">{t.wfNone}</p>
    {:else}
      <div class="row">
        <span class="label wide">{t.wfCable}</span>
        <Badge tone={info.cableOnly ? 'success' : 'neutral'}>{info.cableOnly ? t.setOn : t.setOff}</Badge>
        <button
          type="button"
          disabled={busy || !!info.pending || (!info.cableOnly && !info.cableReady)}
          onclick={() => open({ kind: 'cable', on: !info!.cableOnly })}>{info.cableOnly ? t.sshSwitchOff : t.sshSwitchOn}</button>
      </div>
      {#if !info.cableOnly && !info.cableReady}<p class="secondary" data-testid="wifi-no-cable">{t.wfNeedsCable}</p>{/if}
      <p class="key">{t.wfFurther}</p>
      {#each info.wifi as w (w.id)}
        <div class="row">
          <span class="value">{w.name}</span>
          <button type="button" disabled={busy || !!info.pending} onclick={() => open({ kind: 'forget', id: w.id, name: w.name })} aria-label={fmt('wfForgetFor', { name: w.name })}>{t.wfForget}</button>
        </div>
      {:else}
        <p class="secondary">{t.wfEmpty}</p>
      {/each}
      <div><button type="button" disabled={busy || !!info.pending} onclick={() => open({ kind: 'wifi' })}>{t.wfAddTitle}</button></div>
    {/if}
  </Card>
</div>

{#if showTest && !editing}
  <Dialog id="net-test" title={t.ntTitle} onclose={() => (showTest = false)}>
    {#if info?.pending}<p>{pendingText}</p>{/if}
    {#if testing}
      <p class="secondary" data-testid="net-testing">{t.ntRunning}</p>
    {:else if testFailed}
      <p class="secondary" data-testid="net-test-none">{t.ntNone}</p>
    {:else if test}
      <ul class="steps" data-testid="net-test">
        {#each test.servers as s (s.address)}
          {@render step(s.ok, fmt('ntServer', { address: s.address }), s.ok ? `${s.ms} ms` : '')}
        {/each}
        {@render step(test.resolve, t.ntResolve, test.name)}
        {@render step(test.internet, t.ntInternet)}
      </ul>
      {#if info?.pending}<p class="verdict" data-testid="net-verdict">{good ? t.ntGood : t.ntBad}</p>{/if}
    {/if}
    <div class="end">
      <button type="button" onclick={() => (showTest = false)}>{t.ntClose}</button>
      <button type="button" disabled={testing} onclick={() => void check()}>{t.ntAgain}</button>
      {#if info?.pending}{@render decide()}{/if}
    </div>
  </Dialog>
{/if}

{#if editing}
  <Dialog id="net-change" {title} {busy} onclose={close}>
    <form novalidate onsubmit={submit} autocomplete="off">
      {#if editing.kind === 'dns' || editing.kind === 'ipv4'}
        <label class="check"><input type="radio" name="net-mode" checked={!own} onchange={() => (own = false)} disabled={busy} />{editing.kind === 'dns' ? t.dnsUseAutomatic : t.ipUseAutomatic}</label>
        <label class="check"><input type="radio" name="net-mode" checked={own} onchange={() => (own = true)} disabled={busy} />{editing.kind === 'dns' ? t.dnsUseOwn : t.ipUseFixed}</label>
        {#if own && editing.kind === 'ipv4'}
          <label for="net-address">{t.ipAddress}</label>
          <input id="net-address" type="text" inputmode="decimal" spellcheck="false" bind:value={address} disabled={busy} />
          <label for="net-prefix">{t.ipPrefix}</label>
          <input id="net-prefix" type="text" inputmode="numeric" bind:value={prefix} disabled={busy} />
          <label for="net-router">{t.ipRouter}</label>
          <input id="net-router" type="text" inputmode="decimal" spellcheck="false" bind:value={router} disabled={busy} />
        {/if}
        {#if own}
          <label for="net-servers">{editing.kind === 'dns' ? t.dnsServers : t.dnsTitle}</label>
          <input id="net-servers" type="text" inputmode="decimal" spellcheck="false" bind:value={servers} disabled={busy} />
          <p class="secondary">{t.dnsServersHint}</p>
        {/if}
        {#if editing.kind === 'ipv4' && own && isPrivateIPv4(address.trim())}<p>{fmt('ipNewPage', { address: newPage })}</p>{/if}
        {#if editing.kind === 'ipv4' && !own}<p>{t.ipBackToAutomatic}</p>{/if}
        <p>{t.dnsTrial}</p>
      {:else if editing.kind === 'wifi'}
        <label for="net-wifi-name">{t.wfName}</label>
        <input id="net-wifi-name" type="text" spellcheck="false" bind:value={name} disabled={busy} />
        <label for="net-wifi-password">{t.wfPassword}</label>
        <input id="net-wifi-password" type="password" autocomplete="off" bind:this={password} oninput={() => (hasPassword = (password?.value.length ?? 0) >= 8)} disabled={busy} />
        <p class="secondary">{t.wfPasswordHint}</p>
        <p>{info?.backend === 'networkd' ? t.wfAfterRestart : t.wfKeepsActive}</p>
      {:else if editing.kind === 'forget'}
        <p>{t.wfForgetText}</p>
      {:else}
        <p>{editing.on ? t.wfCableOnText : t.wfCableOffText}</p>
        {#if editing.on}<p>{t.dnsTrial}</p>{/if}
      {/if}
      <div class="end">
        <button type="button" onclick={close} disabled={busy}>{t.accCancel}</button>
        <button type="submit" class="primary" disabled={busy || !ready}>{busy ? t.huWorking : action}</button>
      </div>
    </form>
  </Dialog>
{/if}

<style>
  .grid {
    display: grid;
    gap: var(--grid-gap);
    grid-template-columns: minmax(0, 1fr);
  }

  @media (min-width: 70rem) {
    .grid {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }

  .row,
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-3);
  }

  .row {
    column-gap: var(--space-2);
    padding: var(--space-1) 0;
    font-size: var(--text-sm);
  }

  .link {
    padding-bottom: var(--space-2);
    border-bottom: 1px solid var(--color-border);
  }

  .key {
    margin: var(--space-2) 0 0;
    font-weight: var(--weight-medium);
  }

  .label {
    min-width: 4.5rem;
  }

  .wide,
  .value {
    flex: 1;
  }

  .pending {
    margin-bottom: var(--grid-gap);
    padding: var(--space-2) var(--space-3);
    background: var(--color-surface-soft);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
  }

  .pending p {
    margin: 0;
  }

  .verdict {
    font-weight: var(--weight-medium);
  }

  .steps {
    display: grid;
    gap: var(--space-1);
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--text-sm);
  }

  .buttons,
  .end {
    display: flex;
    align-items: center;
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

  input[type='text'],
  input[type='password'] {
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
