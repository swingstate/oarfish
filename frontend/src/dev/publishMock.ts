// Development scenario mode for the page "Veröffentlichen" (PUB2, docs/DEVELOPMENT.md).
//
// Only in the development server (import.meta.env.DEV) and only when the address
// has ?mock=publish-<name>: a fake fetch layer answers the session route as the
// synthetic user admin-test, the plugins overview with the publish plugin, the
// publish routes and the containers list from the fixtures, so every state of
// the page can be seen without a device. Every other request passes through
// unchanged. The production build does not contain this file: main.ts imports it
// in a branch that Vite removes, and the build fails if the marker below appears
// in the output (vite.config.ts). Synthetic data only.
import { publishContainers, publishOverview, publishProvisioning, publishScenarios, setupAnswer } from '../lib/publish.fixtures';
import type { PublishAnswer, PublishState, PublishWork } from '../lib/publish';

/** A unique string: the production build is checked for it. */
export const devMockMarker = 'oarfish-dev-mock';

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
const apiError = (status: number, code: string) => json({ error: { code, message: 'mock', recovery: 'mock', correlation_id: 'mock' } }, status);

const session = {
  schema_version: 1,
  state: 'authenticated',
  username: 'admin-test',
  csrf_token: 'mock-csrf',
  idle_timeout_seconds: 3600,
  admin: { open: true, remaining_seconds: 900 },
};

/** The actions that answer accepted and run detached (V7). */
const followed = new Set(['setup', 'on', 'unlock', 'update', 'second', 'secondconfirm']);

export function scenarioNames(): string[] {
  return Object.keys(publishScenarios());
}

/** What a followed operation leaves behind when it ends, by scenario and action. */
function endOf(name: string, action: string, body: Record<string, unknown>): { result: string; state?: PublishState; provisioning?: string } {
  const second = body.second === true;
  if (name === 'publish-not-setup' && action === 'setup') {
    return { result: 'success', state: setupAnswer({ second }).state, provisioning: second ? publishProvisioning : undefined };
  }
  if (name === 'publish-provisioning') {
    if (action === 'secondconfirm') return { result: 'success', state: setupAnswer({ second: true }).state };
    if (action === 'setup' || (action === 'second' && second)) {
      return { result: 'success', state: setupAnswer({ second: true, pending: true }).state, provisioning: publishProvisioning };
    }
  }
  if (name === 'publish-lock' && action === 'unlock') return { result: 'publish_failed' };
  return { result: 'success' };
}

/**
 * Replaces window.fetch for the session, plugins, publish and containers routes.
 * False: not a scenario of this file, nothing replaced.
 */
export function installPublishMock(name: string): boolean {
  const first = publishScenarios()[name];
  if (!first) return false;
  // The answer the GET route gives now; the work and the one-time URI are
  // served beside it, as the service does.
  const answer: PublishAnswer = JSON.parse(JSON.stringify(first)) as PublishAnswer;
  let work: PublishWork | null = answer.work ?? null;
  delete answer.work;
  let once: string | null = answer.provisioning ?? null;
  delete answer.provisioning;
  // A followed POST starts the work; after `afterPolls` GETs it ends with `end`.
  let end: { result: string; state?: PublishState; provisioning?: string } | null = null;
  let afterPolls = 2;
  let polls = 0;
  let operation = '';

  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const href = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    const url = new URL(href, location.href);
    const method = (init?.method ?? (input instanceof Request ? input.method : 'GET')).toUpperCase();
    let body: Record<string, unknown> = {};
    try {
      body = typeof init?.body === 'string' && init.body !== '' ? (JSON.parse(init.body) as Record<string, unknown>) : {};
    } catch {
      body = {};
    }
    if (url.origin === location.origin) {
      if (url.pathname === '/api/v1/session') return json(session);
      if (url.pathname === '/api/v1/plugins' && method === 'GET') return json(publishOverview());
      if (url.pathname === '/api/v1/plugins/containers' && method === 'GET') return json(publishContainers());
      if (url.pathname === '/api/v1/plugins/publish') {
        if (method === 'GET') {
          polls++;
          if (end && polls >= afterPolls) {
            work = { operation, action: work?.action ?? '', done: true, result: end.result };
            if (end.state) answer.state = end.state;
            if (end.provisioning) once = end.provisioning;
            end = null;
          }
          const out: PublishAnswer = { ...answer, schema_version: 1 };
          if (work) out.work = work;
          if (once) {
            out.provisioning = once;
            once = null; // the URI is served once, as the service does
          }
          return json(out);
        }
        if (method === 'POST') {
          const action = String(body.action ?? '');
          polls = 0;
          if (name === 'publish-refusal') return apiError(409, 'publish_app_not_up');
          if (name === 'publish-error') return apiError(409, 'publish_engine_missing');
          if (followed.has(action)) {
            operation = '0123456789abcdef';
            work = { operation, action, done: false };
            end = endOf(name, action, body);
            // The working scenario keeps its operation running.
            afterPolls = name === 'publish-working' ? Number.POSITIVE_INFINITY : 2;
            return json({ schema_version: 1, code: 'accepted', operation });
          }
          // A synchronous action succeeds and changes nothing in the scenario.
          return json({ schema_version: 1 });
        }
      }
    }
    return real(input, init);
  };
  console.info(`[${devMockMarker}] scenario "${name}"`);
  return true;
}
