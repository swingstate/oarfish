<script lang="ts">
  import { t } from '../lib/i18n';

  interface Props {
    username: string;
    /** Address of the account page. */
    accountHref: string;
    current: boolean;
    onLogout: () => void;
    busy?: boolean;
  }
  let { username, accountHref, current, onLogout, busy = false }: Props = $props();
</script>

<!-- A native disclosure in the header strip: the user name opens the account link and the logout
     button. Keyboard: Tab to the summary, Enter or Space opens it. -->
<details class="user-menu">
  <summary aria-label={`${t.userMenuLabel}: ${username}`}>
    <span class="avatar" aria-hidden="true">{username.slice(0, 1).toUpperCase()}</span>
    <span class="name truncate" title={username}>{username}</span>
  </summary>
  <ul>
    <li><a href={accountHref} aria-current={current ? 'page' : undefined}>{t.navAccount}</a></li>
    <li><button type="button" onclick={onLogout} disabled={busy}>{t.logout}</button></li>
  </ul>
</details>

<style>
  /* The last item of the header strip. It opens in the flow of the page, so it never covers
     what has the focus. */
  .user-menu {
    min-width: 0;
  }

  summary {
    justify-content: flex-end;
    min-height: 2.25rem;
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

  .name {
    max-width: 10rem;
  }

  ul {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: var(--space-2) var(--space-3);
    padding: var(--space-2) 0 0;
  }

  a {
    display: inline-flex;
    align-items: center;
    min-height: var(--target-min);
  }

  a[aria-current='page'] {
    font-weight: var(--weight-semibold);
  }

  @media (forced-colors: active) {
    summary {
      border-color: CanvasText;
    }
  }
</style>
