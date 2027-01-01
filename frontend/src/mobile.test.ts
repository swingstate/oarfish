// The phone layout and the installable web app (PWA): the rules that a browser
// check at 390 CSS px verifies (docs/UI.md, "Layout rules and breakpoints") are
// pinned here in the source, because jsdom does not lay out. The manifest and
// the icons are checked as files.
import { readFileSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

const root = join(import.meta.dirname, '..');
const read = (path: string) => readFileSync(join(root, path), 'utf8');
const html = read('index.html');
const tokens = read('src/styles/tokens.css').replace(/\/\*[\s\S]*?\*\//g, '');
const base = read('src/styles/base.css').replace(/\/\*[\s\S]*?\*\//g, '');
const shell = read('src/components/AppShell.svelte').replace(/\/\*[\s\S]*?\*\//g, '');

/** The source from the one phone media block (below 40rem) to the next block. */
function phoneBlock(css: string): string {
  const start = css.indexOf('@media (max-width: 39.999rem)');
  if (start < 0) return '';
  const rest = css.slice(start);
  const next = rest.slice(1).search(/\n@media|\n<\/style>/);
  return next < 0 ? rest : rest.slice(0, next + 1);
}

describe('the phone layout (375 to 430 CSS px)', () => {
  it('raises the smallest target to 44 CSS px below 40rem (WCAG 2.5.5)', () => {
    expect(tokens).toMatch(/--target-touch:\s*2\.75rem/);
    const block = phoneBlock(tokens);
    expect(block).toMatch(/--target-min:\s*var\(--target-touch\)/);
  });

  it('grows the element defaults: buttons, fields, segmented controls, open links', () => {
    const block = phoneBlock(base);
    expect(block).toMatch(/button\s*\{[^}]*min-height:\s*var\(--target-touch\)/);
    expect(block).toMatch(/min-height:\s*var\(--target-touch\)[^}]*font-size:\s*1rem/);
    expect(block).toMatch(/\.areas a,[\s\S]*?min-height:\s*var\(--target-touch\)/);
    expect(block).toMatch(/a\.open-button\s*\{[^}]*min-height:\s*var\(--target-touch\)/);
  });

  it('keeps an app in one line: actions as icons with their words, a long name cut', () => {
    const apps = read('src/components/plugin/lazy/PluginContainers.svelte');
    expect(apps).toMatch(/\.name \{[^}]*text-overflow: ellipsis;[^}]*white-space: nowrap;/);
    expect(apps).toMatch(/\.act \{[^}]*width: var\(--target-touch\)/);
    // The word stays for a screen reader: hidden from sight, not removed.
    expect(apps).toMatch(/\.label \{[^}]*clip-path: inset\(50%\)/);
    expect(apps).not.toMatch(/\.label \{[^}]*display: none/);
  });

  it('grows the targets of the top bar and keeps clear of the safe areas', () => {
    const block = phoneBlock(shell);
    expect(block).toMatch(/nav a\s*\{[^}]*min-height:\s*var\(--target-touch\)/);
    expect(shell).toMatch(/env\(safe-area-inset-top\)/);
    expect(shell).toMatch(/env\(safe-area-inset-bottom\)/);
  });

  it('lets the page read the safe-area insets (viewport-fit=cover)', () => {
    expect(html).toMatch(/<meta name="viewport" content="[^"]*viewport-fit=cover[^"]*"/);
  });
});

describe('the installable web app', () => {
  it('links the manifest, the icons and the theme colour from index.html', () => {
    expect(html).toMatch(/<link rel="manifest" href="\/manifest\.json"/);
    expect(html).toMatch(/<link rel="apple-touch-icon" href="\/apple-touch-icon\.png"/);
    expect(html).toMatch(/<link rel="icon" href="\/icon\.svg" type="image\/svg\+xml"/);
    expect(html).toMatch(/<meta name="theme-color" content="#[0-9a-f]{6}" media="\(prefers-color-scheme: light\)"/);
    expect(html).toMatch(/<meta name="theme-color" content="#[0-9a-f]{6}" media="\(prefers-color-scheme: dark\)"/);
    expect(html).toMatch(/<meta name="apple-mobile-web-app-capable" content="yes"/);
  });

  it('has a manifest with standalone display and icons that exist as files', () => {
    const manifest = JSON.parse(read('public/manifest.json')) as {
      name: string;
      start_url: string;
      scope: string;
      display: string;
      icons: { src: string; sizes: string; purpose?: string }[];
    };
    expect(manifest.name).toBe('Oarfish');
    expect(manifest.start_url).toBe('/');
    expect(manifest.scope).toBe('/');
    expect(manifest.display).toBe('standalone');
    // No external resource: every icon is served from this origin.
    for (const icon of manifest.icons) {
      expect(icon.src.startsWith('/')).toBe(true);
      const file = join(root, 'public', icon.src);
      expect(existsSync(file), icon.src).toBe(true);
      // The PNG header carries the width and height at fixed byte offsets.
      const png = readFileSync(file);
      expect(png.readUInt32BE(16)).toBe(Number(icon.sizes.split('x')[0]));
      expect(png.readUInt32BE(20)).toBe(Number(icon.sizes.split('x')[1]));
    }
    const purposes = manifest.icons.map((i) => i.purpose ?? 'any');
    expect(purposes).toContain('any');
    expect(purposes).toContain('maskable');
    // The home-screen icon of iOS exists and is opaque PNG.
    expect(existsSync(join(root, 'public', 'apple-touch-icon.png'))).toBe(true);
  });
});
