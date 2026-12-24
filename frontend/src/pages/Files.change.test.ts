// The page Dateien, writing (ADR 0017 A3, F3): the controls exist only while the
// administration mode is open, a big change is counted and confirmed, and the
// page follows the change to its end.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import Files from './Files.svelte';
import { filesReply, filesResponse } from '../lib/files.fixtures';
import { forgetFiles } from '../lib/files.svelte';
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
  it('shows one button and no function keys while the mode is closed', async () => {
    render(Files);
    await row(1, de['filesRoot.home']);
    expect(screen.getByTestId('unlock').textContent).toBe(de.filesUnlock);
    for (const id of ['fn-new', 'fn-rename', 'fn-copy', 'fn-move', 'fn-delete']) expect(screen.queryByTestId(id)).toBeNull();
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

  it('copies the marked entries to the other pane after a count, with the numbers of the count', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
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
    await fireEvent.click(screen.getByTestId('menubar-go'));
    await fireEvent.click(screen.getByTestId('menu-trash'));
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
    await fireEvent.click(screen.getByTestId('menubar-go'));
    await fireEvent.click(screen.getByTestId('menu-trash'));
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
    await fireEvent.click(screen.getByTestId('menubar-file'));
    expect(screen.getByTestId('menu-view')).toBeTruthy();
    expect(screen.getByTestId('menu-unlock')).toBeTruthy();
    for (const id of ['new', 'upload', 'rename', 'delete']) expect(screen.queryByTestId(`menu-${id}`)).toBeNull();
    await fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
    expect(screen.queryByRole('menu')).toBeNull();
  });

  it('selects everything and copies it from the menu', async () => {
    adoptAdmin({ open: true, remaining_seconds: 600 });
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('menubar-edit'));
    await fireEvent.click(screen.getByTestId('menu-select-all'));
    await fireEvent.click(screen.getByTestId('menubar-edit'));
    await fireEvent.click(screen.getByTestId('menu-copy'));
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
    await fireEvent.click(within(screen.getByTestId('pane-1')).getByLabelText(fmt('filesSelectToggle', { name: 'notizen.md' })));
    await fireEvent.click(screen.getByTestId('menubar-view'));
    await fireEvent.click(screen.getByTestId('menu-filter'));
    await fireEvent.input(screen.getByTestId('filter-1'), { target: { value: 'zzz' } });
    await fireEvent.click(screen.getByTestId('fn-delete'));
    expect(screen.queryByTestId('files-names')).toBeNull();
    expect(screen.getByTestId('files-notice').textContent).toBe(de.filesSelectFirst);
  });

  it('filters the listing by name and shows properties', async () => {
    render(Files);
    await openDemo();
    await fireEvent.click(screen.getByTestId('menubar-view'));
    await fireEvent.click(screen.getByTestId('menu-filter'));
    await fireEvent.input(screen.getByTestId('filter-1'), { target: { value: 'notiz' } });
    expect([...screen.getByTestId('pane-1').querySelectorAll<HTMLElement>('.name')].map((e) => e.title)).toEqual([de.filesUp, 'notizen.md']);
    await fireEvent.focus(await row(1, 'notizen.md'));
    await fireEvent.click(screen.getByTestId('menubar-file'));
    await fireEvent.click(screen.getByTestId('menu-properties'));
    expect(screen.getByTestId('files-properties-list').textContent).toContain('notizen.md');
  });
});
