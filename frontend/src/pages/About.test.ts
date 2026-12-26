import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import notices from '../../../THIRD_PARTY_NOTICES.txt?raw';
import About from './About.svelte';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('about page', () => {
  it('shows the version, the way to the release notes and links that open in a new tab', async () => {
    vi.stubGlobal('fetch', async () => new Response(JSON.stringify({ status: 'ok', version: 'v1.2.3' })));
    const { container } = render(About);
    expect(await screen.findByText(/Version v1\.2\.3/)).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Was ist neu' }).getAttribute('href')).toBe('#/settings/update');
    for (const a of container.querySelectorAll('a[href^="https:"]')) {
      expect(a.getAttribute('target')).toBe('_blank');
      expect(a.getAttribute('rel')).toBe('noopener noreferrer');
    }
  });

  it('names only projects that the third-party notices list', () => {
    vi.stubGlobal('fetch', async () => new Response('{}'));
    const { container } = render(About);
    const names = [...container.querySelectorAll('.rows li span:first-child')].map((e) => e.textContent!);
    expect(names.length).toBeGreaterThan(0);
    for (const name of names) expect(notices).toContain(name);
  });
});
