// Development scenario mode of the page Dateien (docs/DEVELOPMENT.md): only in
// the development server and only with ?mock=files, ?mock=files-admin (administration
// mode open), ?mock=files-shares (two shares) or ?mock=files-error. A fake
// fetch layer answers the session route and the routes of files from
// synthetic data; every other request passes through. A download saves nothing.
// Not in the production build (vite.config.ts checks that).
import { arrayUse, mirrored, overview } from '../lib/drives.fixtures';
import { demoShares, filesReply, filesResponse } from '../lib/files.fixtures';
import { piMetrics } from '../lib/metrics.fixtures';

/** A unique string: the production build is checked for it. */
export const devMockMarker = 'oarfish-dev-mock';

const session = (admin: boolean) => ({ schema_version: 1, state: 'authenticated', username: 'admin-test', csrf_token: 'mock-csrf', idle_timeout_seconds: 3600, admin: { open: admin, remaining_seconds: admin ? 600 : 0 } });

export function installFilesMock(name: string): boolean {
  if (!['files', 'files-admin', 'files-shares', 'files-error'].includes(name)) return false;
  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, location.href);
    if (url.origin === location.origin) {
      if (url.pathname === '/api/v1/session') return new Response(JSON.stringify(session(name === 'files-admin' || name === 'files-shares')));
      if (url.pathname === '/api/v1/shares') return new Response(JSON.stringify({ schema_version: 1, shares: name === 'files-shares' ? demoShares : [] }));
      if (url.pathname === '/api/v1/metrics') return new Response(JSON.stringify({ ...piMetrics, storage: [...piMetrics.storage, arrayUse] }));
      if (url.pathname === '/api/v1/storage') return new Response(JSON.stringify(overview(mirrored)));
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
