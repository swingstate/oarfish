// The client of the publishing routes (ADR 0030 V7, V8; PUB2): GET answers the
// state, the followed operation and the one-time provisioning URI, POST starts
// one operation. The service and the broker check every field again; the forms
// here only say early what will not be taken. Nothing here throws.
import { has, msg, t } from './i18n';
import { getJSON } from './plugins.svelte';
import { postJSON } from './session';

export interface PublishComponent {
  running: boolean;
  /** False while running: an update of the component is pending. */
  pinned: boolean;
}

export interface PublishApp {
  app: string;
  sub: string;
  /** "app" or "extra". */
  login: string;
  /** The class of V5, filled by the broker; "" when it did not fill it. */
  class: string;
  /** The worker sees the app's container on its port. */
  up: boolean;
}

export interface PublishState {
  setup: boolean;
  base?: string;
  user?: string;
  second: boolean;
  off: boolean;
  /** The second factor is on but not confirmed yet. */
  pending: boolean;
  proxy: PublishComponent;
  login: PublishComponent;
  apps: PublishApp[];
  /** The class table of V5; an app id not in it is class "never". */
  classes?: Record<string, string>;
}

export interface PublishWork {
  operation: string;
  action: string;
  done: boolean;
  /** Set when done: "success" or a refusal code. */
  result?: string;
}

export interface PublishAnswer {
  schema_version: number;
  state?: PublishState;
  /** Set when the state read failed; "state" is then absent. */
  code?: string;
  work?: PublishWork;
  /** The one-time URI, only on the explicit ask (provisioning=1); kept until confirmed, discarded or replaced. */
  provisioning?: string;
}

export type PublishAction = 'setup' | 'add' | 'change' | 'remove' | 'off' | 'on' | 'unlock' | 'update' | 'second' | 'secondconfirm';

/** The actions that answer accepted and are followed over the GET route. */
export const followedActions: ReadonlySet<PublishAction> = new Set<PublishAction>(['setup', 'on', 'unlock', 'update', 'second', 'secondconfirm']);

export interface PublishFields {
  base?: string;
  user?: string;
  password?: string;
  second?: boolean;
  app?: string;
  sub?: string;
  login?: string;
  code?: string;
}

export type PublishSent = { ok: true; accepted: boolean; operation: string } | { ok: false; code: string };

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

function isComponent(v: unknown): v is PublishComponent {
  return isObj(v) && typeof v.running === 'boolean' && typeof v.pinned === 'boolean';
}

function isApp(v: unknown): v is PublishApp {
  return (
    isObj(v) &&
    typeof v.app === 'string' &&
    typeof v.sub === 'string' &&
    (v.login === 'app' || v.login === 'extra') &&
    typeof v.up === 'boolean' &&
    (v.class === undefined || typeof v.class === 'string')
  );
}

function isState(v: unknown): v is PublishState {
  return (
    isObj(v) &&
    typeof v.setup === 'boolean' &&
    (v.base === undefined || typeof v.base === 'string') &&
    (v.user === undefined || typeof v.user === 'string') &&
    typeof v.second === 'boolean' &&
    typeof v.off === 'boolean' &&
    typeof v.pending === 'boolean' &&
    isComponent(v.proxy) &&
    isComponent(v.login) &&
    Array.isArray(v.apps) &&
    v.apps.every(isApp) &&
    (v.classes === undefined || (isObj(v.classes) && Object.values(v.classes).every((c) => typeof c === 'string')))
  );
}

function isWork(v: unknown): v is PublishWork {
  return isObj(v) && typeof v.operation === 'string' && typeof v.action === 'string' && typeof v.done === 'boolean' && (v.result === undefined || typeof v.result === 'string');
}

export function isPublishAnswer(v: unknown): v is PublishAnswer {
  return (
    isObj(v) &&
    v.schema_version === 1 &&
    (v.state === undefined || isState(v.state)) &&
    (v.code === undefined || typeof v.code === 'string') &&
    (v.work === undefined || isWork(v.work)) &&
    (v.provisioning === undefined || typeof v.provisioning === 'string')
  );
}

/**
 * GET /api/v1/plugins/publish?id=publish: the state and the work. The plain
 * read never carries the one-time provisioning URI (the dashboard card reads
 * this way). With askProvisioning the page asks explicitly (`provisioning=1`):
 * the service answers the URI only to the session that started the operation
 * and only while the administration mode is open, and keeps it until it is
 * confirmed, discarded or replaced.
 */
export async function fetchPublish(fetchFn: typeof fetch = fetch, askProvisioning = false): Promise<{ ok: true; value: PublishAnswer } | { ok: false; code: string; retryAfter: number | null }> {
  // The service bounds one state read by its own timeout of 30 s.
  const url = '/api/v1/plugins/publish?id=publish' + (askProvisioning ? '&provisioning=1' : '');
  const r = await getJSON(url, fetchFn, 35000);
  if (!r.ok) return r;
  if (!isPublishAnswer(r.body)) return { ok: false, code: 'shape', retryAfter: null };
  return { ok: true, value: r.body };
}

/** The key alone from a one-time URI (`otpauth://totp/...?secret=...`), for typing by hand. */
export function provisioningSecret(uri: string): string | null {
  const m = /[?&]secret=([^&]+)/.exec(uri);
  return m ? decodeURIComponent(m[1]) : null;
}

/**
 * POST /api/v1/plugins/publish: starts one operation. Only the members the
 * action takes go into the body; the server refuses any other (400). The
 * followed actions answer accepted with the operation id; the synchronous ones
 * answer an empty success or a refusal code.
 */
export async function sendPublish(action: PublishAction, fields: PublishFields = {}, fetchFn: typeof fetch = fetch): Promise<PublishSent> {
  const body: Record<string, unknown> = { id: 'publish', action };
  switch (action) {
    case 'setup':
      body.base = fields.base ?? '';
      body.user = fields.user ?? '';
      body.password = fields.password ?? '';
      body.second = fields.second === true;
      break;
    case 'add':
      body.app = fields.app ?? '';
      body.sub = fields.sub ?? '';
      body.login = fields.login ?? '';
      break;
    case 'change':
      body.app = fields.app ?? '';
      body.login = fields.login ?? '';
      break;
    case 'remove':
      body.app = fields.app ?? '';
      break;
    case 'second':
      body.password = fields.password ?? '';
      body.second = fields.second === true;
      break;
    case 'secondconfirm':
      body.password = fields.password ?? '';
      body.code = fields.code ?? '';
      break;
    default:
      // off, on, unlock, update: no member of their own.
      break;
  }
  // A synchronous operation runs inside the request, bounded by the service's
  // own timeout of 30 s; the client waits a little longer.
  const r = await postJSON('/api/v1/plugins/publish', body, fetchFn, 35000);
  if (!r.ok) return { ok: false, code: r.code };
  const b: unknown = r.body;
  if (isObj(b) && b.code === 'accepted' && typeof b.operation === 'string') return { ok: true, accepted: true, operation: b.operation };
  return { ok: true, accepted: false, operation: '' };
}

// The forms of what a person types (V6, V7), as the broker checks them.
export const publishBaseForm = /^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/;
export const publishSubForm = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;
export const publishUserForm = /^[A-Za-z0-9][A-Za-z0-9_.@-]{0,63}$/;
export const publishMinPassword = 12;

/** The prefix of an own container's name (ADR 0023 D); the broker classes it "forced". */
export const ownContainerPrefix = 'oarfish-own-';

export type PublishClass = 'own' | 'own-open' | 'forced' | 'never';

/**
 * The class of an app id (V5), as the broker decides it (publishClassOf): the
 * table the state carries, an own container is "forced", everything else is
 * "never" and is not offered.
 */
export function publishClassOf(app: string, classes: Record<string, string> | undefined): PublishClass {
  const c = classes?.[app];
  if (c === 'own' || c === 'own-open' || c === 'forced' || c === 'never') return c;
  return app.startsWith(ownContainerPrefix) ? 'forced' : 'never';
}

/** The class of a published app: its own field, or the rule above when empty. */
export function classOfApp(a: PublishApp, classes: Record<string, string> | undefined): PublishClass {
  return a.class === 'own' || a.class === 'own-open' || a.class === 'forced' ? a.class : publishClassOf(a.app, classes);
}

/** The plain text of a refusal code; an unknown code is named, so a gap shows. */
export function publishErrorText(code: string): string {
  const key = 'publishErr.' + code;
  return has(key) ? msg(key) : `${t.plgErrUnknown} (${code})`;
}
