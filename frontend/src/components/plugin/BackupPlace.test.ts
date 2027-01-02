import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { t } from '../../lib/i18n';
import BackupPanel from './lazy/BackupPanel.svelte';

vi.mock('../../lib/admin.svelte', () => ({ ensureAdmin: () => Promise.resolve(true), withAdmin: (f: () => unknown) => f() }));
const files = vi.hoisted(() => ({ on: true }));
const drives = vi.hoisted(() => ({ mnt: [] as { mount_point: string }[] }));
vi.mock('../../lib/files.svelte', async (original) => ({ ...(await original()), filesAvailable: () => files.on }));

afterEach(() => {
  cleanup();
  files.on = true;
  vi.unstubAllGlobals();
});

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

vi.mock('../../lib/fileStorage', () => ({
  fetchMounts: () => Promise.resolve({ storage: drives.mnt, other: [], system: 'SD card' }),
}));

/** Answers the routes of a backup onto a drive; `upload` is the status of the content. */
function hardware(upload: number, made = 'success') {
  return vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/v1/backup') return new Response('sealed', { status: 200, headers: { 'X-Backup-Id': 'ab12' } });
    if (url === '/api/v1/account/user') return json({ reason: '', name: 'anna', made: true });
    if (url === '/api/v1/files/change') {
      expect(init?.method).toBe('POST');
      return json({ id: 'm', op: 'mkdir', state: 'done', code: made, done: 1, total: 1, bytes: 0, entries: 1, skipped: 0, trashed: false });
    }
    if (url === '/api/v1/files/upload') return json({ ticket: 'a'.repeat(32), id: 'x' });
    if (url.startsWith('/api/v1/files/upload/')) return upload === 200 ? json({}) : json({ error: { code: 'files_denied' } }, upload);
    if (url === '/api/v1/backup/saved') return new Response(null, { status: 204 });
    return json({ error: { code: 'not_found' } }, 404);
  });
}

async function save(fetch: ReturnType<typeof hardware>, before?: () => Promise<unknown>): Promise<void> {
  vi.stubGlobal('fetch', fetch);
  render(BackupPanel);
  await fireEvent.click(screen.getByRole('radio', { name: t.backupWherePlace }));
  await screen.findByLabelText(t.backupDrive);
  await before?.();
  for (const label of [t.backupPassword, t.backupPasswordAgain]) await fireEvent.input(screen.getByLabelText(label), { target: { value: 'korrekt-pferd-batterie' } });
  await fireEvent.click(screen.getByRole('button', { name: t.backupStore }));
}

const asked = (fetch: ReturnType<typeof hardware>, url: string) => fetch.mock.calls.filter((c) => c[0] === url);
const sent = (fetch: ReturnType<typeof hardware>, url: string) => JSON.parse(String(asked(fetch, url)[0]![1]!.body)) as Record<string, unknown>;

describe('a backup onto a drive', () => {
  it('goes to the folder oarfish-backups on the first drive and then counts as saved', async () => {
    drives.mnt = [{ mount_point: '/mnt/daten' }];
    const fetch = hardware(200);
    await save(fetch);
    await waitFor(() => expect(asked(fetch, '/api/v1/backup/saved')).toHaveLength(1));
    expect(sent(fetch, '/api/v1/files/change')).toMatchObject({ op: 'mkdir', root: 'mnt', path: 'daten', name: 'oarfish-backups' });
    const body = sent(fetch, '/api/v1/files/upload');
    expect(body).toMatchObject({ root: 'mnt', path: 'daten/oarfish-backups', replace: false });
    expect(body.name).toMatch(/^oarfish-\d{4}-\d\d-\d\d-\d{6}\.oarfish-backup$/);
  });

  it('goes to the own folder on the system drive, under another name, when there is no further drive', async () => {
    drives.mnt = [];
    const fetch = hardware(200, 'files_exists');
    await save(fetch, () => fireEvent.input(screen.getByLabelText(t.backupFolderName), { target: { value: 'meine-sicherungen' } }));
    await waitFor(() => expect(asked(fetch, '/api/v1/backup/saved')).toHaveLength(1));
    expect(sent(fetch, '/api/v1/files/upload')).toMatchObject({ root: 'home', path: 'anna/meine-sicherungen' });
  });

  it('makes no backup when the folder cannot be made', async () => {
    drives.mnt = [{ mount_point: '/mnt/daten' }];
    const fetch = hardware(200, 'files_write_not_allowed');
    await save(fetch);
    await screen.findByRole('alert');
    expect(asked(fetch, '/api/v1/backup')).toHaveLength(0);
  });

  it('forgets a chosen other folder when another drive is picked', async () => {
    drives.mnt = [{ mount_point: '/mnt/daten' }];
    const fetch = hardware(200);
    const list = vi.fn(async (url: string, init?: RequestInit) =>
      url === '/api/v1/files/list' ? json({ entries: [{ name: 'daten', kind: 'directory', size: 0, mtime: 0 }], total: 1, left_out: 0, more: false }) : fetch(url, init),
    );
    await save(list, async () => {
      const select = screen.getByLabelText(t.backupDrive);
      await fireEvent.change(select, { target: { value: ':other' } });
      await fireEvent.click(screen.getByRole('button', { name: t['filesRoot.mnt'] }));
      await fireEvent.click(await screen.findByRole('button', { name: 'daten/' }));
      await fireEvent.change(select, { target: { value: 'daten' } });
      await fireEvent.change(select, { target: { value: ':other' } });
    });
    expect((await screen.findByRole('alert')).textContent).toContain(t.backupNoPlace);
    expect(asked(fetch, '/api/v1/backup')).toHaveLength(0);
  });

  it('does not count as saved when it did not arrive', async () => {
    drives.mnt = [{ mount_point: '/mnt/daten' }];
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
