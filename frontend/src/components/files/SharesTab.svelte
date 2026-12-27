<script lang="ts">
  import { ensureAdmin } from '../../lib/admin.svelte';
  import { fmt, t } from '../../lib/i18n';
  import type { MenuEntry } from '../../lib/menu';
  import { changeShare, shareErrorText, type Share } from '../../lib/shares';
  import type { Tone } from '../../lib/ui';
  import Badge from '../Badge.svelte';
  import Dialog from '../Dialog.svelte';
  import FormMessage from '../FormMessage.svelte';
  import Icon from '../Icon.svelte';
  import MenuList from '../MenuList.svelte';

  // The tab "Freigaben" of the page Dateien (ADR 0017 A4, ADR 0020): one card
  // for each share of another machine. Oarfish shares nothing itself.
  interface Props {
    /** null: this hardware cannot connect shares yet. */
    shares: Share[] | null;
    loaded: boolean;
    onreload: () => Promise<void>;
    onconnect: () => void;
    onopen: (name: string) => void;
  }
  let { shares, loaded, onreload, onconnect, onopen }: Props = $props();

  let busy = $state<string | null>(null);
  let error = $state<string | null>(null);
  let menu = $state<string | null>(null);
  let removing = $state<Share | null>(null);
  let opener: HTMLElement | null = null;

  const good = (s: Share) => s.mounted === true && s.reachable;
  const stateOf = (s: Share): { text: string; tone: Tone } =>
    !s.mounted ? { text: t.sharesOff, tone: 'neutral' } : s.reachable ? { text: t.sharesOn, tone: 'success' } : { text: t.sharesSilent, tone: 'warning' };
  const kindName = (s: Share) => (s.kind === 'smb' ? 'SMB' : 'NFS');
  const address = (s: Share) => (s.kind === 'smb' ? `//${s.host}/${s.share}` : `${s.host}:${s.share}`);
  const connected = $derived((shares ?? []).filter(good).length);

  async function run(s: Share, action: 'mount' | 'unmount' | 'remove'): Promise<void> {
    error = null;
    if (!(await ensureAdmin())) return;
    busy = s.id;
    const r = await changeShare({ action, id: s.id });
    busy = null;
    removing = null;
    if (!r.ok) error = `${s.name}: ${shareErrorText(r.code, r.retryAfter)}`;
    await onreload();
  }

  const entries = (s: Share): MenuEntry[] => [
    s.mounted
      ? { id: 'disconnect', label: t.sharesDisconnect, run: () => void run(s, 'unmount') }
      : { id: 'connect', label: t.sharesConnect, run: () => void run(s, 'mount') },
    { id: 'remove', label: t.sharesRemove, run: () => (removing = s) },
  ];
</script>

<div class="head">
  <h2>{t.sharesTitle}</h2>
  <p class="secondary">{t.sharesIntro}</p>
  {#if shares}<button type="button" class="primary" data-testid="share-new" onclick={onconnect}><Icon name="plus" />{t.sharesAdd}</button>{/if}
</div>

{#if error}<FormMessage tone="critical"><p>{error}</p></FormMessage>{/if}
{#if !loaded}
  <p class="secondary" role="status">{t.filesLoading}</p>
{:else if shares === null}
  <p data-testid="shares-unavailable">{t['sharesErr.shares_unavailable']}</p>
{:else if shares.length === 0}
  <p class="secondary" data-testid="shares-none">{t.sharesNone}</p>
{:else}
  <ul data-testid="shares-list">
    {#each shares as s (s.id)}
      {@const now = stateOf(s)}
      <li data-testid="share-{s.name}">
        <div class="top">
          <span class="letter" aria-hidden="true">{s.name.slice(0, 1).toUpperCase()}</span>
          <div class="what">
            <h3>{s.name}</h3>
            <p class="secondary">{kindName(s)} · {address(s)}</p>
          </div>
          <div class="drop">
            <button
              type="button"
              class="dots"
              aria-haspopup="menu"
              aria-expanded={menu === s.id}
              title={t.filesActions}
              aria-label={fmt('filesActionsOf', { name: s.name })}
              disabled={busy !== null}
              onclick={(e) => {
                opener = e.currentTarget;
                menu = menu === s.id ? null : s.id;
              }}><Icon name="more" /></button
            >
            {#if menu === s.id}
              <MenuList
                label={fmt('filesActionsOf', { name: s.name })}
                entries={entries(s)}
                onclose={(back) => {
                  menu = null;
                  if (back) opener?.focus();
                }}
              />
            {/if}
          </div>
        </div>
        <div class="bottom">
          <Badge tone={now.tone} role="status">{busy === s.id ? t.sharesWorking : now.text}</Badge>
          {#if good(s)}
            <button type="button" class="primary" onclick={() => onopen(s.name)}>{t.sharesOpenManager}</button>
          {:else if !s.mounted}
            <button type="button" disabled={busy !== null} onclick={() => void run(s, 'mount')}>{t.sharesConnect}</button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
  <div class="foot">
    <p class="secondary" role="status">{connected === shares.length ? t.sharesAllGood : fmt('filesConnected', { n: String(connected), total: String(shares.length) })}</p>
    <button type="button" onclick={() => void onreload()}>{t.filesRefresh}</button>
  </div>
{/if}

{#if removing}
  {@const s = removing}
  <Dialog id="share-remove" title={t.sharesRemove} busy={busy !== null} onclose={() => (removing = null)}>
    <p>{fmt('sharesRemoveAsk', { name: s.name })}</p>
    <div class="foot end">
      <button type="button" disabled={busy !== null} onclick={() => (removing = null)}>{t.filesDlgCancel}</button>
      <button type="button" class="danger" disabled={busy !== null} data-testid="share-remove-go" onclick={() => void run(s, 'remove')}>{t.sharesRemove}</button>
    </div>
  </Dialog>
{/if}

<style>
  .head,
  .top,
  .bottom,
  .foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-3);
  }

  .head p {
    flex: 1;
    min-width: 12rem;
  }

  .head button {
    display: inline-flex;
    align-items: center;
    gap: var(--space-1);
  }

  h2,
  h3,
  p {
    margin: 0;
  }

  h2 {
    font-size: var(--text-lg);
  }

  h3 {
    font-size: var(--text-md);
    overflow-wrap: anywhere;
  }

  ul {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 24rem), 1fr));
    gap: var(--grid-gap);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: grid;
    gap: var(--space-4);
    min-width: 0;
    padding: var(--space-4);
    background: var(--color-surface);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow-card);
  }

  .top {
    flex-wrap: nowrap;
  }

  .letter {
    display: inline-flex;
    flex: none;
    align-items: center;
    justify-content: center;
    width: 2.25rem;
    height: 2.25rem;
    font-weight: var(--weight-bold);
    color: var(--color-accent-fg);
    background: var(--color-accent);
    border-radius: var(--radius-sm);
  }

  .what {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .drop {
    position: relative;
    flex: none;
  }

  /* The list opens to the left: the button is at the right edge of the card. */
  .drop :global(.list) {
    inset-inline: auto 0;
  }

  .dots {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 2rem;
    padding: 0;
    background: none;
    border-color: transparent;
  }

  .dots[aria-haspopup] :global(.icon) {
    stroke-width: 3;
  }

  .end {
    justify-content: flex-end;
  }

  .secondary {
    font-size: var(--text-sm);
    color: var(--color-text-secondary);
  }

  /* Phone: the menu button is a touch target of at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    .dots {
      width: var(--target-touch);
      min-height: var(--target-touch);
    }
  }
</style>
