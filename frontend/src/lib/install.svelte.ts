// Proposes to install the web app on a phone (D-C174). Android browsers hand
// out their own prompt (beforeinstallprompt), only over a trusted connection;
// iOS has none, so the hint names the steps instead. "Nicht jetzt" is kept in
// the browser and never sent to the server.
interface InstallPrompt extends Event {
  prompt(): Promise<unknown>;
}

export const INSTALL_KEY = 'oarfish.install';

let prompt = $state<InstallPrompt | null>(null);
let dismissed = $state(readDismissed());
let installed = $state(false);

function readDismissed(): boolean {
  try {
    return localStorage.getItem(INSTALL_KEY) === 'no';
  } catch {
    return false;
  }
}

if (typeof window !== 'undefined') {
  // The event can come before anybody has signed in; it is kept for later.
  window.addEventListener('beforeinstallprompt', (e) => {
    e.preventDefault();
    prompt = e as InstallPrompt;
  });
  window.addEventListener('appinstalled', () => (installed = true));
}

/** True when the page already runs as the installed app. */
export function isInstalled(): boolean {
  if (installed) return true;
  if ((navigator as { standalone?: boolean }).standalone === true) return true;
  return typeof window.matchMedia === 'function' && window.matchMedia('(display-mode: standalone)').matches;
}

export function installDismissed(): boolean {
  return dismissed;
}

export function dismissInstall(): void {
  dismissed = true;
  try {
    localStorage.setItem(INSTALL_KEY, 'no');
  } catch {
    // Not remembered.
  }
}

/** Shows the hint again, from the page "Mehr". */
export function proposeInstall(): void {
  dismissed = false;
  try {
    localStorage.removeItem(INSTALL_KEY);
  } catch {
    // Nothing was kept.
  }
}

export type InstallWay = 'prompt' | 'ios' | 'menu';

export function installWay(): InstallWay {
  if (prompt) return 'prompt';
  return /iPhone|iPad|iPod/.test(navigator.userAgent) ? 'ios' : 'menu';
}

export async function runInstallPrompt(): Promise<void> {
  const p = prompt;
  prompt = null; // A prompt can be used once.
  await p?.prompt();
  dismissInstall();
}
