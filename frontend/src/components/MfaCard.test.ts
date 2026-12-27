// The second factor: the card on the page Konto and the second sign-in step (ADR 0024).
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import MfaCard from './MfaCard.svelte';
import Login from '../pages/Login.svelte';
import { fmt, t } from '../lib/i18n';
import { forgetSession } from '../lib/session';
import { signedIn } from '../lib/session.fixtures';

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
let sent: { path: string; body: Record<string, string> }[] = [];

function serve(answer: (path: string, method: string) => Response): void {
  sent = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (path: string, init: RequestInit = {}) => {
      if (typeof init.body === 'string') sent.push({ path, body: JSON.parse(init.body) as Record<string, string> });
      return answer(path, init.method ?? 'GET');
    }),
  );
}

const type = (label: string, value: string) => fireEvent.input(screen.getByLabelText(label), { target: { value } });
const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }));

afterEach(() => {
  cleanup();
  forgetSession();
  vi.unstubAllGlobals();
});

describe('MfaCard', () => {
  it('switches on with password, QR code and code, and shows the recovery codes once', async () => {
    const uri = 'otpauth://totp/Oarfish:admin?secret=JBSWY3DPEHPK3PXP&issuer=Oarfish';
    serve((path) => {
      if (path.endsWith('/setup')) return json(200, { schema_version: 1, secret: 'JBSWY3DPEHPK3PXP', otpauth_uri: uri });
      if (path.endsWith('/enable')) return json(200, { schema_version: 1, enabled: true, recovery_codes_left: 10, recovery_codes: ['aaaa-bbbb-cccc-dddd'] });
      return json(200, { schema_version: 1, enabled: false, recovery_codes_left: 0 });
    });
    render(MfaCard);
    await waitFor(() => expect(screen.getByText(t.mfaOff)).toBeTruthy());
    await press(t.mfaSetup);
    await type(t.currentPasswordLabel, 'Sentinel-Pw-3e9f1c7a');
    await press(t.mfaContinue);
    await waitFor(() => expect(screen.getByRole('img', { name: t.mfaQrLabel })).toBeTruthy());
    expect(screen.getByRole('link', { name: t.mfaOpenApp }).getAttribute('href')).toBe(uri);
    await type(t.mfaCodeLabel, '123456');
    await press(t.mfaEnable);
    await waitFor(() => expect(screen.getByText('aaaa-bbbb-cccc-dddd')).toBeTruthy());
    expect(screen.queryByTestId('mfa-secret')).toBeNull();
    await press(t.mfaCodesSaved);
    expect(screen.queryByText('aaaa-bbbb-cccc-dddd')).toBeNull();
    expect(screen.getByText(fmt('mfaOn', { count: 10 }))).toBeTruthy();
    expect(sent.map((s) => s.body)).toEqual([{ password: 'Sentinel-Pw-3e9f1c7a' }, { code: '123456' }]);
  });

  it('lists the trusted browsers and removes one', async () => {
    const trusted = [{ id: 'abc', client: 'Safari · Mac', created_at: '2026-12-01T00:00:00Z', expires_at: '2026-12-31T00:00:00Z', current: true }];
    serve((_, method) => json(200, { schema_version: 1, enabled: true, recovery_codes_left: 10, trusted_browsers: method === 'GET' ? trusted : [] }));
    render(MfaCard);
    await waitFor(() => expect(screen.getByTestId('mfa-trusted').textContent).toContain('Safari · Mac'));
    await press(t.mfaUntrust);
    await waitFor(() => expect(screen.queryByTestId('mfa-trusted')).toBeNull());
    expect(sent).toEqual([{ path: '/api/v1/account/mfa/trusted', body: { id: 'abc' } }]);
  });

  it('says a wrong code and stays on the step', async () => {
    serve((_, method) => (method === 'GET' ? json(200, { schema_version: 1, enabled: true, recovery_codes_left: 3 }) : json(403, { error: { code: 'wrong_code' } })));
    render(MfaCard);
    await waitFor(() => expect(screen.getByText(fmt('mfaOn', { count: 3 }))).toBeTruthy());
    await press(t.mfaDisable);
    await type(t.currentPasswordLabel, 'x');
    await type(t.mfaAnyCodeLabel, '000000');
    await press(t.mfaDisable);
    await waitFor(() => expect(screen.getByText(t.errorCode)).toBeTruthy());
    expect((screen.getByLabelText(t.currentPasswordLabel) as HTMLInputElement).value).toBe('');
  });
});

describe('the second sign-in step', () => {
  it('asks for the code and signs in only after it', async () => {
    serve((path) => (path === '/api/v1/session' ? json(200, { schema_version: 1, state: 'mfa_required' }) : json(200, signedIn)));
    const done = vi.fn();
    render(Login, { onAuthenticated: done });
    await type(t.usernameLabel, 'admin');
    await type(t.passwordLabel, 'Sentinel-Pw-3e9f1c7a');
    await press(t.loginSubmit);
    await waitFor(() => expect(screen.getByLabelText(t.mfaAnyCodeLabel)).toBeTruthy());
    expect(done).not.toHaveBeenCalled();
    await type(t.mfaAnyCodeLabel, '123456');
    expect((screen.getByLabelText(t.mfaTrust) as HTMLInputElement).checked).toBe(false);
    await fireEvent.click(screen.getByLabelText(t.mfaTrust));
    await press(t.loginSubmit);
    await waitFor(() => expect(done).toHaveBeenCalledOnce());
    expect(sent[1]).toEqual({ path: '/api/v1/session/mfa', body: { code: '123456', trust: true } });
  });

  it('goes back to the password when the first step has expired', async () => {
    serve((path) => (path === '/api/v1/session' ? json(200, { schema_version: 1, state: 'mfa_required' }) : json(401, { error: { code: 'mfa_expired' } })));
    render(Login, { onAuthenticated: vi.fn() });
    await type(t.usernameLabel, 'admin');
    await type(t.passwordLabel, 'Sentinel-Pw-3e9f1c7a');
    await press(t.loginSubmit);
    await waitFor(() => screen.getByLabelText(t.mfaAnyCodeLabel));
    await type(t.mfaAnyCodeLabel, '123456');
    await press(t.loginSubmit);
    await waitFor(() => expect(screen.getByText(t.errorCodeExpired)).toBeTruthy());
    expect(screen.getByLabelText(t.passwordLabel)).toBeTruthy();
  });
});
