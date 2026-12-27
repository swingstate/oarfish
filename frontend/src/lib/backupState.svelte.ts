// What the menu and the page Sicherung know about the backup without an
// administration mode (ADR 0022 A4): the notice "not saved yet" and whether a
// copy from before the last restore is there.
export interface BackupState {
  notice: boolean;
  pending: boolean;
  previous?: string;
}

let state = $state<BackupState | null>(null);
let asked = 0;

export const backupState = (): BackupState | null => state;

/** The menu shows its entry. */
export const backupPending = (): boolean => state !== null && state.notice && state.pending;

export async function loadBackupState(fetchFn: typeof fetch = fetch): Promise<void> {
  const turn = ++asked;
  let next: BackupState | null = null;
  try {
    const r = await fetchFn('/api/v1/backup/state', { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(30000) });
    if (r.ok) {
      const b = (await r.json()) as Partial<BackupState>;
      if (typeof b.notice === 'boolean' && typeof b.pending === 'boolean') {
        next = { notice: b.notice, pending: b.pending, previous: typeof b.previous === 'string' ? b.previous : undefined };
      }
    }
  } catch {
    // Without an answer there is no notice.
  }
  // A later question wins.
  if (turn === asked) state = next;
}

export function forgetBackupState(): void {
  asked++;
  state = null;
}
