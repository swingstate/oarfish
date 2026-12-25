import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { adoptAdmin, clearAdmin } from '../../lib/adminState.svelte';
import { de } from '../../lib/i18n';
import type { Share } from '../../lib/shares';
import ShareForm from './ShareForm.svelte';
import SharesTab from './SharesTab.svelte';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const nas: Share = { id: 'a'.repeat(32), name: 'nas', kind: 'smb', host: 'nas.lan', share: 'media', user: 'anna', mounted: true, reachable: true };
let sent: unknown[] = [];
let answer = () => json({ schema_version: 1 });

beforeEach(() => {
  sent = [];
  answer = () => json({ schema_version: 1 });
  adoptAdmin({ open: true, remaining_seconds: 900 });
  vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
    sent.push(JSON.parse(String(init?.body)));
    return answer();
  }));
});
afterEach(() => {
  cleanup();
  clearAdmin();
  vi.unstubAllGlobals();
});

const tab = (shares: Share[] | null, more = {}) => render(SharesTab, { shares, loaded: true, onreload: async () => {}, onconnect: () => {}, onopen: () => {}, ...more });

it('sends the password once; a refusal is said and what was typed stays', async () => {
  answer = () => json({ error: { code: 'share_mount_failed' } }, 409);
  const onadded = vi.fn();
  render(ShareForm, { onclose: () => {}, onadded });
  for (const [id, value] of [['share-name', 'films'], ['share-host', 'nas.lan'], ['share-share', 'films'], ['share-user', 'anna'], ['share-password', 'secret']]) {
    await fireEvent.input(screen.getByTestId(id!), { target: { value } });
  }
  await fireEvent.submit(screen.getByTestId('share-name').closest('form')!);
  await screen.findByText(de['sharesErr.share_mount_failed']);
  expect(sent).toEqual([{ action: 'add', name: 'films', kind: 'smb', host: 'nas.lan', share: 'films', user: 'anna', password: 'secret' }]);
  expect((screen.getByTestId('share-name') as HTMLInputElement).value).toBe('films');
  expect(onadded).not.toHaveBeenCalled();
  answer = () => json({ schema_version: 1 });
  await fireEvent.submit(screen.getByTestId('share-name').closest('form')!);
  await waitFor(() => expect(onadded).toHaveBeenCalledTimes(1));
});

it('a server that is silent has no way in, and the card says so', () => {
  tab([{ ...nas, reachable: false }]);
  expect(screen.getByTestId('share-nas').textContent).toContain(de.sharesSilent);
  expect(screen.queryByText(de.sharesOpenManager)).toBeNull();
});

it('disconnects from the menu of the card, and removes only after the question', async () => {
  const onreload = vi.fn(async () => {});
  tab([nas], { onreload });
  const dots = screen.getByRole('button', { name: 'Aktionen für nas' });
  await fireEvent.click(dots);
  await fireEvent.click(screen.getByTestId('menu-disconnect'));
  await waitFor(() => expect(onreload).toHaveBeenCalledTimes(1));
  await fireEvent.click(dots);
  await fireEvent.click(screen.getByTestId('menu-remove'));
  expect(sent).toEqual([{ action: 'unmount', id: nas.id }]);
  await fireEvent.click(screen.getByTestId('share-remove-go'));
  await waitFor(() => expect(sent.at(-1)).toEqual({ action: 'remove', id: nas.id }));
});

it('a refusal names the share', async () => {
  answer = () => json({ error: { code: 'volume_in_use' } }, 409);
  tab([nas]);
  await fireEvent.click(screen.getByRole('button', { name: 'Aktionen für nas' }));
  await fireEvent.click(screen.getByTestId('menu-disconnect'));
  await screen.findByText(`nas: ${de['sharesErr.volume_in_use']}`);
});

it('no share, and a hardware that cannot connect one', () => {
  tab([]);
  expect(screen.getByTestId('shares-none')).toBeTruthy();
  cleanup();
  tab(null);
  expect(screen.getByTestId('shares-unavailable')).toBeTruthy();
  expect(screen.queryByTestId('share-new')).toBeNull();
});
