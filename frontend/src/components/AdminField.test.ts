import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, expect, test, vi } from 'vitest';
import { adminIsOpen, adoptAdmin } from '../lib/adminState.svelte';
import { t } from '../lib/i18n';
import AdminField from './AdminField.svelte';

afterEach(() => {
  cleanup();
  adoptAdmin(null);
  vi.unstubAllGlobals();
});

test('shows nothing and confirms at once while the mode is open', async () => {
  adoptAdmin({ open: true, remaining_seconds: 900 });
  const { component } = render(AdminField);
  expect(screen.queryByTestId('admin-field')).toBeNull();
  expect(await component.confirm()).toBe(true);
});

test('opens the mode with the typed password and clears it', async () => {
  const bodies: string[] = [];
  let right = false;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (_url: string, init?: RequestInit) => {
      bodies.push(String(init?.body));
      return right
        ? new Response(JSON.stringify({ schema_version: 1, admin: { open: true, remaining_seconds: 900 } }))
        : new Response(JSON.stringify({ error: { code: 'wrong_password' } }), { status: 403 });
    }),
  );
  const { component } = render(AdminField);
  const field = screen.getByTestId('adm-inline-password') as HTMLInputElement;

  expect(await component.confirm()).toBe(false);
  expect(bodies).toEqual([]);
  expect((await screen.findByRole('alert')).textContent).toBe(t.adminPasswordNeeded);

  field.value = 'wrong one';
  expect(await component.confirm()).toBe(false);
  expect(field.value).toBe('');
  expect((await screen.findByRole('alert')).textContent).toBe(t['adminErr.wrong_password']);

  right = true;
  field.value = 'right one';
  expect(await component.confirm()).toBe(true);
  expect(adminIsOpen()).toBe(true);
  expect(bodies).toHaveLength(2);
});
