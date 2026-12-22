// Development scenario mode of the page Dateien (docs/DEVELOPMENT.md): only in
// the development server and only with ?mock=files or ?mock=files-error. A fake
// fetch layer answers the session route and the routes of files from
// synthetic data; every other request passes through. A download saves nothing.
// Not in the production build (vite.config.ts checks that).
import { filesReply, filesResponse } from '../lib/files.fixtures';

/** A unique string: the production build is checked for it. */
export const devMockMarker = 'oarfish-dev-mock';

const session = { schema_version: 1, state: 'authenticated', username: 'admin-test', csrf_token: 'mock-csrf', idle_timeout_seconds: 3600, admin: { open: false, remaining_seconds: 0 } };

export function installFilesMock(name: string): boolean {
  if (name !== 'files' && name !== 'files-error') return false;
  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, location.href);
    if (url.origin === location.origin) {
      if (url.pathname === '/api/v1/session') return new Response(JSON.stringify(session));
      const body = typeof init?.body === 'string' ? (JSON.parse(init.body) as Record<string, unknown>) : {};
      const r = filesReply(url.pathname, body);
      if (r) {
        await new Promise((done) => setTimeout(done, 80));
        if (name === 'files-error' && url.pathname === '/api/v1/files/list') return filesResponse({ status: 409, body: { error: { code: 'busy' } } });
        return filesResponse(r);
      }
    }
    return real(input, init);
  };
  console.info(`[${devMockMarker}] files scenario "${name}"`);
  return true;
}
