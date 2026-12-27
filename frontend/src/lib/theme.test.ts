// The theme choice (D-C82): public/theme.js, the module, the card.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import ThemeChoice from '../components/ThemeChoice.svelte';
import { t } from './i18n';
import { initTheme, setTheme, theme, THEME_KEY } from './theme.svelte';

const root = join(import.meta.dirname, '..', '..');
const script = readFileSync(join(root, 'public', 'theme.js'), 'utf8');
const run = () => new Function(script)();
const attribute = () => document.documentElement.getAttribute('data-theme');

beforeEach(() => {
  localStorage.clear();
  document.documentElement.removeAttribute('data-theme');
  initTheme();
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  localStorage.clear();
  initTheme();
});

const refuseStore = () => {
  const refuse = () => {
    throw new Error('refused');
  };
  vi.stubGlobal('localStorage', { getItem: refuse, setItem: refuse, removeItem: refuse });
};

describe('theme.js (before the first paint)', () => {
  it.each(['light', 'dark'])('sets the attribute for the kept value %s', (value) => {
    localStorage.setItem(THEME_KEY, value);
    run();
    expect(attribute()).toBe(value);
  });

  it.each([null, 'auto', 'blue', ''])('sets nothing for %s', (value) => {
    if (value !== null) localStorage.setItem(THEME_KEY, value);
    run();
    expect(attribute()).toBeNull();
  });

  it('sets nothing, and does not fail, when the store is refused', () => {
    refuseStore();
    expect(run).not.toThrow();
    expect(attribute()).toBeNull();
  });

  it('uses the key of the module', () => {
    expect(script).toContain(`'${THEME_KEY}'`);
  });

  it('is loaded by index.html in head as a classic script before the module script', () => {
    const html = readFileSync(join(root, 'index.html'), 'utf8');
    const tag = html.match(/<script[^>]*src="\/theme\.js"[^>]*>/)![0];
    expect(tag).toBe('<script src="/theme.js">');
    expect(html.indexOf(tag)).toBeLessThan(html.indexOf('</head>'));
    expect(html.indexOf(tag)).toBeLessThan(html.indexOf('type="module"'));
  });
});

describe('the module', () => {
  it('keeps light and dark, and removes the key for automatic', () => {
    setTheme('dark');
    expect([theme(), attribute(), localStorage.getItem(THEME_KEY)]).toEqual(['dark', 'dark', 'dark']);
    setTheme('light');
    expect([theme(), attribute(), localStorage.getItem(THEME_KEY)]).toEqual(['light', 'light', 'light']);
    setTheme('auto');
    expect([theme(), attribute(), localStorage.getItem(THEME_KEY)]).toEqual(['auto', null, null]);
  });

  it('takes any other kept value as automatic', () => {
    localStorage.setItem(THEME_KEY, 'blue');
    expect(initTheme()).toBe('auto');
    expect(attribute()).toBeNull();
  });

  it('holds the choice in the page when the store is refused', () => {
    refuseStore();
    expect(() => setTheme('dark')).not.toThrow();
    expect([theme(), attribute()]).toEqual(['dark', 'dark']);
    expect(initTheme()).toBe('auto'); // a new load
  });

  it('sets the theme-color tags to the page colour of a kept choice and restores them on auto', () => {
    // jsdom has no stylesheet, so the page colour is stubbed; the tags are the
    // two of index.html.
    document.head.innerHTML =
      '<meta name="theme-color" content="#f4f7fa" media="(prefers-color-scheme: light)">' +
      '<meta name="theme-color" content="#0a0c0e" media="(prefers-color-scheme: dark)">';
    const computed = vi.spyOn(window, 'getComputedStyle').mockReturnValue({
      getPropertyValue: () => ' #0a0c0e',
    } as unknown as CSSStyleDeclaration);
    const contents = () => Array.from(document.querySelectorAll('meta[name="theme-color"]')).map((m) => m.getAttribute('content'));

    setTheme('dark');
    expect(contents()).toEqual(['#0a0c0e', '#0a0c0e']);
    setTheme('auto');
    expect(contents()).toEqual(['#f4f7fa', '#0a0c0e']);
    computed.mockRestore();
    document.head.innerHTML = '';
  });

  it('does not fail without theme-color tags or readable styles', () => {
    document.head.innerHTML = '';
    const computed = vi.spyOn(window, 'getComputedStyle').mockReturnValue({
      getPropertyValue: () => '',
    } as unknown as CSSStyleDeclaration);
    expect(() => setTheme('dark')).not.toThrow();
    computed.mockRestore();
  });
});

describe('the card', () => {
  it('three buttons in a labelled group; pressing changes attribute and key, and sends no request', async () => {
    const request = vi.fn();
    vi.stubGlobal('fetch', request);
    render(ThemeChoice);
    const group = screen.getByRole('group', { name: t.themeHeading });
    const buttons = Array.from(group.querySelectorAll('button'));
    expect(buttons.map((b) => b.textContent?.trim())).toEqual([t.themeLight, t.themeDark, t.themeAuto]);
    expect(buttons.map((b) => b.getAttribute('aria-pressed'))).toEqual(['false', 'false', 'true']);

    await fireEvent.click(buttons[1]!);
    expect(buttons.map((b) => b.getAttribute('aria-pressed'))).toEqual(['false', 'true', 'false']);
    expect([attribute(), localStorage.getItem(THEME_KEY)]).toEqual(['dark', 'dark']);

    await fireEvent.click(buttons[2]!);
    expect([attribute(), localStorage.getItem(THEME_KEY)]).toEqual([null, null]);
    expect(request).not.toHaveBeenCalled();
  });
});
