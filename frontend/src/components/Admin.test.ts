// The header state and the password dialog of the administration mode (ADR 0014
// S3, TR1b-1; docs/UI.md, "Administration mode"). jsdom has no showModal and
// close: the stand-in sets and removes the open attribute as a browser does.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import AdminBar from './AdminBar.svelte';
import AdminDialog from './AdminDialog.svelte';
import { ensureAdmin } from '../lib/admin.svelte';
import { adminIsOpen, adoptAdmin, clearAdmin } from '../lib/adminState.svelte';
import { fmt, t } from '../lib/i18n';
import { setLang } from '../lib/lang.svelte';
import { forgetSession } from '../lib/session';

beforeAll(() => {
  const proto = HTMLDialogElement.prototype as unknown as { showModal: () => void; close: () => void };
  proto.showModal = function (this: HTMLDialogElement) {
    this.setAttribute('open', '');
  };
  proto.close = function (this: HTMLDialogElement) {
    this.removeAttribute('open');
    this.dispatchEvent(new Event('close'));
  };
});

const PASSWORD = 'Fake-Sentinel-Pw-7c2e';
const json = (status: number, body: unknown) => ({
  ok: status < 300,
  status,
  headers: new Headers(),
  json: async () => structuredClone(body),
});
let posts: string[];
let reply: () => ReturnType<typeof json>;

async function flush(ms = 0): Promise<void> {
  await vi.advanceTimersByTimeAsync(ms);
  await vi.advanceTimersByTimeAsync(0);
}
const byTestId = (id: string) => screen.getByTestId(id);
const text = (el: Element | null) => el?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const dialog = () => byTestId('adm-dialog') as HTMLDialogElement;
const input = () => screen.queryByTestId('adm-password') as HTMLInputElement | null;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] });
  vi.setSystemTime(new Date('2026-11-29T10:00:00Z'));
  posts = [];
  reply = () => json(200, { schema_version: 1, admin: { open: true, remaining_seconds: 900 } });
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit = {}) => {
      posts.push(`${init.method ?? 'GET'} ${url} ${typeof init.body === 'string' ? init.body : ''}`.trim());
      return reply();
    }),
  );
});
afterEach(() => {
  cleanup();
  clearAdmin();
  forgetSession();
  setLang('de');
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('the header state', () => {
  it('shows nothing while the mode is closed', () => {
    render(AdminBar);
    expect(screen.queryByTestId('adm-bar')).toBeNull();
  });

  it('says how many minutes are left and has the button that ends it', async () => {
    adoptAdmin({ open: true, remaining_seconds: 720 });
    render(AdminBar);
    expect(text(byTestId('adm-left'))).toBe(fmt('adminHeader', { min: 12 }));
    expect(text(byTestId('adm-left'))).toBe('Administrationsmodus, noch 12 Min.');
    expect(byTestId('adm-bar').getAttribute('aria-label')).toBe(t.adminBarLabel);
    await flush(60_000 * 2 + 1000);
    expect(text(byTestId('adm-left'))).toBe('Administrationsmodus, noch 10 Min.');
    await fireEvent.click(byTestId('adm-end'));
    await flush();
    expect(posts).toEqual(['DELETE /api/v1/admin']);
    expect(screen.queryByTestId('adm-bar')).toBeNull();
    expect(adminIsOpen()).toBe(false);
  });

  it('English', () => {
    setLang('en');
    adoptAdmin({ open: true, remaining_seconds: 300 });
    render(AdminBar);
    expect(text(byTestId('adm-left'))).toBe('Administration mode, 5 min. left');
    expect(text(byTestId('adm-end'))).toBe('End administration mode');
  });
});

describe('the password dialog', () => {
  let answered: Promise<boolean>;
  async function ask(): Promise<void> {
    render(AdminDialog);
    answered = ensureAdmin();
    await flush();
  }

  it('opens once for an action that needs the mode: a modal dialog with the focus on its title, a labelled password field', async () => {
    const outside = document.createElement('button');
    document.body.append(outside);
    outside.focus();
    await ask();
    const d = dialog();
    expect(d.hasAttribute('open')).toBe(true);
    const title = d.querySelector('h2')!;
    expect(title.textContent).toBe(t.adminDialogTitle);
    expect(d.getAttribute('aria-labelledby')).toBe(title.id);
    expect(document.activeElement).toBe(title);
    const field = input()!;
    expect(field.type).toBe('password');
    expect(field.getAttribute('autocomplete')).toBe('current-password');
    expect(screen.getByLabelText(t.adminPasswordLabel)).toBe(field);
    expect(text(document.getElementById('adm-help'))).toBe(t.adminPasswordHelp);
    expect((byTestId('adm-submit') as HTMLButtonElement).disabled).toBe(true);
    outside.remove();
  });

  it('the right password opens the mode, closes the dialog, clears the field, gives the focus back and answers true', async () => {
    const opener = document.createElement('button');
    document.body.append(opener);
    opener.focus();
    await ask();
    const field = input()!;
    field.value = PASSWORD;
    await fireEvent.input(field);
    expect((byTestId('adm-submit') as HTMLButtonElement).disabled).toBe(false);
    await fireEvent.submit(field.form!);
    await flush();
    expect(await answered).toBe(true);
    expect(posts).toEqual([`POST /api/v1/admin {"password":"${PASSWORD}"}`]);
    expect(field.value).toBe('');
    expect(dialog().hasAttribute('open')).toBe(false);
    expect(document.activeElement).toBe(opener);
    expect(adminIsOpen()).toBe(true);
    opener.remove();
  });

  it('a wrong password is one sentence under the field, the field is cleared and focused, the dialog stays', async () => {
    reply = () => json(403, { error: { code: 'wrong_password', message: 'English server text', recovery: 'x', correlation_id: '0123456789abcdef' } });
    await ask();
    const field = input()!;
    field.value = PASSWORD;
    await fireEvent.input(field);
    await fireEvent.submit(field.form!);
    await flush();
    const e = byTestId('adm-error');
    expect(text(e)).toBe(t['adminErr.wrong_password']);
    expect(e.getAttribute('role')).toBe('alert');
    expect(dialog().hasAttribute('open')).toBe(true);
    expect(field.value).toBe('');
    expect(field.getAttribute('aria-invalid')).toBe('true');
    expect(field.getAttribute('aria-describedby')).toBe('adm-help adm-error');
    expect(document.activeElement).toBe(field);
    expect(text(dialog())).not.toContain('English server text');
    expect(adminIsOpen()).toBe(false);
  });

  it('every refusal has its own sentence; the wait of rate_limited is in it', async () => {
    const cases: [number, string, Record<string, unknown>, string][] = [
      [429, 'rate_limited', { retry_after_seconds: 8 }, fmt('adminErr.rate_limited', { duration: '8 Sekunden' })],
      [409, 'too_many_grants', {}, t['adminErr.too_many_grants']],
      [503, 'unavailable', {}, t['adminErr.unavailable']],
      [502, 'internal', {}, t['adminErr.internal']],
      [503, 'admin_unavailable', {}, t['adminErr.admin_unavailable']],
      [409, 'verifier_mismatch', {}, t['adminErr.verifier_mismatch']],
      [429, 'open_rate_limited', {}, t['adminErr.open_rate_limited']],
      [502, 'something_new', {}, t.errorGeneric],
    ];
    for (const [status, code, extra, sentence] of cases) {
      cleanup();
      adminAnsweredReset();
      reply = () => json(status, { error: { code, message: 'English server text', recovery: 'x', correlation_id: '0123456789abcdef', ...extra } });
      await ask();
      input()!.value = PASSWORD;
      await fireEvent.input(input()!);
      await fireEvent.submit(input()!.form!);
      await flush();
      expect(text(byTestId('adm-error')), code).toBe(sentence);
    }
  });

  it('Abbrechen, Escape and the browser\'s own cancel close it, clear the field and answer false; nothing is sent', async () => {
    for (const how of ['cancel', 'escape', 'native'] as const) {
      cleanup();
      adminAnsweredReset();
      await ask();
      const field = input()!;
      field.value = PASSWORD;
      await fireEvent.input(field);
      if (how === 'cancel') await fireEvent.click(byTestId('adm-cancel'));
      else if (how === 'escape') await fireEvent.keyDown(dialog(), { key: 'Escape' });
      else await fireEvent(dialog(), new Event('cancel', { cancelable: true }));
      await flush();
      expect(await answered, how).toBe(false);
      expect(field.value, how).toBe('');
      expect(dialog().hasAttribute('open'), how).toBe(false);
    }
    expect(posts).toEqual([]);
  });

  it('the password is never in storage, the address or the page, and only the one POST carries it', async () => {
    reply = () => json(403, { error: { code: 'wrong_password', message: 'x', recovery: 'x', correlation_id: '0123456789abcdef' } });
    await ask();
    input()!.value = PASSWORD;
    await fireEvent.input(input()!);
    await fireEvent.submit(input()!.form!);
    await flush();
    expect(JSON.stringify({ ...localStorage, ...sessionStorage })).not.toContain(PASSWORD);
    expect(location.href).not.toContain(PASSWORD);
    expect(document.body.innerHTML).not.toContain(PASSWORD);
    expect(posts.filter((p) => p.includes(PASSWORD))).toHaveLength(1);
  });

  it('English', async () => {
    setLang('en');
    await ask();
    expect(dialog().querySelector('h2')!.textContent).toBe('Open the administration mode');
    expect(text(byTestId('adm-submit'))).toBe('Open');
  });
});

import { adminAnswered } from '../lib/admin.svelte';
function adminAnsweredReset(): void {
  adminAnswered(false);
}
