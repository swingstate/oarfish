// Development scenario mode of the page Überwachung (docs/DEVELOPMENT.md):
// only in the development server and only with ?mock=monitor-ok,
// ?mock=monitor-finding, ?mock=monitor-absent, ?mock=monitor-failed,
// ?mock=monitor-never or ?mock=monitor-off-job. A fake fetch layer answers the
// session route, the registry and the routes of the page from synthetic data.
// Every other request to the service gets a not-found answer instead of passing
// through: while the registry is still loading, the address of this page
// briefly mounts the first core page, and a 401 from a real service would end
// the mocked session (session.ts answers only a 401 with session loss). Nothing
// reaches a real service. The event stream is a silent stand-in for the same
// reason. Not in the production build (vite.config.ts checks that).
import { monitorHistory, monitorOverview, monitorStorage, monitorScenario, monitorScenarioNames } from '../lib/monitor.fixtures';

/** A unique string: the production build is checked for it. */
export const devMockMarker = 'oarfish-dev-mock';

const session = { schema_version: 1, state: 'authenticated', username: 'admin-test', csrf_token: 'mock-csrf', idle_timeout_seconds: 3600, admin: { open: true, remaining_seconds: 600 } };

/** A stand-in for EventSource on /api/v1/events: opens and stays silent. */
class SilentEventSource {
  static readonly CLOSED = 2;
  readonly CLOSED = 2;
  readyState = 0;
  onopen: ((ev: Event) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  constructor(_url: string) {
    setTimeout(() => {
      if (this.readyState === 2) return;
      this.readyState = 1;
      this.onopen?.(new Event('open'));
    }, 0);
  }
  addEventListener(): void {}
  removeEventListener(): void {}
  close(): void {
    this.readyState = 2;
  }
}

export function installMonitorMock(name: string): boolean {
  if (!monitorScenarioNames().includes(name)) return false;
  const real = window.fetch.bind(window);
  // A run of "Jetzt prüfen" answers success and moves the state of the job to ok.
  const data = monitorScenario(name)!;
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(typeof input === 'string' ? input : input instanceof URL ? input.href : input.url, location.href);
    if (url.origin === location.origin) {
      if (url.pathname === '/api/v1/session') return new Response(JSON.stringify(session));
      if (url.pathname === '/api/v1/plugins') return new Response(JSON.stringify(monitorOverview()));
      if (url.pathname === '/api/v1/monitor' && (!init?.method || init.method === 'GET')) {
        return new Response(JSON.stringify(data));
      }
      if (url.pathname === '/api/v1/monitor/history') return new Response(JSON.stringify(monitorHistory(name)));
      if (url.pathname === '/api/v1/monitor/check' && init?.method === 'POST') {
        const body = typeof init.body === 'string' ? (JSON.parse(init.body) as { job?: string }) : {};
        const job = data.jobs.find((j) => j.id === body.job);
        if (!job) return new Response(JSON.stringify({ error: { code: 'invalid_request' } }), { status: 400 });
        if (!job.on) return new Response(JSON.stringify({ error: { code: 'job_off' } }), { status: 409 });
        for (const check of job.checks) if (check.state !== 'absent') check.state = 'ok';
        job.last_run = new Date().toISOString();
        await new Promise((done) => setTimeout(done, 120));
        return new Response(JSON.stringify({ schema_version: 1, code: 'success' }));
      }
      if (url.pathname === '/api/v1/monitor/settings' && init?.method === 'POST') {
        const body = typeof init.body === 'string' ? (JSON.parse(init.body) as { jobs?: { id: string; on: boolean; every_min: number }[]; history?: boolean; limits?: typeof data.limits; place?: typeof data.place }) : {};
        if (body.history !== undefined) data.history = body.history;
        if (body.limits !== undefined) data.limits = body.limits;
        if (body.place !== undefined) data.place = body.place;
        for (const setting of body.jobs ?? []) {
          const job = data.jobs.find((j) => j.id === setting.id);
          if (job) {
            job.on = setting.on;
            job.every_min = setting.every_min;
          }
        }
        return new Response(JSON.stringify(data));
      }
      const storage = monitorStorage(name, url.pathname);
      if (storage) return storage;
      // Any other request to the service: not found, never a pass-through (see
      // the header comment). Non-api requests (assets) go on unchanged.
      if (url.pathname.startsWith('/api/')) {
        return new Response(JSON.stringify({ error: { code: 'not_found' } }), { status: 404 });
      }
    }
    return real(input, init);
  };
  window.EventSource = SilentEventSource as unknown as typeof EventSource;
  console.info(`[${devMockMarker}] monitor scenario "${name}"`);
  return true;
}
