// Development scenario mode of the page Konto (docs/DEVELOPMENT.md): only in the
// development server and only with ?mock=account (a linked user that can become
// root), ?mock=account-made (made by Oarfish) or ?mock=account-none (no link
// yet). A fake fetch layer answers the routes of the page from synthetic data;
// every other request passes through. Not in the production build
// (vite.config.ts checks that).

/** A unique string: the production build is checked for it. */
export const devMockMarker = 'oarfish-dev-mock';

const names = ['account', 'account-made', 'account-none'];
const now = Date.now();
const at = (minutes: number) => new Date(now - minutes * 60000).toISOString();

export function installAccountMock(name: string): boolean {
  if (!names.includes(name)) return false;
  const real = window.fetch.bind(window);
  let open = true;
  let linked = name === 'account-none' ? '' : name === 'account-made' ? 'ablage' : 'anna';
  let made = name === 'account-made';
  let folder = linked ? 'own' : '';
  let keys = [
    { kind: 'ssh-ed25519', fingerprint: 'SHA256:3vYk0pV4Qm8mCqv5n1b7u9XcT2sLrW6eHdJfZaGiKoE', comment: 'anna@laptop' },
    { kind: 'ssh-ed25519', fingerprint: 'SHA256:9sHb2LxTq0PzRk7WfUeN4yVcMa8JdGi5oXvBnE1CtYw', comment: 'anna@tablet', added: true },
  ];
  const account = () => ({
    schema_version: 1,
    username: 'admin-test',
    display_name: 'Anna',
    start_folder: folder,
    admin_minutes: 15,
    admin_choice: true,
    created_at: at(60 * 24 * 12),
    sessions: [
      { id: 'a', current: true, client: 'Safari · Mac', via: 'lan', created_at: at(50), last_seen_at: at(0) },
      { id: 'b', current: false, client: 'Safari · iPhone', via: 'tailnet', created_at: at(900), last_seen_at: at(320) },
    ],
    activity: [
      { time: at(3), action: 'ssh_key_added', result: 'success', count: 1 },
      { time: at(4), action: 'admin_opened', result: 'success', count: 1 },
      { time: at(9), action: 'account_user_linked', result: 'success', count: 1 },
      { time: at(50), action: 'login_succeeded', result: 'success', count: 1 },
    ],
  });
  const list = () => ({ schema_version: 1, name: linked, made, password: !made, keys, revision: '0'.repeat(32), ssh: { standard: true, password: false, limited: false, running: true } });
  const reply = (path: string, method: string, b: Record<string, string>): [number, unknown] | null => {
    const refused = (status: number, code: string): [number, unknown] => [status, { error: { code, message: '', recovery: '' } }];
    if (path === '/api/v1/session')
      return [200, { schema_version: 1, state: 'authenticated', username: 'admin-test', display_name: 'Anna', start_folder: folder, csrf_token: 'mock-csrf', idle_timeout_seconds: 3600, admin: { open, remaining_seconds: open ? 840 : 0 } }];
    if (path === '/api/v1/admin' && method === 'POST') {
      open = true;
      return [200, { schema_version: 1, open: true, remaining_seconds: 900 }];
    }
    if (path === '/api/v1/account' || path === '/api/v1/account/sessions') return [200, account()];
    if (path === '/api/v1/account/profile') {
      folder = b.start_folder ?? folder;
      return [200, account()];
    }
    if (path === '/api/v1/account/user') {
      if (method === 'GET') return [200, { schema_version: 1, reason: '', name: linked, made }];
      if (b.action === 'users') return [200, { schema_version: 1, users: ['anna', 'bert'] }];
      linked = b.action === 'unlink' ? '' : (b.name ?? '');
      made = b.action === 'create';
      if (made) keys = [];
      return [200, { schema_version: 1, name: linked, made }];
    }
    if (path === '/api/v1/account/mfa') return [200, { schema_version: 1, enabled: true, recovery_codes_left: 10 }];
    if (path === '/api/v1/files') return [200, { schema_version: 1, available: true }];
    if (path === '/api/v1/account/keys') {
      if (b.action === 'add') {
        if (!made && b.password === 'falsch') return refused(409, 'wrong_password');
        keys = [...keys, { kind: 'ssh-ed25519', fingerprint: 'SHA256:' + 'A'.repeat(43), comment: b.key?.split(' ')[2] ?? '', added: true }];
      }
      if (b.action === 'remove') keys = keys.filter((k) => k.fingerprint !== b.fingerprint);
      return [200, list()];
    }
    return null;
  };
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, location.href);
    const body = typeof init?.body === 'string' ? (JSON.parse(init.body) as Record<string, string>) : {};
    const r = url.origin === location.origin ? reply(url.pathname, init?.method ?? 'GET', body) : null;
    return r ? new Response(JSON.stringify(r[1]), { status: r[0], headers: { 'Content-Type': 'application/json' } }) : real(input, init);
  };
  console.info(`[${devMockMarker}] account scenario "${name}"`);
  return true;
}
