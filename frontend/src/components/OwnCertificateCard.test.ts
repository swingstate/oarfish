import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { adoptAdmin } from '../lib/adminState.svelte';
import type { SettingsView } from '../lib/settings';
import OwnCertificateCard from './OwnCertificateCard.svelte';

const base: SettingsView = {
  schema_version: 1,
  lan: 'on',
  from_lan: true,
  lan_off_available: false,
  pending: null,
  notice: null,
  addresses: ['fd00::7', '192.168.0.7'],
  cert_sha256: 'a'.repeat(64),
  key_sha256: 'b'.repeat(64),
  update_notice: 'on',
  own_ca: 'off',
  ca_sha256: '',
};
const on: SettingsView = { ...base, own_ca: 'on', ca_sha256: 'c'.repeat(64) };

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('OwnCertificateCard', () => {
  it('offers only the switch while off', () => {
    render(OwnCertificateCard, { view: base, onview: () => {} });
    expect(screen.getByRole('button', { name: 'Einschalten' })).toBeTruthy();
    expect(screen.queryByRole('link')).toBeNull();
    expect(screen.queryByRole('img')).toBeNull();
  });

  const serveCa = () => vi.stubGlobal('fetch', vi.fn(async () => new Response(new Uint8Array([48, 1, 2]))));

  it('shows the covered addresses, the tabs and the fingerprint while on', async () => {
    serveCa();
    render(OwnCertificateCard, { view: on, onview: () => {} });
    for (const a of on.addresses) expect(screen.getByTestId('ca-covered').textContent).toContain(a);
    expect(screen.getByTestId('ca-fingerprint').textContent).toContain('CC:CC');
    for (const name of ['Mac', 'iPhone', 'Windows', 'Linux', 'Android']) expect(screen.getByRole('button', { name })).toBeTruthy();
  });

  it('offers each computer a command with the certificate in it', async () => {
    serveCa();
    render(OwnCertificateCard, { view: on, onview: () => {} });
    for (const [name, tool] of [['Mac', 'security add-trusted-cert'], ['Windows', 'certutil -user'], ['Linux', 'update-ca-certificates']]) {
      await fireEvent.click(screen.getByRole('button', { name }));
      await vi.waitFor(() => expect(screen.getAllByTestId('ca-command')[0]?.textContent).toContain(tool));
      expect(screen.getAllByTestId('ca-command')[0]?.textContent).toContain('MAEC');
    }
  });

  it('gives the iPhone a QR code and the download, and no command', async () => {
    serveCa();
    render(OwnCertificateCard, { view: on, onview: () => {} });
    await fireEvent.click(screen.getByRole('button', { name: 'iPhone' }));
    expect(screen.getByRole('img', { name: 'QR-Code zum Zertifikat' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Zertifikat herunterladen' }).getAttribute('href')).toBe('/ca.crt');
    expect(screen.queryByTestId('ca-command')).toBeNull();
  });

  it('switches on and hands over the new view', async () => {
    adoptAdmin({ open: true, remaining_seconds: 900 });
    const fetchFn = vi.fn(async (_url: string, _init?: RequestInit) => new Response(JSON.stringify(on), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    vi.stubGlobal('fetch', fetchFn);
    const onview = vi.fn();
    render(OwnCertificateCard, { view: base, onview });
    await fireEvent.click(screen.getByRole('button', { name: 'Einschalten' }));
    await vi.waitFor(() => expect(onview).toHaveBeenCalledWith(on));
    expect(JSON.parse(String(fetchFn.mock.calls[0]?.[1]?.body))).toEqual({ op: 'set_own_ca', own_ca: 'on' });
  });

  it('asks before it switches off', async () => {
    render(OwnCertificateCard, { view: on, onview: () => {} });
    await fireEvent.click(screen.getByRole('button', { name: 'Ausschalten' }));
    expect(screen.getByTestId('ca-off-confirm')).toBeTruthy();
  });
});
