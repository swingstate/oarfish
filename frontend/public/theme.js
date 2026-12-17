// The kept theme choice, applied before the first paint. index.html loads this
// file as a classic script in head: the content security policy allows no inline
// script. It does nothing else; lib/theme.svelte.ts handles the choice later
// with the same key.
try {
  var oarfishTheme = localStorage.getItem('oarfish.theme');
  if (oarfishTheme === 'light' || oarfishTheme === 'dark') {
    document.documentElement.setAttribute('data-theme', oarfishTheme);
  }
} catch (e) {
  // The store is refused: the system setting decides.
}
