// Is the window a phone (below 40rem, the breakpoint of the phone layout in
// docs/UI.md)? Only what cannot be done with a media query reads this: the tab
// bar, the back link and the folded alerts. Without matchMedia (tests in jsdom)
// the answer is no, so the wide layout is what they see.
const query = typeof window !== 'undefined' && typeof window.matchMedia === 'function' ? window.matchMedia('(max-width: 39.999rem)') : null;

let matches = $state(query?.matches ?? false);
query?.addEventListener?.('change', (e) => (matches = e.matches));

export function isPhone(): boolean {
  return matches;
}
