import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { t } from '../../lib/i18n';
import BackupPanel from './lazy/BackupPanel.svelte';

vi.mock('../../lib/admin.svelte', () => ({ ensureAdmin: () => Promise.resolve(true), withAdmin: (f: () => unknown) => f() }));
const files = vi.hoisted(() => ({ on: true }));
vi.mock('../../lib/files.svelte', async (original) => ({ ...(await original()), filesAvailable: () => files.on }));

afterEach(() => {
  cleanup();
  files.on = true;
  vi.unstubAllGlobals();
});

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

/** Answers the routes of a backup onto a share; `upload` is the status of the content. */
function hardware(upload: number) {
  return vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/v1/backup') return new Response('sealed', { status: 200, headers: { 'X-Backup-Id': 'ab12' } });
    if (url === '/api/v1/files/list') {
      const at = JSON.parse(String(init?.body)) as { path: string };
      return json({ entries: at.path === '' ? [{ name: 'nas', kind: 'directory', size: 0, mtime: 0 }] : [], total: 0, left_out: 0, more: false });
    }
    if (url === '/api/v1/files/upload') return json({ ticket: 'a'.repeat(32), id: 'x' });
    if (url.startsWith('/api/v1/files/upload/')) return upload === 200 ? json({}) : json({ error: { code: 'files_denied' } }, upload);
    if (url === '/api/v1/backup/saved') return new Response(null, { status: 204 });
    return json({ error: { code: 'not_found' } }, 404);
  });
}

async function save(fetch: ReturnType<typeof hardware>): Promise<void> {
  vi.stubGlobal('fetch', fetch);
  render(BackupPanel);
  await fireEvent.click(screen.getByRole('radio', { name: t.backupWherePlace }));
  await fireEvent.click(screen.getByRole('button', { name: t['filesRoot.mnt'] }));
  await fireEvent.click(await screen.findByRole('button', { name: 'nas/' }));
  for (const label of [t.backupPassword, t.backupPasswordAgain]) await fireEvent.input(screen.getByLabelText(label), { target: { value: 'korrekt-pferd-batterie' } });
  await fireEvent.click(screen.getByRole('button', { name: t.backupStore }));
}

const asked = (fetch: ReturnType<typeof hardware>, url: string) => fetch.mock.calls.filter((c) => c[0] === url);

describe('a backup onto a drive or a share', () => {
  it('is written with the upload of Files and then counts as saved', async () => {
    const fetch = hardware(200);
    await save(fetch);
    await waitFor(() => expect(asked(fetch, '/api/v1/backup/saved')).toHaveLength(1));
    const body = JSON.parse(String(asked(fetch, '/api/v1/files/upload')[0]![1]!.body)) as { root: string; path: string; name: string; replace: boolean };
    expect(body).toMatchObject({ root: 'mnt', path: 'nas', replace: false });
    expect(body.name).toMatch(/^oarfish-\d{4}-\d\d-\d\d-\d{6}\.oarfish-backup$/);
  });

  it('does not count as saved when it did not arrive', async () => {
    const fetch = hardware(403);
    await save(fetch);
    await screen.findByRole('alert');
    expect(asked(fetch, '/api/v1/backup/saved')).toHaveLength(0);
  });
});

describe('without the extension Files', () => {
  it('keeps the choice and says what the drive needs', () => {
    files.on = false;
    render(BackupPanel);
    expect(screen.getByRole<HTMLInputElement>('radio', { name: t.backupWherePlace }).disabled).toBe(true);
    expect(screen.getByRole('link', { name: t.plgToPluginsPage }).getAttribute('href')).toBe('#/plugins');
  });
});
