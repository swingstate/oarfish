// The one-time setup link of the installer carries the setup token in the
// address fragment, `#/setup?token=<hex>` (ADR 0012 N4). A fragment is not sent
// in the request line and not in a Referer. The token is taken out of the
// address bar as soon as the app starts, so it does not stay in the history or
// in a bookmark, and is sent in the JSON body of the setup request only.

const pattern = /^#\/setup\?token=([0-9A-Fa-f]{32})$/;

/** The token of a setup link, or an empty string. It removes the fragment from the address bar. */
export function takeSetupToken(
  loc: Pick<Location, 'hash' | 'pathname' | 'search'> = location,
  hist: Pick<History, 'replaceState'> = history,
): string {
  const m = pattern.exec(loc.hash);
  if (!m) return '';
  hist.replaceState(null, '', loc.pathname + loc.search + '#/');
  return m[1]!;
}
