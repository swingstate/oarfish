import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { adminForSession, adoptAdmin } from '../lib/adminState.svelte';
import { t } from '../lib/i18n';
import AdminTimeCard from './AdminTimeCard.svelte';

const account = (admin_minutes: number, admin_choice = true) =>
  new Response(JSON.stringify({ schema_version: 1, username: 'admin-test', display_name: '', start_folder: '', admin_minutes, admin_choice, created_at: '', sessions: [], activity: [] }));

afterEach(() => {
  cleanup();
  adoptAdmin(null);
  vi.unstubAllGlobals();
});

it('saves how long the mode lasts, and names the risk of the longest choice', async () => {
  adoptAdmin({ open: true, remaining_seconds: 900 });
  expect(adminForSession()).toBe(false);
  const sent: unknown[] = [];
  vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
    if (!init?.body) return account(15);
    sent.push(JSON.parse(String(init.body)));
    return account(720);
  }));
  render(AdminTimeCard);
  const box = (await screen.findByRole('combobox')) as HTMLSelectElement;
  expect([...box.options].map((o) => o.textContent)).toEqual(['5 Minuten', '10 Minuten', '15 Minuten', '30 Minuten', '60 Minuten', t.adminTimeSession]);
  expect(box.value).toBe('15');
  await fireEvent.change(box, { target: { value: '720' } });
  expect(await screen.findByText(t.adminTimeRisk)).toBeTruthy();
  expect(sent).toEqual([{ admin_minutes: 720 }]);
  expect(box.value).toBe('720');
});

it('keeps the old value and says so when saving fails', async () => {
  adoptAdmin({ open: true, remaining_seconds: 43000 });
  expect(adminForSession()).toBe(true);
  vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => (init?.body ? new Response('{}', { status: 503 }) : account(30))));
  render(AdminTimeCard);
  const box = (await screen.findByRole('combobox')) as HTMLSelectElement;
  await fireEvent.change(box, { target: { value: '60' } });
  expect(await screen.findByText(t.accSaveFailed)).toBeTruthy();
  expect(box.value).toBe('30');
});

it('is not there while the installed components do not know the choice', async () => {
  const fetchFn = vi.fn(async () => account(15, false));
  vi.stubGlobal('fetch', fetchFn);
  render(AdminTimeCard);
  await waitFor(() => expect(fetchFn).toHaveBeenCalled());
  expect(screen.queryByTestId('admin-time-card')).toBeNull();
});
