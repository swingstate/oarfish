import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { adoptAdmin } from '../lib/adminState.svelte';
import TrashCard from './TrashCard.svelte';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it('shows the share and saves a new one', async () => {
  adoptAdmin({ open: true, remaining_seconds: 900 });
  const sent: unknown[] = [];
  vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
    if ((init?.method ?? 'GET') === 'GET') return json({ schema_version: 1, trash_percent: 5 });
    sent.push(JSON.parse(String(init?.body)));
    return json({ schema_version: 1, trash_percent: 0 });
  }));
  render(TrashCard);
  const box = (await screen.findByRole('combobox')) as HTMLSelectElement;
  expect(box.value).toBe('5');
  await fireEvent.change(box, { target: { value: '0' } });
  await waitFor(() => expect(sent).toEqual([{ trash_percent: 0 }]));
  expect(box.value).toBe('0');
});

it('is not there where there are no files', async () => {
  const fetchFn = vi.fn(async () => json({}, 503));
  vi.stubGlobal('fetch', fetchFn);
  render(TrashCard);
  await waitFor(() => expect(fetchFn).toHaveBeenCalled());
  expect(screen.queryByTestId('trash-card')).toBeNull();
});
