import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { t } from '../../lib/i18n';
import BackupPanel from './lazy/BackupPanel.svelte';

vi.mock('../../lib/admin.svelte', () => ({ ensureAdmin: () => Promise.resolve(true) }));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

async function send(password: string, again: string): Promise<void> {
  await fireEvent.input(screen.getByLabelText(t.backupPassword), { target: { value: password } });
  await fireEvent.input(screen.getByLabelText(t.backupPasswordAgain), { target: { value: again } });
  await fireEvent.click(screen.getByRole('button', { name: t.backupCreate }));
}

describe('BackupPanel', () => {
  it('sends nothing for a short or a mistyped password', async () => {
    const fetch = vi.fn();
    vi.stubGlobal('fetch', fetch);
    render(BackupPanel);
    await send('short', 'short');
    expect(screen.getByText(t['backupErr.weak_password'])).toBeTruthy();
    await send('korrekt-pferd-batterie', 'korrekt-pferd-batterien');
    expect(screen.getByText(t.backupMismatch)).toBeTruthy();
    expect(fetch).not.toHaveBeenCalled();
  });

  it('shows why the backup was refused', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { code: 'backup_unavailable' } }), { status: 503 }));
    vi.stubGlobal('fetch', fetch);
    render(BackupPanel);
    await send('korrekt-pferd-batterie', 'korrekt-pferd-batterie');
    expect(await screen.findByText(t['backupErr.backup_unavailable'])).toBeTruthy();
  });

  it('asks only for the chosen parts and refuses none', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { code: 'busy' } }), { status: 409 }));
    vi.stubGlobal('fetch', fetch);
    render(BackupPanel);
    await fireEvent.click(screen.getByRole('checkbox', { name: new RegExp(t.restoreShares) }));
    await send('korrekt-pferd-batterie', 'korrekt-pferd-batterie');
    expect(await screen.findByText(t['backupErr.busy'])).toBeTruthy();
    expect(JSON.parse(String(fetch.mock.calls[0]![1].body)).sections).toEqual(['account', 'settings', 'apps']);
    await fireEvent.click(screen.getByRole('checkbox', { name: new RegExp(t.backupPartApps) }));
    await fireEvent.click(screen.getByRole('checkbox', { name: new RegExp(t.backupPartAccount) }));
    await fireEvent.click(screen.getByRole('checkbox', { name: new RegExp(`^${t.restoreSettings}`) }));
    expect((screen.getByRole('button', { name: t.backupCreate }) as HTMLButtonElement).disabled).toBe(true);
  });
});
