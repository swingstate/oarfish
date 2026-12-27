<script lang="ts">
  import { onMount } from 'svelte';
  import { fmt, t } from '../lib/i18n';
  import { overLoopback } from '../lib/reach';
  import { powerHostLabel, probeHealth, type PowerAction, type PowerHost } from '../lib/power';

  // ADR 0011 B6 and A11; docs/UI.md, "Restart and shutdown". After an accepted
  // request App.svelte shows this view instead of the shell: no navigation, no
  // other page, no other request. It asks GET /healthz (public, no session)
  // every 3 s and says what is expected, not what happened: a polling browser
  // cannot tell a shutdown from a lost network. Restart: when the service
  // answers again after a failed poll, the sign-in opens by itself; after 120 s
  // without that the view stops and offers another try. Shutdown: it stops at
  // the first failed answer.
  interface Props {
    action: PowerAction;
    host: PowerHost;
    /** Loads the start page again; a test replaces it (jsdom cannot navigate). */
    open?: (href: string) => void;
  }
  let { action, host, open = (href) => location.replace(href) }: Props = $props();

  const pollMs = 3000;
  const retryMs = 120_000;

  // waiting: restart or shutdown under way. back: it answered again after it
  // was gone (restart). late: nothing after 120 s (restart). off: it stopped
  // answering (shutdown).
  let phase = $state<'waiting' | 'back' | 'late' | 'off'>('waiting');
  let heading: HTMLElement | undefined = $state();
  let secondsLeft = $state(retryMs / 1000);
  let alive = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let clock: ReturnType<typeof setInterval> | undefined;
  let failed = false;
  let deadline = 0;

  function stop(): void {
    alive = false;
    clearTimeout(timer);
    clearInterval(clock);
  }

  async function poll(): Promise<void> {
    const ok = await probeHealth();
    if (!alive) return;
    if (action === 'poweroff') {
      if (!ok) {
        phase = 'off';
        stop();
        return;
      }
    } else {
      // Past the deadline an answer counts even without a failed one: a tab
      // that slept through the restart never saw the hardware gone.
      const over = Date.now() >= deadline;
      if (ok && (failed || over)) {
        phase = 'back';
        stop();
        open(signInHref);
        return;
      }
      if (!ok) failed = true;
      if (over) {
        phase = 'late';
        stop();
        return;
      }
    }
    timer = setTimeout(() => void poll(), pollMs);
  }

  function start(): void {
    alive = true;
    phase = 'waiting';
    deadline = Date.now() + retryMs;
    secondsLeft = retryMs / 1000;
    if (action === 'reboot') clock = setInterval(() => (secondsLeft = Math.max(0, Math.ceil((deadline - Date.now()) / 1000))), 1000);
    timer = setTimeout(() => void poll(), pollMs);
  }

  onMount(() => {
    heading?.focus();
    start();
    return stop;
  });

  function retry(): void {
    heading?.focus();
    start();
  }

  const title = $derived(fmt(action === 'poweroff' ? 'pwrOffHeading' : 'pwrRebootHeading', { host: powerHostLabel(host) }));
  const text = $derived(
    action === 'poweroff'
      ? phase === 'off'
        ? fmt('pwrAfterPoweroff', { host: host.name })
        : fmt('pwrDuringPoweroff', { host: host.name })
      : phase === 'back'
        ? fmt('pwrAfterReboot', { host: host.name })
        : phase === 'late'
          ? fmt('pwrRebootLate', { host: host.name })
          : t.pwrRebootAfter,
  );
  // The sign-in is the start page of the app: a new load of it ends this view.
  const signInHref = location.pathname + location.search;
</script>

<div class="status" data-testid="pwr-status" data-phase={phase}>
  <h1 tabindex="-1" bind:this={heading}>{title}</h1>
  <p role="status" aria-live="polite" data-testid="pwr-status-text">{text}</p>
  {#if phase === 'waiting' && action === 'reboot'}
    <p class="secondary" data-testid="pwr-status-left">{fmt('pwrSecondsLeft', { seconds: secondsLeft })}</p>
  {/if}
  {#if phase === 'late'}
    <button type="button" class="primary" onclick={retry} data-testid="pwr-retry">{t.pwrRetry}</button>
  {/if}
  {#if phase === 'back'}
    <p><a href={signInHref} data-testid="pwr-sign-in">{t.pwrSignIn}</a></p>
  {/if}
  {#if overLoopback() && phase !== 'back'}
    <p data-testid="pwr-status-tunnel">{t.pwrTunnel}</p>
  {/if}
</div>

<style>
  .status {
    display: grid;
    gap: var(--space-3);
  }

  h1 {
    font-size: var(--text-xl);
    overflow-wrap: anywhere;
  }

  .secondary {
    color: var(--color-text-secondary);
  }
</style>
