import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { adoptAdmin } from '../lib/adminState.svelte';
import SharesDialog from './SharesDialog.svelte';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const nas = { id: 'a'.repeat(32), name: 'nas', kind: 'smb', host: 'nas.lan', share: 'media', user: 'anna', mounted: true, reachable: false };

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it('shows a silent server without a way in, and sends the password once', async () => {
  adoptAdmin({ open: true, remaining_seconds: 900 });
  const sent: unknown[] = [];
  vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
    if ((init?.method ?? 'GET') === 'GET') return json({ schema_version: 1, shares: [nas] });
    sent.push(JSON.parse(String(init?.body)));
    return json({ error: { code: 'share_mount_failed' } }, 409);
  }));
  render(SharesDialog, { onclose: () => {}, onopen: () => {} });
  await screen.findByText('//nas.lan/media');
  expect(screen.queryByRole('button', { name: 'Öffnen' })).toBeNull();
  await fireEvent.click(screen.getByTestId('share-new'));
  for (const [id, value] of [['share-name', 'films'], ['share-host', 'nas.lan'], ['share-share', 'films'], ['share-user', 'anna'], ['share-password', 'secret']]) {
    await fireEvent.input(screen.getByTestId(id!), { target: { value } });
  }
  await fireEvent.submit(screen.getByTestId('share-name').closest('form')!);
  await waitFor(() => expect(sent).toEqual([{ action: 'add', name: 'films', kind: 'smb', host: 'nas.lan', share: 'films', user: 'anna', password: 'secret' }]));
  // The refusal is said, and what was typed stays for another try.
  await screen.findByText('Verbinden nicht möglich. Freigabe, Benutzer und Kennwort prüfen.');
  expect((screen.getByTestId('share-name') as HTMLInputElement).value).toBe('films');
});
