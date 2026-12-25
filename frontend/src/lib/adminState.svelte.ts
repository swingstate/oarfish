// The administration mode as the page knows it (ADR 0014 S3, TR1b-1): whether it
// is open and until when. The grant itself never reaches the browser; the
// service keeps it in the memory of the session. The deadline here is the
// service's own estimate from the last answer, for the counter in the header;
// the broker's deadline is the one that counts, and an action that finds the
// mode closed asks for the password again (admin.ts).

let until = $state(0); // epoch milliseconds; 0: not open
let now = $state(Date.now());
let ticker: ReturnType<typeof setInterval> | undefined;

/** The "admin" member of the session status and of the answers of /api/v1/admin. */
export interface AdminView {
  open: boolean;
  remaining_seconds: number;
}

export function isAdminView(v: unknown): v is AdminView {
  const a = v as Partial<AdminView> | null;
  return typeof a === 'object' && a !== null && typeof a.open === 'boolean' && Number.isInteger(a.remaining_seconds) && (a.remaining_seconds as number) >= 0;
}

function stopTicker(): void {
  if (ticker !== undefined) clearInterval(ticker);
  ticker = undefined;
}

/** Takes over what the service reported. A closed view, or one without time, closes it. */
export function adoptAdmin(view: AdminView | null | undefined): void {
  now = Date.now();
  if (view?.open && view.remaining_seconds > 0) {
    until = now + view.remaining_seconds * 1000;
    ticker ??= setInterval(() => {
      now = Date.now();
      if (now >= until) clearAdmin();
    }, 5000);
  } else {
    clearAdmin();
  }
}

/** The mode is closed: ended, expired, refused by the service, or the session is gone. */
export function clearAdmin(): void {
  until = 0;
  stopTicker();
}

/** Whether the mode is open now. */
export function adminIsOpen(): boolean {
  return until > now;
}

/** Whether the mode was opened for the whole sign-in (ADR 0014 A15): no minutes are shown then. */
export function adminForSession(): boolean {
  return until - now > 60 * 60000;
}

/** Whole minutes left, rounded up, at least 1 while it is open; 0 when it is not. */
export function adminMinutesLeft(): number {
  return adminIsOpen() ? Math.max(1, Math.ceil((until - now) / 60000)) : 0;
}
