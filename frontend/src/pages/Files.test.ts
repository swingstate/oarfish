// The page Dateien (ADR 0017, F2; docs/UI.md, "Files page"): two panes that
// read, the keyboard, paging, the view, the download, both languages, and
// that names and content are text.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import Files from './Files.svelte';
import { filesReply, filesResponse, type FilesReply } from '../lib/files.fixtures';
import { forgetFiles, parentOf, sorted, timeText } from '../lib/files.svelte';
import { de, en, fmt, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';

let calls: { path: string; body: Record<string, unknown> }[] = [];
let override: (path: string, body: Record<string, unknown>) => FilesReply | null = () => null;

beforeEach(() => {
  calls = [];
  override = () => null;
  forgetFiles();
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init?: RequestInit) => {
      const body = typeof init?.body === 'string' ? (JSON.parse(init.body) as Record<string, unknown>) : {};
      calls.push({ path, body });
      const r = override(path, body) ?? filesReply(path, body);
      if (!r) throw new TypeError('offline');
      return filesResponse(r);
    }),
  );
});
afterEach(() => {
  cleanup();
  setLang('de');
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const pane = (n: 1 | 2) => within(screen.getByTestId(`pane-${n}`));
const row = (n: 1 | 2, name: string) => vi.waitFor(() => {
    const found = [...screen.getByTestId(`pane-${n}`).querySelectorAll<HTMLElement>('.name')].find((e) => e.title === name);
    expect(found, name).toBeTruthy();
    return found!;
  });
const names = (n: 1 | 2) => [...screen.getByTestId(`pane-${n}`).querySelectorAll('.name')].map((e) => e.getAttribute('title'));

async function openDemo(n: 1 | 2 = 1): Promise<void> {
  await fireEvent.click(await row(n, t['filesRoot.home']));
  await fireEvent.click(await row(n, 'demo'));
  await row(n, 'notizen.md');
}

describe('files page', () => {
  it('starts with the fixed folders in both panes; each pane moves on its own', async () => {
    render(Files);
    await row(1, de['filesRoot.home']);
    await row(2, de['filesRoot.srv']);
    expect(names(1)).toEqual([de['filesRoot.home'], de['filesRoot.media'], de['filesRoot.mnt'], de['filesRoot.srv']]);
    await openDemo();
    expect(names(1)).toEqual([de.filesUp, 'Bilder', 'Dokumente', 'Musik', 'Skripte', 'einkaufsliste.txt', 'grundriss.pdf', 'letzte-sicherung', 'notizen.md', 'sicherung.tar.gz', 'wetterdaten-2026-sehr-langer-name-der-nicht-in-die-spalte-passt.csv']);
    expect(names(2)).toHaveLength(4);
    expect(screen.getByTestId('left-out-1').textContent).toBe(fmt('filesLeftOut', { n: 2 }));
    // The path is in the body and never in an address.
    expect(calls.every((c) => !c.path.includes('demo'))).toBe(true);
    expect(calls.at(-1)).toEqual({ path: '/api/v1/files/list', body: { root: 'home', path: 'demo', after: '', hidden: false } });
  });

  it('the path line leads back', async () => {
    render(Files);
    await openDemo();
    await fireEvent.click(pane(1).getByRole('button', { name: '/home' }));
    await vi.waitFor(() => expect(names(1)).toEqual([de.filesUp, 'demo']));
    await fireEvent.click(pane(1).getByRole('button', { name: de.filesRoots }));
    await vi.waitFor(() => expect(names(1)).toHaveLength(4));
  });

  it('the listing has one tab stop; arrows move, Enter opens, Backspace goes up to the folder one came from', async () => {
    render(Files);
    await openDemo();
    const grid = screen.getByTestId('pane-1').querySelector('.grid')!;
    expect(grid.querySelectorAll('[tabindex="0"]')).toHaveLength(1);
    await vi.waitFor(() => expect(document.activeElement?.getAttribute('title')).toBe(de.filesUp));
    await fireEvent.keyDown(document.activeElement!, { key: 'ArrowDown' });
    await fireEvent.keyDown(document.activeElement!, { key: 'ArrowDown' });
    await vi.waitFor(() => expect(document.activeElement?.getAttribute('title')).toBe('Dokumente'));
    expect(grid.querySelectorAll('[tabindex="0"]')).toHaveLength(1);
    await fireEvent.click(document.activeElement!); // Enter on a button is a click
    await row(1, 'brief.txt');
    await fireEvent.keyDown(document.activeElement!, { key: 'Backspace' });
    await vi.waitFor(() => expect(document.activeElement?.getAttribute('title')).toBe('Dokumente'));
    await fireEvent.keyDown(document.activeElement!, { key: 'End' });
    await fireEvent.keyDown(document.activeElement!, { key: 'ArrowRight' });
    await vi.waitFor(() => expect(document.activeElement?.getAttribute('aria-label')).toContain('wetterdaten'));
    // Tab is the browser's own: it is never caught.
    expect(await fireEvent.keyDown(document.activeElement!, { key: 'Tab' })).toBe(true);
  });

  // By text, not by role: a role query reads the whole tree, and this one has 450 rows.
  it('loads a large folder in pages', async () => {
    render(Files);
    await openDemo();
    await fireEvent.click(await row(1, 'Bilder'));
    await row(1, 'bild-0200.jpg');
    expect(names(1)).toHaveLength(201);
    await fireEvent.click(pane(1).getByText(de.filesMore));
    await row(1, 'bild-0400.jpg');
    expect(calls.at(-1)!.body.after).toBe('bild-0200.jpg');
    await fireEvent.click(pane(1).getByText(de.filesMore));
    await row(1, 'bild-0450.jpg');
    expect(names(1)).toHaveLength(451);
    expect(pane(1).queryByText(de.filesMore)).toBeNull();
  });

  it('shows hidden entries with the switch, in both panes', async () => {
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('hidden-switch'));
    await row(1, '.profile');
    expect(screen.getByTestId('left-out-1').textContent).toBe(de.filesLeftOutOne);
  });

  it('views a file as text; markup in a name or a file stays text', async () => {
    render(Files);
    await openDemo();
    await fireEvent.click(await row(1, 'Dokumente'));
    await fireEvent.click(await row(1, '<b>fett</b>.txt'));
    const text = await screen.findByTestId('file-text');
    expect(text.textContent).toContain('<script>alert(1)</script>');
    expect(document.querySelector('pre script, .name b, h2 b')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: de.actClose, hidden: true }));
    expect(screen.queryByTestId('file-text')).toBeNull();
  });

  it('a file that is not text offers the download', async () => {
    const clicked = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      expect(this.getAttribute('href')).toBe('/api/v1/files/download/0123456789abcdef0123456789abcdef');
      expect(this.hasAttribute('download')).toBe(true);
    });
    render(Files);
    await openDemo();
    await fireEvent.click(await row(1, 'grundriss.pdf'));
    expect((await screen.findByRole('alert', { hidden: true })).textContent).toBe(de['filesErr.files_not_text']);
    await fireEvent.click(screen.getByRole('button', { name: de.filesDownload, hidden: true }));
    await vi.waitFor(() => expect(clicked).toHaveBeenCalledTimes(1));
    expect(calls.at(-1)).toEqual({ path: '/api/v1/files/download', body: { root: 'home', path: 'demo/grundriss.pdf' } });
    expect(document.querySelector('a[href*="download"]')).toBeNull();
  });

  it('a download that is too large says so in the pane', async () => {
    render(Files);
    await fireEvent.click(await row(1, de['filesRoot.media']));
    await fireEvent.click(await row(1, 'DEMO-STICK'));
    await fireEvent.click(await row(1, 'Filme'));
    await row(1, 'urlaub.mp4');
    await fireEvent.click(pane(1).getByRole('button', { name: fmt('filesDownloadOf', { name: 'urlaub.mp4' }) }));
    await vi.waitFor(() => expect(screen.getByTestId('error-1').textContent).toBe(de['filesErr.files_too_large_download']));
  });

  it('a link leads nowhere', async () => {
    render(Files);
    await openDemo();
    const before = calls.length;
    const link = await row(1, 'letzte-sicherung');
    expect(link.getAttribute('aria-disabled')).toBe('true');
    await fireEvent.click(link);
    expect(calls).toHaveLength(before);
  });

  it('a refused folder shows the sentence and the way up; an unknown code gets the general one', async () => {
    let code = 'files_blocked';
    override = (path, body) => (path.endsWith('/list') && body.path === 'demo' ? { status: 403, body: { error: { code } } } : null);
    render(Files);
    await fireEvent.click(await row(1, de['filesRoot.home']));
    await fireEvent.click(await row(1, 'demo'));
    await vi.waitFor(() => expect(screen.getByTestId('error-1').textContent).toBe(de['filesErr.files_blocked']));
    expect(names(1)).toEqual([de.filesUp]);
    code = 'later_code';
    await fireEvent.click(await row(1, de.filesUp));
    await fireEvent.click(await row(1, 'demo'));
    await vi.waitFor(() => expect(screen.getByTestId('error-1').textContent).toBe(de.errorGeneric));
  });

  it('an answer of another shape is an error, not an empty folder', async () => {
    override = (path) => (path.endsWith('/list') ? { status: 200, body: { entries: [{ name: 1 }], total: 1, left_out: 0, more: false } } : null);
    render(Files);
    await fireEvent.click(await row(1, de['filesRoot.home']));
    await vi.waitFor(() => expect(screen.getByTestId('error-1').textContent).toBe(de.errorGeneric));
  });

  it('empty folder, no folders, and the same in English', async () => {
    setLang('en');
    render(Files);
    expect(screen.getByRole('heading', { level: 1, name: en.navFiles })).toBeTruthy();
    await fireEvent.click(await row(1, en['filesRoot.mnt']));
    await vi.waitFor(() => expect(screen.getByTestId('pane-1').textContent).toContain(en.filesEmpty));
    cleanup();
    forgetFiles();
    override = (path) => (path.endsWith('/roots') ? { status: 200, body: { roots: [] } } : null);
    render(Files);
    await vi.waitFor(() => expect(screen.getByTestId('pane-1').textContent).toContain(en.filesNoRoots));
  });

  it('keeps the position while another page is shown, and forgets it at the logout', async () => {
    render(Files);
    await openDemo(2);
    cleanup();
    render(Files);
    await row(2, 'notizen.md');
    cleanup();
    forgetFiles();
    render(Files);
    await row(2, de['filesRoot.home']);
  });

  it('offers nothing that changes the hardware', async () => {
    render(Files);
    await openDemo();
    // The menu Bearbeiten holds the selection; its title is not a change.
    const words = [...document.querySelectorAll('button:not([data-testid="menubar-edit"])')].map((b) => `${b.textContent} ${b.getAttribute('aria-label') ?? ''}`).join(' ');
    expect(words).not.toMatch(/löschen|umbenennen|hochladen|verschieben|kopieren|bearbeiten|neuer ordner/i);
    expect(document.querySelector('input[type="file"]')).toBeNull();
  });
});

describe('helpers', () => {
  it('sorts folders first, finds the folder above, and survives a time no calendar has', () => {
    const e = (name: string, kind: 'file' | 'directory') => ({ name, kind, size: 0, mtime: 0 });
    expect(sorted([e('b10', 'file'), e('B2', 'file'), e('z', 'directory')]).map((x) => x.name)).toEqual(['z', 'B2', 'b10']);
    expect(parentOf({ root: 'home', path: 'a/b' })).toEqual({ root: 'home', path: 'a' });
    expect(parentOf({ root: 'home', path: 'a' })).toEqual({ root: 'home', path: '' });
    expect(parentOf({ root: 'home', path: '' })).toEqual({ root: null, path: '' });
    expect(timeText(9e15)).toBe(t.unknownValue);
  });
});
