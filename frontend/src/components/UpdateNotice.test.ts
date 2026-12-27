// The update notice (ORB-UPD-001, D-C68, D-C119): asked once at the opening and
// only while its switch is on; every failure is silent.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import UpdateNotice from './UpdateNotice.svelte';
import { de } from '../lib/i18n';
import { lanOff } from '../lib/settings.fixtures';

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const answer = { schema_version: 1, installed_version: 'v0.0.0', available: { version: 'v9.9.9', channel: 'stable' } };

function serve(settings: unknown, notice: () => Response): string[] {
  const calls: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      calls.push(url);
      return url === '/api/v1/settings' ? new Response(JSON.stringify(settings)) : notice();
    }),
  );
  return calls;
}

const settle = () => new Promise((r) => setTimeout(r, 10));

describe('update notice', () => {
  it('on: names the version and links to the Update page, with one request each', async () => {
    const calls = serve(lanOff, () => new Response(JSON.stringify(answer)));
    render(UpdateNotice);
    const note = await screen.findByTestId('update-notice');
    expect(note.textContent).toContain(de.updNoticeText.replace('{version}', 'v9.9.9'));
    expect(screen.getByRole('link', { name: de.updNoticeLink }).getAttribute('href')).toBe('#/settings/update');
    expect(calls).toEqual(['/api/v1/settings', '/api/v1/update/notice']);
  });

  it('off: the notice route is never called', async () => {
    const calls = serve({ ...lanOff, update_notice: 'off' }, () => new Response(JSON.stringify(answer)));
    render(UpdateNotice);
    await settle();
    expect(calls).toEqual(['/api/v1/settings']);
    expect(screen.queryByTestId('update-notice')).toBeNull();
  });

  it('settings that cannot be read: the notice route is never called', async () => {
    const calls = serve({}, () => new Response(JSON.stringify(answer)));
    render(UpdateNotice);
    await settle();
    expect(calls).toEqual(['/api/v1/settings']);
  });

  it.each([
    ['nothing newer', () => new Response(JSON.stringify({ ...answer, available: null }))],
    ['an error', () => new Response('{}', { status: 500 })],
    ['no JSON', () => new Response('<html>')],
    ['a strange version', () => new Response(JSON.stringify({ ...answer, available: { version: '<img src=x>' } }))],
  ])('%s: nothing is shown', async (_name, reply) => {
    const calls = serve(lanOff, reply);
    render(UpdateNotice);
    await waitFor(() => expect(calls).toHaveLength(2));
    await settle();
    expect(screen.queryByTestId('update-notice')).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });
});

it('says nothing above the update page, which says it itself', async () => {
  location.hash = '#/settings/update';
  serve(lanOff, () => new Response(JSON.stringify(answer)));
  render(UpdateNotice);
  await new Promise((r) => setTimeout(r, 0));
  expect(screen.queryByTestId('update-notice')).toBeNull();
  location.hash = '';
});
