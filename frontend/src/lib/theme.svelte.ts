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

// The theme-color tags of index.html follow the system while no choice is kept.
// With a kept choice they show the page colour of that choice, so that the status
// bar area of an installed web app matches the app; on "auto" the original values
// return. The colour is read from the tokens, not repeated here; before the styles
// are read (the development server injects them late), nothing changes and the
// system values stand. The originals are captured once, before the first sync.
const originalThemeColor = new Map<Element, string | null>();

function syncThemeColor(choice: ThemeChoice): void {
  const metas = document.querySelectorAll('meta[name="theme-color"]');
  if (choice === 'auto') {
    for (const meta of metas) {
      if (originalThemeColor.has(meta)) meta.setAttribute('content', originalThemeColor.get(meta) ?? '');
    }
    return;
  }
  const page = getComputedStyle(document.documentElement).getPropertyValue('--color-page').trim();
  if (!page) return;
  for (const meta of metas) {
    if (!originalThemeColor.has(meta)) originalThemeColor.set(meta, meta.getAttribute('content'));
    meta.setAttribute('content', page);
  }
}

function apply(choice: ThemeChoice): void {
  current = choice;
  if (choice === 'auto') document.documentElement.removeAttribute('data-theme');
  else document.documentElement.setAttribute('data-theme', choice);
  syncThemeColor(choice);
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
