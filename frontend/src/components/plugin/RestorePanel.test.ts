import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fmt, t } from '../../lib/i18n';
import RestorePanel from './lazy/RestorePanel.svelte';

vi.mock('../../lib/admin.svelte', () => ({ ensureAdmin: () => Promise.resolve(true) }));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const input = (label: string, value: string) => fireEvent.input(screen.getByLabelText(label), { target: { value } });

async function check(): Promise<void> {
  const chosen = screen.getByLabelText(t.restoreFile) as HTMLInputElement;
  Object.defineProperty(chosen, 'files', { value: [new File(['x'], 'a.oarfish-backup')], configurable: true, writable: true });
  await fireEvent.change(chosen);
  await input(t.restorePassword, 'korrekt-pferd-batterie');
  await fireEvent.click(screen.getByRole('button', { name: t.restoreCheck }));
}

describe('RestorePanel', () => {
  it('shows the content, restores the chosen parts and says that apps are not in it', async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        json({ created: '2026-01-02T03:04:05Z', hardware: 'old', release: 'v0', account: { username: 'other' }, settings: { lan: true, tailnet: false }, shares: [{ name: 'nas', host: 'h', share: 's', exists: false }] }),
      )
      .mockResolvedValueOnce(json({ settings: 'done', account: 'skipped', shares: [{ name: 'nas', result: 'share_unreachable' }], sign_in_again: false }));
    vi.stubGlobal('fetch', fetch);
    render(RestorePanel);
    await check();
    expect(await screen.findByText(t.restoreNetworkHint)).toBeTruthy();
    expect(screen.getByText(t.backupNoApps)).toBeTruthy();
    await fireEvent.click(screen.getByRole('checkbox', { name: fmt('restoreAccount', { name: 'other' }) }));
    await fireEvent.click(screen.getByRole('button', { name: t.restoreStart }));
    expect(await screen.findByText(`nas: ${t['sharesErr.share_unreachable']}`)).toBeTruthy();
    expect(screen.getByText(t.backupNoApps)).toBeTruthy();
    const sent = JSON.parse(String(fetch.mock.calls[1]![1].body));
    expect([sent.account, sent.settings, sent.shares, sent.current_password]).toEqual([false, true, true, '']);
  });

  it('says why a file is refused', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(json({ error: { code: 'wrong_backup_password' } }, 422)));
    render(RestorePanel);
    await check();
    expect(await screen.findByText(t['backupErr.wrong_backup_password'])).toBeTruthy();
  });
});
