// The theme choice "Hell", "Dunkel", "Automatisch" (D-C82, D-C125 item 3). It
// is kept in the browser only and never sent to the server. public/theme.js
// applies it before the first paint with the same key; this module handles it
// from then on. "auto" keeps no value and sets no attribute. A store that
// cannot be read or written does not break the app: the choice then holds until
// the page is loaded again.
export type ThemeChoice = 'light' | 'dark' | 'auto';

export const THEME_KEY = 'oarfish.theme';

function readStored(): ThemeChoice {
  try {
    const value = localStorage.getItem(THEME_KEY);
    return value === 'light' || value === 'dark' ? value : 'auto';
  } catch {
    return 'auto';
  }
}

function writeStored(choice: ThemeChoice): void {
  try {
    if (choice === 'auto') localStorage.removeItem(THEME_KEY);
    else localStorage.setItem(THEME_KEY, choice);
  } catch {
    // Not remembered.
  }
}

let current = $state<ThemeChoice>('auto');

function apply(choice: ThemeChoice): void {
  current = choice;
  if (choice === 'auto') document.documentElement.removeAttribute('data-theme');
  else document.documentElement.setAttribute('data-theme', choice);
}

/** The chosen theme. Reading it in a template makes that code follow a change. */
export function theme(): ThemeChoice {
  return current;
}

/** Sets the theme, shows it at once and keeps it in the browser. */
export function setTheme(next: ThemeChoice): void {
  apply(next);
  writeStored(next);
}

/** Takes the kept choice. Runs once at start; tests call it again. */
export function initTheme(): ThemeChoice {
  apply(readStored());
  return current;
}

initTheme();
