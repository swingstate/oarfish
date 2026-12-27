<script lang="ts">
  import { closeAdmin, ensureAdmin } from '../lib/admin.svelte';
  import { adminIsOpen } from '../lib/adminState.svelte';
  import { backupPending, loadBackupState } from '../lib/backupState.svelte';
  import { backupPage } from '../lib/plugins.svelte';
  import { t } from '../lib/i18n';
  import ActivityPower from '../pages/ActivityPower.svelte';

  interface Props {
    username: string;
    /** Address of the account page. */
    accountHref: string;
    current: boolean;
    onLogout: () => void;
    busy?: boolean;
  }
  let { username, accountHref, current, onLogout, busy = false }: Props = $props();

  let open = $state(false);
  const backup = $derived(backupPage());
  const unsaved = $derived(backup !== undefined && backupPending());
  let root: HTMLDetailsElement | undefined = $state();

  async function toggleAdmin(): Promise<void> {
    // Close first and put the focus on the menu button, so the password dialog can give it back there.
    open = false;
    root?.querySelector('summary')?.focus();
    if (adminIsOpen()) await closeAdmin();
    else await ensureAdmin();
  }

  // The menu lies over the page: a click beside it or Escape closes it. While
  // a dialog of the menu is open, both belong to the dialog.
  const dialogOpen = () => document.querySelector('dialog[open]') !== null;
  function onClick(e: MouseEvent): void {
    if (open && !dialogOpen() && e.target instanceof Node && !root?.contains(e.target)) open = false;
  }
  function onKey(e: KeyboardEvent): void {
    if (open && e.key === 'Escape' && !e.defaultPrevented && !dialogOpen()) {
      open = false;
      root?.querySelector('summary')?.focus();
    }
  }
</script>

<svelte:window onclick={onClick} onkeydown={onKey} />

<!-- A native disclosure in the header strip: the user name opens a menu that lies over the page,
     with the account, the admin mode, logout, restart and shutdown. Keyboard: Tab to the summary, Enter or Space opens it. -->
<details class="user-menu" bind:this={root} bind:open ontoggle={() => open && backup && void loadBackupState()}>
  <summary aria-label={`${t.userMenuLabel}: ${username}${unsaved ? `, ${t.backupNotSaved}` : ''}`}>
    <span class="avatar" aria-hidden="true">{username.slice(0, 1).toUpperCase()}</span>
    <span class="name truncate" title={username}>{username}</span>
    {#if unsaved}<span class="dot" aria-hidden="true" data-testid="backup-dot"></span>{/if}
  </summary>
  <div class="menu">
    <ul>
      {#if unsaved}
        <li><a class="pending" href="#/x/backup/{backup?.c.view}" onclick={() => (open = false)} data-testid="menu-backup">{t.backupNotSaved}</a></li>
      {/if}
      <li><a href={accountHref} aria-current={current ? 'page' : undefined} onclick={() => (open = false)}>{t.navAccount}</a></li>
      <li><button type="button" onclick={() => void toggleAdmin()} data-testid="menu-admin">{adminIsOpen() ? t.adminMenuOff : t.adminMenuOn}</button></li>
      <li><button type="button" onclick={onLogout} disabled={busy}>{t.logout}</button></li>
    </ul>
    <!-- Mounted only while open, so the page does not ask for the power state before. -->
    {#if open}<div class="power"><ActivityPower menu /></div>{/if}
  </div>
</details>

<style>
  /* The last item of the header strip. */
  .user-menu {
    position: relative;
    min-width: 0;
  }

  summary {
    justify-content: flex-end;
    min-height: 2rem;
    padding: 0 var(--space-3) 0 var(--space-2);
    color: var(--color-text);
    font-size: var(--text-sm);
    font-weight: var(--weight-medium);
    background: var(--color-surface);
    border: 1px solid var(--color-border);
    border-radius: var(--radius-full);
    box-shadow: var(--shadow-card);
  }

  /* The chevron of a disclosure, after the name and pointing down. */
  summary::before {
    order: 1;
    transform: rotate(45deg);
  }

  .user-menu[open] summary::before {
    transform: rotate(225deg);
  }

  .avatar {
    display: grid;
    flex: none;
    place-items: center;
    width: 1.5rem;
    height: 1.5rem;
    font-size: var(--text-xs);
    font-weight: var(--weight-bold);
    color: var(--color-page);
    background: var(--color-logo-ink);
    border-radius: var(--radius-full);
  }

  .dot {
    order: 2;
    width: 0.6rem;
    height: 0.6rem;
    background: var(--color-warning-border);
    border-radius: var(--radius-full);
  }

  .name {
    max-width: 10rem;
  }

  .menu {
    position: absolute;
    inset-block-start: calc(100% + var(--space-1));
    inset-inline-end: 0;
    z-index: 20;
    display: grid;
    gap: var(--space-1);
    min-width: 13rem;
    padding: var(--space-2);
    background: var(--color-surface);
    border: 1px solid var(--color-border-strong);
    border-radius: var(--radius-md);
    box-shadow: var(--shadow-card);
  }

  ul {
    display: grid;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .power {
    border-top: 1px solid var(--color-border);
    padding-top: var(--space-1);
  }

  a,
  li button {
    display: flex;
    align-items: center;
    justify-content: flex-start;
    width: 100%;
    min-height: var(--target-min);
    padding: 0 var(--space-3);
    font-size: var(--text-sm);
    color: var(--color-text);
    text-decoration: none;
    background: transparent;
    border: 0;
    border-radius: var(--radius-sm);
  }

  a:hover,
  li button:hover:not(:disabled) {
    background: var(--color-surface-muted);
  }

  a.pending {
    font-weight: var(--weight-semibold);
  }

  a[aria-current='page'] {
    font-weight: var(--weight-semibold);
  }

  @media (forced-colors: active) {
    summary,
    .menu {
      border-color: CanvasText;
    }
  }


  /* Phone: the summary is a touch target of at least 44 CSS px (tokens.css). */
  @media (max-width: 39.999rem) {
    summary {
      min-height: var(--target-touch);
    }
  }

  /* Phone (D-C174). */
  @media (max-width: 39.999rem) {
    summary {
      justify-content: center;
      min-width: var(--target-touch);
      padding: 0;
      background: transparent;
      border: 0;
      box-shadow: none;
    }

    summary::before,
    .name {
      display: none;
    }

    .avatar {
      width: 2rem;
      height: 2rem;
      font-size: var(--text-sm);
    }

    /* The menu is a sheet above the tab bar. */
    .menu {
      position: fixed;
      inset-block: auto 0;
      inset-inline: 0;
      padding: var(--space-3) var(--space-3) calc(var(--space-4) + env(safe-area-inset-bottom));
      border-radius: 18px 18px 0 0;
      box-shadow: var(--shadow-raised);
    }
  }
</style>
