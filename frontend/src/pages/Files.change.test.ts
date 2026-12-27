// The page Dateien, writing (ADR 0017 A3, F3): the controls exist only while the
// administration mode is open, a big change is counted and confirmed, and the
// page follows the change to its end.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import Files from './Files.svelte';
import { filesReply, filesResponse } from '../lib/files.fixtures';
import { forgetFiles, usedText, usersText } from '../lib/files.svelte';
import { adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { de, fmt, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';

let calls: { path: string; body: Record<string, unknown> }[] = [];

beforeEach(() => {
  calls = [];
  forgetFiles();
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init?: RequestInit) => {
      const body = typeof init?.body === 'string' ? (JSON.parse(init.body) as Record<string, unknown>) : {};
      calls.push({ path, body });
      const r = filesReply(path, body);
      if (!r) throw new TypeError('offline');
      return filesResponse(r);
    }),
  );
});
afterEach(() => {
  cleanup();
  clearAdmin();
  setLang('de');
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const row = (n: 1 | 2, name: string) =>
  vi.waitFor(() => {
    const found = [...screen.getByTestId(`pane-${n}`).querySelectorAll<HTMLElement>('.name')].find((e) => e.title === name);
    expect(found, name).toBeTruthy();
    return found!;
  });

async function openDemo(): Promise<void> {
  await fireEvent.click(await row(1, t['filesRoot.home']));
  await fireEvent.click(await row(1, 'demo'));
  await row(1, 'notizen.md');
  await fireEvent.click(await row(2, t['filesRoot.srv']));
  await row(2, 'www');
  // The pane that was clicked last is the active one: go back to the first.
  (await row(1, 'notizen.md')).focus();
}

describe('files page, writing', () => {
  it('shows one button and no control that changes while the mode is closed', async () => {
    render(Files);
    await row(1, de['filesRoot.home']);
    expect(screen.getByTestId('unlock').textContent).toBe(de.filesUnlock);
    for (const id of ['fn-new', 'fn-upload', 'fn-copy', 'fn-move']) expect(screen.queryByTestId(id)).toBeNull();
    expect(calls.some((c) => c.path === '/api/v1/files/change')).toBe(false);
  });

  it('creates a folder: the name goes in the body and nothing is counted', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('fn-new'));
    await fireEvent.input(screen.getByTestId('files-name'), { target: { value: 'Neu' } });
    await fireEvent.click(screen.getByTestId('files-go'));
    await vi.waitFor(() => expect(calls.find((c) => c.path === '/api/v1/files/change')?.body).toEqual({ op: 'mkdir', root: 'home', path: 'demo', name: 'Neu' }));
    await vi.waitFor(() => expect(screen.getByTestId('files-notice').textContent).toBe(fmt('filesFinishedCounts', { entries: '4' })));
    expect(calls.some((c) => c.body.op === 'count')).toBe(false);
  });

  it('offers no delete, rename or move for what an app uses, and says why', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await fireEvent.click(await row(1, t['filesRoot.srv']));
    await fireEvent.click(await row(1, 'oarfish-apps'));
    await fireEvent.contextMenu(await row(1, 'navidrome'));
    const menu = await screen.findByRole('menu');
    for (const id of ['rename', 'move', 'delete']) expect(within(menu).queryByTestId(`menu-${id}`)).toBeNull();
    expect(within(menu).getByTestId('menu-copy')).toBeTruthy();
    expect(menu.textContent).toContain('Wird von Navidrome benutzt');
    await fireEvent.keyDown(menu, { key: 'Escape' });
    for (const key of ['F2', 'F8']) {
      await fireEvent.keyDown(await row(1, 'navidrome'), { key });
      expect(screen.getByTestId('files-notice').textContent).toBe('Dieser Ordner wird von Navidrome benutzt. Er lässt sich deshalb nicht löschen, umbenennen oder verschieben.');
      expect(screen.queryByTestId('files-go')).toBeNull();
    }
    await fireEvent.click(screen.getByTestId('select-visible'));
    expect(screen.getByTestId('bulk-used').textContent).toBe('Wird von Navidrome benutzt');
    expect(screen.queryByTestId('bulk-delete')).toBeNull();
    // The folder of an app that is gone can be deleted.
    await fireEvent.click(screen.getByTestId('bulk-clear'));
    await fireEvent.contextMenu(await row(1, 'jellyfin'));
    expect(within(await screen.findByRole('menu')).getByTestId('menu-delete')).toBeTruthy();
    expect(calls.some((c) => c.path === '/api/v1/files/change')).toBe(false);
  });

  it('names the apps that use an entry', () => {
    const entry = (used: string[]) => ({ name: 'x', kind: 'directory' as const, size: 0, mtime: 0, used });
    expect(usersText([entry([])])).toBe('einer App');
    expect(usersText([entry(['pihole']), entry(['pihole', 'kino'])])).toBe('Pi-hole und kino');
    expect(usersText([entry(['a', 'b', 'c', 'd'])])).toBe('mehreren Apps');
    expect(usedText({ ...entry(['navidrome']), kind: 'file' })).toMatch(/^Diese Datei wird von Navidrome benutzt\./);
  });

  it('copies the marked entries to the other pane after a count, with the numbers of the count', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('select-mode'));
    await fireEvent.click(within(screen.getByTestId('pane-1')).getByLabelText(fmt('filesSelectToggle', { name: 'notizen.md' })));
    await fireEvent.click(screen.getByTestId('fn-copy'));
    await vi.waitFor(() => expect(screen.getByTestId('files-counted').textContent).toBe(fmt('filesDlgCount', { entries: '4', size: '2,0 KiB' })));
    await fireEvent.click(screen.getByTestId('files-go'));
    await vi.waitFor(() =>
      expect(calls.filter((c) => c.path === '/api/v1/files/change').at(-1)?.body).toEqual({
        op: 'copy', root: 'home', path: 'demo', names: ['notizen.md'], dest_root: 'srv', dest_path: '', replace: false, expect: 4,
      }),
    );
  });

  it('asks to select something first', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await row(1, de['filesRoot.home']);
    await fireEvent.click(screen.getByTestId('fn-copy'));
    expect(screen.queryByTestId('files-name')).toBeNull();
  });
});

describe('files page, trash and replace', () => {
  const changes = () => calls.filter((c) => c.path === '/api/v1/files/change').map((c) => c.body);

  it('lists the trash of the place and restores what was chosen', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('open-trash'));
    const list = await vi.waitFor(() => screen.getByTestId('trash-list'));
    expect((screen.getByTestId('trash-restore') as HTMLButtonElement).disabled).toBe(true);
    await fireEvent.click(within(list).getByRole('checkbox'));
    await fireEvent.click(screen.getByTestId('trash-restore'));
    await vi.waitFor(() => expect(changes().at(-1)).toEqual({ op: 'restore', root: 'home', path: 'demo', names: ['0000000000001-0000000a'] }));
    expect(changes()[0]).toEqual({ op: 'trash_list', root: 'home', path: 'demo' });
  });

  it('empties the trash only after the second question', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('open-trash'));
    await vi.waitFor(() => screen.getByTestId('trash-list'));
    await fireEvent.click(screen.getByTestId('trash-clear'));
    expect(changes().some((b) => b.op === 'trash_empty')).toBe(false);
    await fireEvent.click(screen.getByTestId('trash-clear'));
    await vi.waitFor(() => expect(changes().at(-1)).toEqual({ op: 'trash_empty', root: 'home', path: 'demo' }));
  });
});

describe('files page, upload and drag', () => {
  const uploads = () => calls.filter((c) => c.path.startsWith('/api/v1/files/upload')).map((c) => [c.path, c.body.name, c.body.replace]);
  const choose = async (name: string) => {
    const input = screen.getByTestId('files-chooser') as HTMLInputElement;
    Object.defineProperty(input, 'files', { value: [new File(['abc'], name)], configurable: true });
    await fireEvent.change(input);
  };

  it('asks before it replaces, then sends the content to the ticket', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await choose('da.txt');
    await vi.waitFor(() => screen.getByText(fmt('filesDlgTaken', { name: 'da.txt' })));
    expect(uploads()).toHaveLength(1);
    await fireEvent.click(screen.getByRole('button', { name: t.filesDlgReplace }));
    await vi.waitFor(() => expect(screen.getByTestId('files-notice').textContent).toBe(fmt('filesUploaded', { n: '1' })));
    expect(uploads()).toEqual([
      ['/api/v1/files/upload', 'da.txt', false],
      ['/api/v1/files/upload', 'da.txt', true],
      ['/api/v1/files/upload/' + 'f'.repeat(32), undefined, undefined],
    ]);
  });

  it('opens the dialog of the copy when entries are dropped on the other pane, and does nothing alone', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    const from = (await row(1, 'notizen.md')).closest('[role="row"]')!;
    await fireEvent.dragStart(from);
    await fireEvent.drop(screen.getByTestId('slot-2'));
    await vi.waitFor(() => screen.getByTestId('files-counted'));
    expect(calls.filter((c) => c.path === '/api/v1/files/change').map((c) => c.body.op)).toEqual(['count']);
  });
});

describe('files page, menus', () => {
  it('shows only reading functions while the mode is closed', async () => {
    render(Files);
    await openDemo();
    await fireEvent.keyDown(await row(1, 'notizen.md'), { key: 'F9' });
    expect(screen.getByTestId('menu-view')).toBeTruthy();
    for (const id of ['new', 'upload', 'newfile', 'link', 'rename', 'copy', 'pack', 'chmod', 'delete']) expect(screen.queryByTestId(`menu-${id}`)).toBeNull();
    await fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('selects everything and copies it from the bar of the selection', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('select-visible'));
    await fireEvent.click(screen.getByTestId('bulk-copy'));
    await vi.waitFor(() => expect((calls.find((c) => c.body.op === 'count')?.body.names as string[]).length).toBeGreaterThan(1));
  });

  it('opens the functions of a row with the right button', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await fireEvent.contextMenu(await row(1, 'notizen.md'));
    await fireEvent.click(screen.getByTestId('menu-rename'));
    expect((screen.getByTestId('files-name') as HTMLInputElement).value).toBe('notizen.md');
  });

  it('never acts on a marked entry that the filter hides', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('select-mode'));
    await fireEvent.click(within(screen.getByTestId('pane-1')).getByLabelText(fmt('filesSelectToggle', { name: 'notizen.md' })));
    await fireEvent.input(screen.getByTestId('files-search'), { target: { value: 'zzz' } });
    expect(screen.queryByTestId('bulk-bar')).toBeNull();
    await fireEvent.keyDown(await row(1, de.filesUp), { key: 'F8' });
    expect(screen.queryByTestId('files-names')).toBeNull();
    expect(screen.getByTestId('files-notice').textContent).toBe(de.filesSelectFirst);
  });

  it('acts from the details on that entry alone, whatever is marked', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('select-visible'));
    await fireEvent.click(within(screen.getByTestId('pane-1')).getByRole('button', { name: fmt('filesDetailsOf', { name: 'notizen.md' }) }));
    await fireEvent.click(screen.getByTestId('detail-delete'));
    expect(screen.getByTestId('files-names').textContent).toBe('notizen.md');
  });
});

describe('files page, further functions', () => {
  const changes = () => calls.filter((c) => c.path === '/api/v1/files/change').map((c) => c.body);

  async function choose(menu: string, name = 'notizen.md'): Promise<void> {
    (await row(1, name)).focus();
    await fireEvent.keyDown(await row(1, name), { key: 'F9' });
    await fireEvent.click(screen.getByTestId(`menu-${menu}`));
  }

  beforeEach(() => adoptAdmin({ open: true, remaining_seconds: 600 }));

  it('makes a link with its name and target', async () => {
    render(Files);
    await openDemo();
    await choose('link');
    await fireEvent.input(screen.getByTestId('files-name'), { target: { value: 'l' } });
    await fireEvent.input(screen.getByTestId('files-target'), { target: { value: 'notizen.md' } });
    await fireEvent.click(screen.getByTestId('files-go'));
    await vi.waitFor(() => expect(changes().at(-1)).toEqual({ op: 'symlink', root: 'home', path: 'demo', name: 'l', target: 'notizen.md' }));
  });

  it('sets the chosen rights', async () => {
    render(Files);
    await openDemo();
    await choose('chmod');
    await fireEvent.click(screen.getByTestId('right-0-2'));
    await fireEvent.click(screen.getByTestId('files-go'));
    await vi.waitFor(() => expect(changes().at(-1)).toMatchObject({ op: 'chmod', names: ['notizen.md'], mode: 0o744, recursive: false }));
  });

  it('packs after a count, under a name that can be changed', async () => {
    render(Files);
    await openDemo();
    await choose('pack');
    expect((screen.getByTestId('files-name') as HTMLInputElement).value).toBe('notizen.md.zip');
    await vi.waitFor(() => expect(screen.getByTestId('files-counted')).toBeTruthy());
    await fireEvent.click(screen.getByTestId('files-go'));
    await vi.waitFor(() => expect(changes().at(-1)).toMatchObject({ op: 'pack', names: ['notizen.md'], name: 'notizen.md.zip' }));
  });

  it('asks before changes in the editor are thrown away', async () => {
    render(Files);
    await openDemo();
    await choose('edit');
    const field = (await vi.waitFor(() => screen.getByTestId('files-text'))) as HTMLTextAreaElement;
    await fireEvent.input(field, { target: { value: field.value + 'x' } });
    await fireEvent.click(screen.getByTestId('files-edit-close'));
    expect(screen.getByTestId('files-discard')).toBeTruthy();
    await fireEvent.click(screen.getByTestId('files-edit-close'));
    await vi.waitFor(() => expect(screen.queryByTestId('files-text')).toBeNull());
  });

  it('saves with the size and time of the opened file', async () => {
    render(Files);
    await openDemo();
    await choose('edit');
    const field = (await vi.waitFor(() => screen.getByTestId('files-text'))) as HTMLTextAreaElement;
    await fireEvent.input(field, { target: { value: 'neu' } });
    await fireEvent.click(screen.getByTestId('files-save'));
    await vi.waitFor(() => expect(calls.find((c) => c.path === '/api/v1/files/upload')?.body).toMatchObject({ name: 'notizen.md', size: 3, replace: false }));
    const body = calls.find((c) => c.path === '/api/v1/files/upload')!.body;
    expect(typeof body.base_size).toBe('number');
    expect(typeof body.base_mtime).toBe('number');
  });

  it('says when a saved file has no old version left', async () => {
    render(Files);
    await openDemo();
    await choose('edit');
    const field = (await vi.waitFor(() => screen.getByTestId('files-text'))) as HTMLTextAreaElement;
    await fireEvent.input(field, { target: { value: 'neu' } });
    await fireEvent.click(screen.getByTestId('files-save'));
    await vi.waitFor(() => expect(screen.getByTestId('files-notice').textContent).toBe(de.filesSavedNoOld));
  });

  it('says how many entries an archive left out', async () => {
    const answer = vi.mocked(fetch).getMockImplementation()!;
    vi.mocked(fetch).mockImplementation(async (path, init) => {
      if (String(path).startsWith('/api/v1/files/change?id='))
        return filesResponse({ status: 200, body: { schema_version: 1, id: '0123456789abcdef', op: 'files.pack', state: 'done', code: 'success', done: 1, total: 1, bytes: 1, entries: 1, skipped: 2, trashed: false } });
      return answer(path, init);
    });
    render(Files);
    await openDemo();
    await choose('pack');
    await vi.waitFor(() => expect(screen.getByTestId('files-counted')).toBeTruthy());
    await fireEvent.click(screen.getByTestId('files-go'));
    await vi.waitFor(() => expect(screen.getByTestId('files-notice').textContent).toContain(fmt('filesFinishedSkipped', { n: '2' })));
  });
});
