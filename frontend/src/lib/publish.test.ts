import { afterEach, describe, expect, it, vi } from 'vitest';
import { classOfApp, fetchPublish, provisioningSecret, publishClassOf, publishErrorText, sendPublish } from './publish';
import { publishClasses, publishProvisioning, setupAnswer } from './publish.fixtures';

// The client of the publish routes (lib/publish.ts): the class rule of V5, the
// bodies of the actions and the answers of the two routes.

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('publishClassOf', () => {
  it('answers the class of the table, an own container is forced, the rest is never', () => {
    expect(publishClassOf('jellyfin', publishClasses)).toBe('own');
    expect(publishClassOf('vaultwarden', publishClasses)).toBe('own-open');
    expect(publishClassOf('excalidraw', publishClasses)).toBe('forced');
    expect(publishClassOf('adguard', publishClasses)).toBe('never');
    // An own container (ADR 0023 D) is forced, as the broker classes it.
    expect(publishClassOf('oarfish-own-web', publishClasses)).toBe('forced');
    // An app id not in the table is never offered.
    expect(publishClassOf('unknown-app', publishClasses)).toBe('never');
    expect(publishClassOf('jellyfin', undefined)).toBe('never');
  });

  it('takes the class of a published app from its own field, else from the rule', () => {
    const a = { app: 'jellyfin', sub: 'fotos', login: 'extra', class: 'own', up: true };
    expect(classOfApp(a, publishClasses)).toBe('own');
    expect(classOfApp({ ...a, class: '' }, publishClasses)).toBe('own');
    expect(classOfApp({ ...a, app: 'oarfish-own-web', class: '' }, publishClasses)).toBe('forced');
  });
});

describe('sendPublish', () => {
  const stub = (answer: unknown, status = 200) => {
    const sent: unknown[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (_url: string, init?: RequestInit) => {
        sent.push(JSON.parse(String(init?.body)));
        return new Response(JSON.stringify(answer), { status });
      }),
    );
    return sent;
  };

  it('sends only the members the action takes', async () => {
    const sent = stub({ schema_version: 1 });
    await sendPublish('setup', { base: 'home.example.org', user: 'lesia', password: 'a-long-password', second: true, app: 'x' });
    await sendPublish('add', { app: 'jellyfin', sub: 'fotos', login: 'extra', base: 'x' });
    await sendPublish('change', { app: 'jellyfin', login: 'app', sub: 'x' });
    await sendPublish('remove', { app: 'jellyfin', login: 'x' });
    await sendPublish('off');
    await sendPublish('second', { password: 'a-long-password', second: false, code: 'x' });
    await sendPublish('secondconfirm', { password: 'a-long-password', code: '123456', second: true });
    expect(sent).toEqual([
      { id: 'publish', action: 'setup', base: 'home.example.org', user: 'lesia', password: 'a-long-password', second: true },
      { id: 'publish', action: 'add', app: 'jellyfin', sub: 'fotos', login: 'extra' },
      { id: 'publish', action: 'change', app: 'jellyfin', login: 'app' },
      { id: 'publish', action: 'remove', app: 'jellyfin' },
      { id: 'publish', action: 'off' },
      { id: 'publish', action: 'second', password: 'a-long-password', second: false },
      { id: 'publish', action: 'secondconfirm', password: 'a-long-password', code: '123456' },
    ]);
  });

  it('answers accepted with the operation of a followed action', async () => {
    stub({ schema_version: 1, code: 'accepted', operation: '0123456789abcdef' });
    expect(await sendPublish('setup', {})).toEqual({ ok: true, accepted: true, operation: '0123456789abcdef' });
  });

  it('answers a synchronous success without an operation', async () => {
    stub({ schema_version: 1 });
    expect(await sendPublish('add', {})).toEqual({ ok: true, accepted: false, operation: '' });
  });

  it('answers the refusal code of a 409', async () => {
    stub({ error: { code: 'publish_app_not_up', message: 'x', recovery: 'y' } }, 409);
    expect(await sendPublish('add', {})).toEqual({ ok: false, code: 'publish_app_not_up' });
  });

  it('answers network when the fetch fails', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => Promise.reject(new TypeError('no answer'))));
    expect(await sendPublish('off')).toEqual({ ok: false, code: 'network' });
  });
});

describe('fetchPublish', () => {
  it('reads a valid answer', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(setupAnswer()))));
    const r = await fetchPublish();
    expect(r.ok).toBe(true);
    if (r.ok) expect(r.value.state?.base).toBe('home.example.org');
  });

  it('reads plainly by default and with the explicit ask only when asked', async () => {
    const urls: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        urls.push(String(url));
        return new Response(JSON.stringify(setupAnswer()));
      }),
    );
    await fetchPublish();
    await fetchPublish(fetch, true);
    expect(urls).toEqual(['/api/v1/plugins/publish?id=publish', '/api/v1/plugins/publish?id=publish&provisioning=1']);
  });

  it('refuses an answer of the wrong shape', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ schema_version: 1, state: { setup: 'yes' } }))));
    expect(await fetchPublish()).toEqual({ ok: false, code: 'shape', retryAfter: null });
  });

  it('answers the code of a failed read', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: { code: 'plugins_disabled' } }), { status: 403 })));
    expect(await fetchPublish()).toEqual({ ok: false, code: 'plugins_disabled', retryAfter: null });
  });
});

describe('provisioningSecret', () => {
  it('answers the key alone from the one-time URI', () => {
    expect(provisioningSecret(publishProvisioning)).toBe('JBSWY3DPEHPK3PXP');
    expect(provisioningSecret('otpauth://totp/x?issuer=Example')).toBeNull();
    expect(provisioningSecret('')).toBeNull();
  });
});

describe('publishErrorText', () => {
  it('answers the plain text of a known code and names an unknown one', () => {
    expect(publishErrorText('publish_app_not_up')).toContain('läuft gerade nicht');
    expect(publishErrorText('publish_off')).toContain('abgeschaltet');
    // Fix 7: the code means there is nothing to confirm.
    expect(publishErrorText('publish_second_pending')).toContain('nichts zu bestätigen');
    // Fix 8: the colon is named.
    expect(publishErrorText('publish_password_weak')).toContain('Doppelpunkt');
    expect(publishErrorText('something_new')).toContain('(something_new)');
  });
});
