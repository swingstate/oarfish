// jsdom has no showModal and close: the stand-in sets and removes the open
// attribute; the focus trap and the inert page are the browser's (like
// ConfirmDialog.test.ts).
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import notices from '../../../THIRD_PARTY_NOTICES.txt?raw';
import { t } from '../lib/i18n';
import About from './About.svelte';

beforeAll(() => {
  const proto = HTMLDialogElement.prototype as unknown as { showModal: () => void; close: () => void };
  proto.showModal = function (this: HTMLDialogElement) {
    this.setAttribute('open', '');
  };
  proto.close = function (this: HTMLDialogElement) {
    this.removeAttribute('open');
  };
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const settle = async () => {
  await tick();
  await tick();
};

/** /healthz answers the version; /release-notes.txt answers notes, 404 when null, or fails when 'fail'. */
function mockFetch(notes: string | null | 'fail') {
  vi.stubGlobal('fetch', async (input: unknown) => {
    const url = String(input);
    if (url.endsWith('/healthz')) return new Response(JSON.stringify({ status: 'ok', version: 'v1.2.3' }));
    if (url.endsWith('/release-notes.txt')) {
      if (notes === 'fail') throw new Error('offline');
      return notes === null ? new Response('not found', { status: 404 }) : new Response(notes);
    }
    return new Response('{}');
  });
}

const dialog = () => screen.getByTestId('about-news-dialog') as HTMLDialogElement;
const opener = async () => await screen.findByRole('button', { name: 'Was ist neu' });

describe('about page', () => {
  it('shows the version, the news button and links that open in a new tab', async () => {
    mockFetch(null);
    const { container } = render(About);
    expect(await screen.findByText(/Version v1\.2\.3/)).toBeTruthy();
    expect((await opener()).getAttribute('aria-haspopup')).toBe('dialog');
    for (const a of container.querySelectorAll('a[href^="https:"]')) {
      expect(a.getAttribute('target')).toBe('_blank');
      expect(a.getAttribute('rel')).toBe('noopener noreferrer');
    }
  });

  it('opens the release notes of the running version in a dialog, as text, and gives the focus back', async () => {
    mockFetch('- New hardware page.\n- Fixed: <b>not markup</b>.');
    render(About);
    const open = await opener();
    await fireEvent.click(open);
    await settle();
    expect(dialog().hasAttribute('open')).toBe(true);
    expect(document.activeElement).toBe(screen.getByRole('heading', { level: 2, name: 'Was ist neu' }));
    expect(dialog().textContent).toContain('Version v1.2.3');
    const box = await screen.findByTestId('about-news-notes');
    expect(box.textContent).toContain('- New hardware page.');
    // One text node, never markup (ADR 0010 U9): the tags stay visible text.
    expect(box.textContent).toContain('<b>not markup</b>');
    expect(box.querySelector('b')).toBeNull();
    await fireEvent.click(screen.getByTestId('about-news-close'));
    await settle();
    expect(dialog().hasAttribute('open')).toBe(false);
    expect(document.activeElement).toBe(open);
  });

  it('shows the empty hint when the build embeds no notes file', async () => {
    mockFetch(null);
    render(About);
    await fireEvent.click(await opener());
    const empty = await screen.findByTestId('about-news-empty');
    expect(empty.textContent).toBe(t.updNotesEmpty);
  });

  it('shows the empty hint when the notes cannot be read', async () => {
    mockFetch('fail');
    render(About);
    await fireEvent.click(await opener());
    const empty = await screen.findByTestId('about-news-empty');
    expect(empty.textContent).toBe(t.updNotesEmpty);
  });

  it('Escape closes the dialog', async () => {
    mockFetch('notes');
    render(About);
    await fireEvent.click(await opener());
    await settle();
    expect(dialog().hasAttribute('open')).toBe(true);
    await fireEvent.keyDown(dialog(), { key: 'Escape' });
    await settle();
    expect(dialog().hasAttribute('open')).toBe(false);
  });

  it('names only projects that the third-party notices list', () => {
    mockFetch(null);
    const { container } = render(About);
    const names = [...container.querySelectorAll('.rows li span:first-child')].map((e) => e.textContent!);
    expect(names.length).toBeGreaterThan(0);
    for (const name of names) expect(notices).toContain(name);
  });
});
