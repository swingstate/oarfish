// Client and shared state of the plugin system (ADR 0015 P5, P6; G8.3;
// docs/PLUGIN_CONTRACT.md). The core shows what /api/v1/plugins answers; it
// never shows a plugin's raw error. Element data, values and cells are plain
// text: the page shows them as text nodes only. Keys of a plugin are looked
// up in that plugin's own locale texts, never in the core's. Nothing here
// throws, and nothing here runs a timer: a view is asked for only while a
// page shows it.
import { fmt, has, msg } from './i18n';
import { lang } from './lang.svelte';
import { handleUnauthorized, postJSON, type SendResult } from './session';

export interface Contribution {
  point: string;
  group?: string;
  page?: string;
  view?: string;
  object?: string;
  label_key?: string;
  action?: string;
  needs_admin?: boolean;
}

export interface PluginEntry {
  id: string;
  version?: string;
  name_key?: string;
  summary_key?: string;
  state: string;
  reason?: string;
  /** What does not fit, for an unavailable plugin. */
  reason_detail?: string;
  /** Software of the host the plugin works with; the core shows its own confirmation beside the section. */
  host_software?: string[];
  failures: number;
  contributions: Contribution[];
  texts?: Record<string, Record<string, string>>;
}

export interface PluginsOverview {
  schema_version: number;
  /** ok, disabled (the emergency switch), unreachable, unknown. */
  system: string;
  any_available: boolean;
  plugins: PluginEntry[];
}

export interface HostFactView {
  kind: string;
  ref: string;
  state: string;
  preflight: string;
}

export interface PluginDetail {
  schema_version: number;
  plugin: PluginEntry;
  publisher?: string;
  sandbox?: string;
  state_max_bytes?: number;
  platforms: { arch: string[]; os_adapters: string[]; boards: string[]; requires: string[] };
  keeps_packages: boolean;
  capabilities: { id: string; reason_key: string; granted: boolean }[];
  packages: string[];
  host_software: string[];
  host_touches: string[];
  effects: string[];
  host_facts: HostFactView[];
  host_read: string;
  diagnostic: { state: string; version: string } | null;
  diagnostic_provided: boolean;
}

/** One element of contract table C-4, in its wire form. */
export interface Elem {
  type: string;
  text_key?: string;
  params?: Record<string, string>;
  data?: string;
  tone?: string;
  label_key?: string;
  title_key?: string;
  description_key?: string;
  rows?: { label_key: string; value?: string; value_key?: string; note_key?: string; mono?: boolean }[];
  columns?: string[];
  table_rows?: { cells: { data?: string; key?: string; status?: Elem }[]; link?: Elem; actions?: Elem[] }[];
  cursor?: string;
  value?: number;
  value_text?: string;
  level?: string;
  children?: Elem[];
  action?: string;
  args?: Record<string, string>;
  confirm_key?: string;
  button?: Elem;
  submit_key?: string;
  fields?: FormFieldWire[];
  lines?: { kind: string; text_key: string; data: string }[];
  operation?: string;
  phase_key?: string;
  copy?: string;
  url?: string;
  page?: string;
  view?: string;
}

export interface FormFieldWire {
  name: string;
  kind: string;
  label_key: string;
  help_key?: string;
  value?: string;
  options?: { value: string; label_key: string }[];
  required?: boolean;
  max_length?: number;
  min?: number;
  max?: number;
  pattern_id?: string;
}

export interface ViewAnswer {
  schema_version: number;
  read_at: string;
  stale: boolean;
  elements: Elem[];
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

function isEntry(v: unknown): v is PluginEntry {
  return isObj(v) && typeof v.id === 'string' && typeof v.state === 'string' && typeof v.failures === 'number' && Array.isArray(v.contributions);
}

function isOverview(v: unknown): v is PluginsOverview {
  return isObj(v) && v.schema_version === 1 && typeof v.system === 'string' && typeof v.any_available === 'boolean' && Array.isArray(v.plugins) && v.plugins.every(isEntry);
}

function isDetail(v: unknown): v is PluginDetail {
  return (
    isObj(v) &&
    v.schema_version === 1 &&
    isEntry(v.plugin) &&
    Array.isArray(v.capabilities) &&
    Array.isArray(v.host_facts) &&
    Array.isArray(v.effects) &&
    Array.isArray(v.packages) &&
    isObj(v.platforms) &&
    typeof v.host_read === 'string'
  );
}

function isView(v: unknown): v is ViewAnswer {
  return isObj(v) && v.schema_version === 1 && typeof v.read_at === 'string' && typeof v.stale === 'boolean' && Array.isArray(v.elements) && v.elements.every((e) => isObj(e) && typeof e.type === 'string');
}

export async function getJSON(url: string, fetchFn: typeof fetch, timeoutMs: number): Promise<{ ok: true; body: unknown } | { ok: false; code: string; retryAfter: number | null }> {
  try {
    const res = await fetchFn(url, { cache: 'no-store', credentials: 'same-origin', signal: AbortSignal.timeout(timeoutMs) });
    if (await handleUnauthorized(res)) return { ok: false, code: 'unauthenticated', retryAfter: null };
    if (!res.ok) {
      let code = 'unknown';
      try {
        const b = (await res.json()) as unknown;
        if (isObj(b) && isObj(b.error) && typeof b.error.code === 'string') code = b.error.code;
      } catch {
        /* no body */
      }
      const ra = Number(res.headers.get('Retry-After'));
      return { ok: false, code, retryAfter: Number.isFinite(ra) && ra > 0 ? ra : null };
    }
    return { ok: true, body: (await res.json()) as unknown };
  } catch {
    return { ok: false, code: 'network', retryAfter: null };
  }
}

// ---- shared state -------------------------------------------------------

let overview = $state<PluginsOverview | null>(null);

/** The last answer of GET /api/v1/plugins, or null before the first. */
export function pluginsOverview(): PluginsOverview | null {
  return overview;
}

/**
 * Reads the list. fresh: the page "Erweiterungen" asks the broker's registry
 * (at most every 10 s on the service side); without it the service answers
 * from memory and starts nothing.
 */
export async function loadPlugins(fresh = false, fetchFn: typeof fetch = fetch): Promise<PluginsOverview | null> {
  const r = await getJSON('/api/v1/plugins' + (fresh ? '?fresh=1' : ''), fetchFn, 15000);
  if (r.ok && isOverview(r.body)) {
    overview = r.body;
    return r.body;
  }
  if (!r.ok && r.code === 'plugins_unavailable') overview = null;
  return null;
}

/** Forgets the list (logout). */
export function forgetPlugins(): void {
  overview = null;
  lastContainers.clear();
}

/**
 * The plugins whose parts are shown, by id: the active ones, those that wait
 * for the approval of new capabilities and run with the granted ones, and the
 * failed ones, whose parts show the error state with a link to the page
 * "Erweiterungen" (contract 6). None while the emergency switch is set: the
 * core starts no plugin then and shows no part of one (INSTALL.md).
 */
function shownPlugins(): PluginEntry[] {
  if (overview?.system === 'disabled') return [];
  return (overview?.plugins ?? []).filter((p) => p.state === 'active' || p.state === 'needs_approval' || p.state === 'failed').toSorted((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
}

/**
 * The page Apps: the containers plugin's page. It stays while a new capability
 * of an update waits for approval; the plugin then runs with the granted ones.
 */
export function appsPage(): { plugin: PluginEntry; c: Contribution } | undefined {
  if (overview?.system === 'disabled') return undefined;
  const plugin = overview?.plugins.find((p) => p.id === 'containers' && (p.state === 'active' || p.state === 'needs_approval'));
  const c = plugin?.contributions.find((x) => x.point === 'page' && x.view !== undefined);
  return plugin && c ? { plugin, c } : undefined;
}

/** The page "Sicherung", while the plugin Backup is switched on. */
export function backupPage(): { plugin: PluginEntry; c: Contribution } | undefined {
  const found = contributions('page', (c) => c.view !== undefined).find(({ plugin }) => plugin.id === 'backup');
  return found?.plugin.state === 'active' ? found : undefined;
}

/** The contributions of one point of the shown plugins, with their plugin, in plugin id order. */
export function contributions(point: string, match: (c: Contribution) => boolean = () => true): { plugin: PluginEntry; c: Contribution }[] {
  const out: { plugin: PluginEntry; c: Contribution }[] = [];
  for (const p of shownPlugins()) for (const c of p.contributions) if (c.point === point && match(c)) out.push({ plugin: p, c });
  return out;
}

// ---- texts --------------------------------------------------------------

/** A key of the plugin's own locale texts, with {name} filled from data; '' when missing. */
export function ptext(p: PluginEntry, key: string | undefined, params?: Record<string, string>): string {
  if (!key) return '';
  const texts = p.texts?.[lang()] ?? p.texts?.de ?? {};
  const s = Object.hasOwn(texts, key) ? texts[key] : '';
  return s.replace(/\{(\w+)\}/g, (whole, name: string) => (params && Object.hasOwn(params, name) ? params[name] : whole));
}

/** Who made the plugin, in the core's words; '' when not known. */
export function publisherText(d: PluginDetail | undefined): string {
  if (!d?.publisher) return '';
  return has('plgPublisher.' + d.publisher) ? msg('plgPublisher.' + d.publisher) : d.publisher;
}

/** The plugin's name in the chosen language, or its id. */
export function pluginName(p: PluginEntry): string {
  return ptext(p, p.name_key) || p.id;
}

/**
 * The label of an object action with the plugin's name (contract 2.6). A label
 * that already names the plugin is not followed by the name a second time.
 */
export function actionLabel(p: PluginEntry, c: Contribution): string {
  const label = ptext(p, c.label_key);
  const name = pluginName(p);
  return label.includes(name) ? label : fmt('plgActionOf', { label, name });
}

// ---- requests -----------------------------------------------------------

export type Fetched<T> = { ok: true; value: T } | { ok: false; code: string; retryAfter: number | null };

export async function fetchPluginDetail(id: string, fetchFn: typeof fetch = fetch): Promise<Fetched<PluginDetail>> {
  const r = await getJSON('/api/v1/plugins/detail?id=' + encodeURIComponent(id), fetchFn, 15000);
  if (!r.ok) return r;
  return isDetail(r.body) ? { ok: true, value: r.body } : { ok: false, code: 'shape', retryAfter: null };
}

export interface ViewQuery {
  id: string;
  point: string;
  view: string;
  page?: string;
  object?: string;
  ref?: string;
  cursor?: string;
}

/** The time budget of contract section 12: a page 5 s, other points 3 s, plus the way. */
export function budgetMs(point: string): number {
  return (point === 'page' ? 5 : 3) * 1000 + 2000;
}

export async function fetchView(q: ViewQuery, fetchFn: typeof fetch = fetch): Promise<Fetched<ViewAnswer>> {
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) if (v) params.set(k, v);
  const r = await getJSON('/api/v1/plugins/view?' + params.toString(), fetchFn, budgetMs(q.point));
  if (!r.ok) return r;
  return isView(r.body) ? { ok: true, value: r.body } : { ok: false, code: 'shape', retryAfter: null };
}

export interface ActionBody {
  id: string;
  point: string;
  name: string;
  object: string;
  ref: string;
  args: Record<string, string>;
}

export async function sendAction(body: ActionBody, fetchFn: typeof fetch = fetch): Promise<Fetched<ViewAnswer>> {
  const r: SendResult = await postJSON('/api/v1/plugins/action', body, fetchFn, 15000);
  if (!r.ok) return r;
  return isView(r.body) ? { ok: true, value: r.body } : { ok: false, code: 'shape', retryAfter: null };
}

export type ManageOp = 'install' | 'approve' | 'activate' | 'deactivate' | 'remove' | 'remove_keep' | 'retry';

/** What is left after Files was switched off: the shares that something still uses. */
export interface ManageResult {
  code: string;
  shares?: { known: boolean; connected: string[] };
}

export async function managePlugin(id: string, op: ManageOp, fetchFn: typeof fetch = fetch): Promise<Fetched<ManageResult>> {
  // Switching Files off disconnects its shares first, and a silent server takes its time.
  const r = await postJSON('/api/v1/plugins/manage', { id, op }, fetchFn, id === 'files' ? 190000 : 30000);
  if (!r.ok) return r;
  if (!isObj(r.body) || typeof r.body.code !== 'string') return { ok: false, code: 'shape', retryAfter: null };
  const s = r.body.shares;
  const shares = isObj(s) && typeof s.known === 'boolean' && Array.isArray(s.connected) ? { known: s.known, connected: s.connected.filter((x): x is string => typeof x === 'string') } : undefined;
  return { ok: true, value: { code: r.body.code, shares } };
}

/** What the host holds of a plugin's software (ADR 0015 P10 H3). */
export interface HostObject {
  ref: string;
  /** absent, foreign, in_use, managed, drifted or unknown. */
  state: string;
  version?: string;
  unit?: string;
  /** Memory limits of a container engine: on, off, restart. */
  memory?: string;
  confirmable: boolean;
  /** The id of the facts shown; the confirmation sends it back. */
  preflight: string;
  /** The package operations the core offers: install, remove. */
  actions: string[];
  /** The installation or removal that runs, if one does. */
  operation?: string;
}

// The two parts of a section ask for the object at the same moment: one
// request answers both.
const objectRequests = new Map<string, Promise<Fetched<HostObject>>>();

export function fetchHostObject(id: string, fetchFn: typeof fetch = fetch): Promise<Fetched<HostObject>> {
  let asked = objectRequests.get(id);
  if (!asked) {
    asked = readHostObject(id, fetchFn).finally(() => objectRequests.delete(id));
    objectRequests.set(id, asked);
  }
  return asked;
}

async function readHostObject(id: string, fetchFn: typeof fetch): Promise<Fetched<HostObject>> {
  const r = await getJSON('/api/v1/plugins/object?id=' + encodeURIComponent(id), fetchFn, 15000);
  if (!r.ok) return r;
  const b = isObj(r.body) ? r.body : null;
  const o = b?.object;
  if (!b || !isObj(o) || typeof o.state !== 'string' || typeof o.confirmable !== 'boolean' || typeof o.preflight !== 'string') {
    return { ok: false, code: 'shape', retryAfter: null };
  }
  const actions = Array.isArray(b.actions) ? b.actions.filter((x): x is string => typeof x === 'string' && ['install', 'remove', 'adopt', 'purge'].includes(x)) : [];
  const operation = typeof b.operation === 'string' ? b.operation : undefined;
  return { ok: true, value: { ...(o as unknown as HostObject), actions, operation } };
}

/** The confirmed use of an object Oarfish did not set up, or with adopt its takeover; it needs the administration mode. */
export async function useHostObject(id: string, preflight: string, adopt = false, fetchFn: typeof fetch = fetch): Promise<Fetched<string>> {
  const r = await postJSON('/api/v1/plugins/use', adopt ? { id, preflight, adopt } : { id, preflight }, fetchFn, 30000);
  if (!r.ok) return r;
  return isObj(r.body) && typeof r.body.code === 'string' ? { ok: true, value: r.body.code } : { ok: false, code: 'shape', retryAfter: null };
}

/** What an installation would add (ADR 0016 T2). */
export interface PackagePlan {
  id: string;
  distribution: string;
  packages: { name: string; version: string; upgrade: boolean }[];
  download_bytes: number;
  installed_kib: number;
  free_bytes: number;
}

/** The step or the end of a package operation. */
export interface PackageOperation {
  name: string;
  done: boolean;
  phase: string;
  step: number;
  steps: number;
  result?: string;
  plan?: PackagePlan;
}

/** Starts a plan, an installation or a removal; it needs the administration mode. The value names the operation. */
export async function startPackage(
  id: string,
  action: 'plan' | 'install' | 'remove' | 'purge' | 'memory',
  plan: string,
  preflight: string,
  fetchFn: typeof fetch = fetch,
): Promise<Fetched<string>> {
  const r = await postJSON('/api/v1/plugins/package', { id, action, plan, preflight }, fetchFn, 30000);
  if (!r.ok) return r;
  return isObj(r.body) && typeof r.body.operation === 'string' ? { ok: true, value: r.body.operation } : { ok: false, code: 'shape', retryAfter: null };
}

export async function fetchPackageOperation(id: string, operation: string, fetchFn: typeof fetch = fetch): Promise<Fetched<PackageOperation>> {
  const query = 'id=' + encodeURIComponent(id) + '&operation=' + encodeURIComponent(operation);
  const r = await getJSON('/api/v1/plugins/operation?' + query, fetchFn, 15000);
  if (!r.ok) return r;
  const o = isObj(r.body) ? r.body.operation : null;
  return isObj(o) && typeof o.name === 'string' && typeof o.done === 'boolean' && typeof o.step === 'number' && typeof o.steps === 'number'
    ? { ok: true, value: o as unknown as PackageOperation }
    : { ok: false, code: 'shape', retryAfter: null };
}

/** A container of an engine; name and image are untrusted text. */
export interface Container {
  id: string;
  name: string;
  image: string;
  state: string;
  /** Set for an app Oarfish set up. */
  template?: string;
  /** The name of an own container (ADR 0023 D). */
  own?: string;
  port?: number;
  /** What a running container uses. */
  memory_kib?: number;
  cpu_percent?: number;
  /** The app list has another version of this app. */
  update?: boolean;
  /** It runs the version the app list has. */
  current?: boolean;
  /** The version before the last update is kept. */
  previous?: boolean;
  /** Its settings can be changed (ADR 0019 A30). */
  settable?: boolean;
  /** A person allowed automatic updates; held: the listed version is not installed by itself. */
  auto?: boolean;
  held?: boolean;
  /** The second container of an app; its use counts to the app. */
  part_id?: string;
  part_ids?: string[];
}

/** The room a container of Podman takes: its image, and the folder of its data. */
export interface ContainerSize {
  id: string;
  app_kib: number;
  data_kib?: number;
  /** Where the app keeps its data. */
  folder?: string;
  /** The image alone, and the version it says it has. */
  image_kib?: number;
  version?: string;
  /** The kept version before the last update. */
  previous_kib?: number;
}

export interface EngineContainers {
  /** podman or docker. */
  engine: string;
  /** false for a Docker whose use is not confirmed. */
  usable: boolean;
  preflight?: string;
  rows: Container[];
  more: boolean;
  code?: string;
}

export interface AppLimits {
  log_mb: number;
  min_free_gb: number;
}

/** The last work on an app: while it runs, and after it failed. */
export interface AppWork {
  operation: string;
  step: 'deploy' | 'create' | 'update' | 'update_back' | 'update_forget' | 'remove_data' | 'settings_set';
  /** An app of the list, or the name of an own container. */
  app?: string;
  own?: string;
  /** Why it failed; not set while it runs. */
  result?: string;
}

/** This hardware and system in words, and the day each app was tested on them (ADR 0023 C). */
export interface VerifiedApps {
  hardware: string;
  system: string;
  apps: Record<string, string>;
}

export interface ContainerList {
  work?: AppWork;
  verified?: VerifiedApps;
  /** Limits of apps added from now on. */
  limits?: AppLimits;
  /** Apps may be added and removed. */
  deploy?: boolean;
  /** Own containers may be created, and sign-ins at registries kept. */
  create?: boolean;
  registries?: boolean;
  /** Where the data of new apps goes, "" the system card; null: not chosen. */
  place?: string | null;
  engines: EngineContainers[];
  /** The person may start and stop what is listed. */
  control: boolean;
  /** When the app list was last checked, and whether to check now (ADR 0023 A3). */
  list_checked_at?: string;
  list_check_due?: boolean;
  /** Automatic updates can be switched on. */
  auto?: boolean;
}

// The lists as last read, so that the page Apps shows its cards at once while it
// reads them again. In memory only; the logout forgets them.
const lastContainers = new Map<string, ContainerList>();

export const knownContainers = (id: string): ContainerList | null => lastContainers.get(id) ?? null;

export type ContainerStep = 'start' | 'stop' | 'restart';

export async function fetchContainers(id: string, fetchFn: typeof fetch = fetch): Promise<Fetched<ContainerList>> {
  const r = await getJSON('/api/v1/plugins/containers?id=' + encodeURIComponent(id), fetchFn, 60000);
  if (!r.ok) return r;
  const b = r.body;
  if (!isObj(b) || !Array.isArray(b.engines) || !b.engines.every((e) => isObj(e) && typeof e.engine === 'string' && Array.isArray(e.rows)) || typeof b.control !== 'boolean') return { ok: false, code: 'shape', retryAfter: null };
  const value = b as unknown as ContainerList;
  // A refused reading has no apps: it must not replace the last real one.
  if (!isBusy(value)) lastContainers.set(id, value);
  return { ok: true, value };
}

const isBusy = (list: ContainerList) => list.engines.some((e) => e.code === 'busy');
const openContainers = new Map<string, Promise<Fetched<ContainerList>>>();

/**
 * The list for the cards of the Dashboard. The system reads one list at a time
 * and answers "busy" to a second one, so the cards share one request, and a
 * busy answer (another tab, the page Apps) is asked again.
 */
export function dashboardContainers(id: string, waitMs = 1500, tries = 4): Promise<Fetched<ContainerList>> {
  let open = openContainers.get(id);
  if (!open) {
    open = (async () => {
      let r = await fetchContainers(id);
      for (let i = 1; i < tries && r.ok && isBusy(r.value); i++) {
        await new Promise((done) => setTimeout(done, waitMs));
        r = await fetchContainers(id);
      }
      return r;
    })().finally(() => openContainers.delete(id));
    openContainers.set(id, open);
  }
  return open;
}

/** One image Podman keeps (ADR 0019 A19). */
export interface ContainerImage {
  id: string;
  name?: string;
  version?: string;
  size_kib: number;
  /** The containers made from it. */
  used?: string[];
  /** The version before an app's last update. */
  kept?: boolean;
}

export async function fetchContainerImages(id: string, fetchFn: typeof fetch = fetch): Promise<Fetched<ContainerImage[]>> {
  const r = await getJSON('/api/v1/plugins/containers?id=' + encodeURIComponent(id) + '&view=images', fetchFn, 60000);
  if (!r.ok) return r;
  const b = r.body;
  return isObj(b) && Array.isArray(b.images) && b.images.every((i) => isObj(i) && typeof i.id === 'string' && typeof i.size_kib === 'number' && (i.used === undefined || Array.isArray(i.used)))
    ? { ok: true, value: b.images as unknown as ContainerImage[] }
    : { ok: false, code: 'shape', retryAfter: null };
}

/** Deletes an image nothing uses. */
export function removeContainerImage(id: string, image: string, fetchFn: typeof fetch = fetch): Promise<Fetched<true>> {
  return postContainers({ id, engine: 'podman', step: 'image_remove', image }, fetchFn);
}

/** Adds up the room the containers of Podman take; it can take some seconds. */
export async function fetchContainerSizes(id: string, fetchFn: typeof fetch = fetch): Promise<Fetched<ContainerSize[]>> {
  const r = await getJSON('/api/v1/plugins/containers?id=' + encodeURIComponent(id) + '&view=sizes', fetchFn, 60000);
  if (!r.ok) return r;
  const b = r.body;
  return isObj(b) && Array.isArray(b.sizes) && b.sizes.every((s) => isObj(s) && typeof s.id === 'string' && typeof s.app_kib === 'number' && (s.data_kib === undefined || typeof s.data_kib === 'number') && (s.previous_kib === undefined || typeof s.previous_kib === 'number') && (s.image_kib === undefined || typeof s.image_kib === 'number') && (s.version === undefined || typeof s.version === 'string') && (s.folder === undefined || typeof s.folder === 'string'))
    ? { ok: true, value: b.sizes as unknown as ContainerSize[] }
    : { ok: false, code: 'shape', retryAfter: null };
}

async function postContainers(body: Record<string, string | number>, fetchFn: typeof fetch): Promise<Fetched<true>> {
  const r = await postJSON('/api/v1/plugins/containers', body, fetchFn, 60000);
  return r.ok ? { ok: true, value: true } : r;
}

/** Starts, stops or restarts a container; it needs the administration mode. */
export function sendContainerStep(id: string, engine: string, container: string, step: ContainerStep, fetchFn: typeof fetch = fetch): Promise<Fetched<true>> {
  return postContainers({ id, engine, container, step }, fetchFn);
}

/** Removes an app Oarfish set up; it needs the administration mode. */
export function removeApp(id: string, container: string, fetchFn: typeof fetch = fetch): Promise<Fetched<true>> {
  return postContainers({ id, engine: 'podman', container, step: 'remove' }, fetchFn);
}

/** Chooses where the data of new apps goes; it needs the administration mode. */
export function chooseAppPlace(id: string, place: string, fetchFn: typeof fetch = fetch): Promise<Fetched<true>> {
  return postContainers({ id, engine: 'podman', step: 'place', place }, fetchFn);
}

/** Sets the limits of apps added from now on; it needs the administration mode. */
export function setAppLimits(id: string, limits: AppLimits, fetchFn: typeof fetch = fetch): Promise<Fetched<true>> {
  return postContainers({ id, engine: 'podman', step: 'limits', ...limits }, fetchFn);
}

/** What a new app takes beside its port: the first account, or a radio stick. */
export interface NewAppChoices {
  email?: string;
  password?: string;
  user?: string;
  stick?: string;
}

/** A USB serial stick that is plugged in (ADR 0019 A26). */
export interface Stick {
  id: string;
  name: string;
}

/** The radio sticks of the hardware. */
export async function fetchSticks(id: string, fetchFn: typeof fetch = fetch): Promise<Fetched<Stick[]>> {
  const r = await getJSON('/api/v1/plugins/containers?id=' + encodeURIComponent(id) + '&view=sticks', fetchFn, 15000);
  if (!r.ok) return r;
  const b = r.body;
  return isObj(b) && Array.isArray(b.sticks) && b.sticks.every((s) => isObj(s) && typeof s.id === 'string' && typeof s.name === 'string')
    ? { ok: true, value: b.sticks as unknown as Stick[] }
    : { ok: false, code: 'shape', retryAfter: null };
}

/** Adds an app from a template; the value names the operation that runs. */
export async function deployApp(
  id: string,
  template: string,
  port: number,
  account?: NewAppChoices,
  fetchFn: typeof fetch = fetch,
): Promise<Fetched<string>> {
  const r = await postJSON('/api/v1/plugins/containers', { id, engine: 'podman', step: 'deploy', template, port, ...account }, fetchFn, 60000);
  if (!r.ok) return r;
  return isObj(r.body) && typeof r.body.operation === 'string' ? { ok: true, value: r.body.operation } : { ok: false, code: 'shape', retryAfter: null };
}

/** An update, the way back to the version before it, deleting that version, and removing an app with its data. */
export type UpdateStep = 'update' | 'update_back' | 'update_forget' | 'remove_data';

/** Updates an app to the version of the app list, or takes a step on the version before; answers the operation to follow. */
export async function updateApp(id: string, container: string, step: UpdateStep = 'update', fetchFn: typeof fetch = fetch): Promise<Fetched<string>> {
  const r = await postJSON('/api/v1/plugins/containers', { id, engine: 'podman', step, container }, fetchFn, 60000);
  if (!r.ok) return r;
  return isObj(r.body) && typeof r.body.operation === 'string' ? { ok: true, value: r.body.operation } : { ok: false, code: 'shape', retryAfter: null };
}

/** Allows or stops automatic updates of one app. */
export function setAutoUpdate(id: string, container: string, on: boolean, fetchFn: typeof fetch = fetch): Promise<Fetched<true>> {
  return postContainers({ id, engine: 'podman', step: on ? 'auto_on' : 'auto_off', container }, fetchFn);
}

/** One variable of a person; `keep` leaves a value that was never shown. */
export interface SettingVar {
  name: string;
  value?: string;
  keep?: boolean;
}

/** What a person may change of an app (ADR 0019 A30). */
export interface AppSettingsChange {
  port: number;
  /** How many times the limit of the app list. */
  memory: number;
  log_mb: number;
  env: SettingVar[];
  /** The address of an app that is set up for one. */
  host?: string;
  /** Existing folders of the person; without them they stay as they are. */
  folders?: GivenFolder[];
}

/** An existing folder of a drive that an app gets beside its own. */
export interface GivenFolder {
  inside: string;
  drive: string;
  path: string;
  write?: boolean;
}

/** The settings of an app as they are now. The value of a secret is not sent. */
export interface AppSettingsView {
  port: number;
  memory: number;
  memory_mb: number;
  hardware_mb: number;
  log_mb: number;
  env: { name: string; value?: string; secret?: boolean }[];
  /** Names Oarfish sets itself. */
  locked: string[];
  host?: string;
  /** Null or absent: the system does not know folders of the person yet. */
  folders?: GivenFolder[] | null;
}

/** Reads the settings of an app; it needs the administration mode. */
export async function fetchAppSettings(id: string, container: string, fetchFn: typeof fetch = fetch): Promise<Fetched<AppSettingsView>> {
  const r = await postJSON('/api/v1/plugins/containers', { id, engine: 'podman', container, step: 'settings' }, fetchFn, 60000);
  if (!r.ok) return r;
  const s = isObj(r.body) ? r.body.settings : null;
  return isObj(s) && typeof s.port === 'number' && typeof s.memory === 'number' && typeof s.memory_mb === 'number' && typeof s.hardware_mb === 'number' && typeof s.log_mb === 'number' && Array.isArray(s.env) && Array.isArray(s.locked)
    ? { ok: true, value: s as unknown as AppSettingsView }
    : { ok: false, code: 'shape', retryAfter: null };
}

/** Changes the settings of an app; answers the operation to follow. */
export async function saveAppSettings(id: string, container: string, settings: AppSettingsChange, fetchFn: typeof fetch = fetch): Promise<Fetched<string>> {
  const r = await postJSON('/api/v1/plugins/containers', { id, engine: 'podman', step: 'settings_set', container, ...settings }, fetchFn, 60000);
  if (!r.ok) return r;
  return isObj(r.body) && typeof r.body.operation === 'string' ? { ok: true, value: r.body.operation } : { ok: false, code: 'shape', retryAfter: null };
}

/** What one container is set up with (ADR 0019 A21). Texts are the engine's. */
export interface ContainerDetails {
  health?: string;
  restart?: string;
  restarts?: number;
  exit_code?: number;
  started?: string;
  network?: string;
  networks?: string[];
  ports?: { port: number; proto: string; host?: number }[];
  /** source: the folder of the hardware behind it, for a folder that is mounted. */
  mounts?: { kind: string; path: string; source?: string; write: boolean }[];
  memory_limit_kib?: number;
  memory_kib?: number;
  cpu_percent?: number;
}

/** The end of what a container wrote, masked by the root side. */
export interface ContainerLog {
  lines: string[];
  cut?: boolean;
  masked?: boolean;
}

/** Reads the settings of a container; it needs the administration mode. */
export async function fetchContainerDetails(id: string, engine: string, container: string, fetchFn: typeof fetch = fetch): Promise<Fetched<ContainerDetails>> {
  const r = await postJSON('/api/v1/plugins/containers', { id, engine, container, step: 'details' }, fetchFn, 60000);
  if (!r.ok) return r;
  const d = isObj(r.body) ? r.body.details : null;
  return isObj(d) && [d.ports, d.mounts, d.networks].every((a) => a === undefined || Array.isArray(a))
    ? { ok: true, value: d as unknown as ContainerDetails }
    : { ok: false, code: 'shape', retryAfter: null };
}

/** Reads the last lines of a container; it needs the administration mode. */
export async function fetchContainerLog(id: string, engine: string, container: string, lines: 100 | 500, fetchFn: typeof fetch = fetch): Promise<Fetched<ContainerLog>> {
  const r = await postJSON('/api/v1/plugins/containers', { id, engine, container, step: 'logs', lines }, fetchFn, 60000);
  if (!r.ok) return r;
  const l = isObj(r.body) ? r.body.log : null;
  return isObj(l) && Array.isArray(l.lines) && l.lines.every((x) => typeof x === 'string') ? { ok: true, value: l as unknown as ContainerLog } : { ok: false, code: 'shape', retryAfter: null };
}

/** Confirms the use of a Docker that was there before Oarfish. */
export function useDocker(id: string, preflight: string, fetchFn: typeof fetch = fetch): Promise<Fetched<true>> {
  return postContainers({ id, engine: 'docker', step: 'use', preflight }, fetchFn);
}

/** Sign-in and control of Tailscale (ADR 0016 T2, T3). */
export type ControlAction = 'login_start' | 'up' | 'down' | 'logout';

export interface ControlState {
  object_state: string;
  /** success when the daemon's state was read. */
  code?: string;
  state?: string;
  /** The daemon runs and has an address. */
  connected: boolean;
  /** The address of an open sign-in, for the signed-in person only. */
  login_url?: string;
  actions: ControlAction[];
}

const controlActions: readonly string[] = ['login_start', 'up', 'down', 'logout'];
// The one form of a sign-in address; the root side and the service check it too.
const loginAddress = /^https:\/\/login\.tailscale\.com\/a\/[A-Za-z0-9]{12,32}$/;

export async function fetchControl(id: string, fetchFn: typeof fetch = fetch): Promise<Fetched<ControlState>> {
  const r = await getJSON('/api/v1/plugins/control?id=' + encodeURIComponent(id), fetchFn, 15000);
  if (!r.ok) return r;
  const b = isObj(r.body) ? r.body : null;
  if (!b || typeof b.object_state !== 'string' || !Array.isArray(b.actions)) return { ok: false, code: 'shape', retryAfter: null };
  return {
    ok: true,
    value: {
      object_state: b.object_state,
      code: typeof b.code === 'string' ? b.code : undefined,
      state: typeof b.state === 'string' ? b.state : undefined,
      connected: b.connected === true,
      login_url: typeof b.login_url === 'string' && loginAddress.test(b.login_url) ? b.login_url : undefined,
      actions: b.actions.filter((x): x is ControlAction => typeof x === 'string' && controlActions.includes(x)),
    },
  };
}

/** Signs in or out, connects or disconnects; it needs the administration mode. */
export async function sendControl(id: string, action: ControlAction, fetchFn: typeof fetch = fetch): Promise<Fetched<string>> {
  const r = await postJSON('/api/v1/plugins/control', { id, action }, fetchFn, 30000);
  if (!r.ok) return r;
  return isObj(r.body) && typeof r.body.code === 'string' ? { ok: true, value: r.body.code } : { ok: false, code: 'shape', retryAfter: null };
}

/** Same-origin address of a link_internal: a core page id, or a view of the same plugin. */
export function internalHref(pluginId: string, e: Elem, corePath: (page: string) => string | null): string | null {
  if (e.view) return `#/x/${pluginId}/${e.view}`;
  if (e.page) return corePath(e.page);
  return null;
}

/** The plugin page address #/x/<id>/<view>, or null. */
export function parsePluginHash(hash: string): { id: string; view: string } | null {
  const m = /^#\/x\/([a-z][a-z0-9]{1,23})\/([a-z][a-z0-9_]{0,31})$/.exec(hash);
  return m ? { id: m[1], view: m[2] } : null;
}

/** The core pages a link_internal may name (contract.CorePages), with their address. */
const corePaths: Record<string, string> = {
  dashboard: '#/',
  device: '#/hardware',
  storage: '#/storage',
  network: '#/network',
  activity: '#/activity',
  update: '#/settings/update',
  settings: '#/settings',
  plugins: '#/plugins',
};

export function corePath(page: string): string | null {
  return Object.hasOwn(corePaths, page) ? corePaths[page] : null;
}

/** The patterns a form field may name (contract.Patterns); the service checks again. */
export const fieldPatterns: Record<string, RegExp> = {
  simple_name: /^[a-z][a-z0-9_-]{0,63}$/,
  digits: /^[0-9]{1,18}$/,
};

/** The problem of one form value, as a core text key with its parameters, or null. */
export function fieldProblem(f: FormFieldWire, v: string): { key: string; params?: Record<string, string | number> } | null {
  if (f.kind === 'toggle') return null;
  if (v === '') return f.required ? { key: 'plgFieldRequired' } : null;
  if (f.max_length && [...v].length > f.max_length) return { key: 'plgFieldTooLong', params: { n: f.max_length } };
  if (f.kind === 'number') {
    if (!/^-?[0-9]{1,16}$/.test(v)) return { key: 'plgFieldNumber' };
    const n = Number(v);
    if ((f.min !== undefined && n < f.min) || (f.max !== undefined && n > f.max)) {
      return { key: 'plgFieldRange', params: { min: String(f.min ?? ''), max: String(f.max ?? '') } };
    }
  }
  if (f.kind === 'select' && !(f.options ?? []).some((o) => o.value === v)) return { key: 'plgFieldRequired' };
  const re = f.pattern_id ? fieldPatterns[f.pattern_id] : undefined;
  if (re && !re.test(v)) return { key: 'plgFieldPattern' };
  return null;
}

/** The core text of an error code of the plugin routes. */
export function pluginErrorKey(code: string): 'plgErrAdmin' | 'plgErrInactive' | 'plgErrUnavailable' | 'plgErrNetwork' | 'plgErrBusy' | 'plgErrRate' | 'plgErrUnknown' {
  switch (code) {
    case 'admin_required':
      return 'plgErrAdmin';
    case 'plugins_unavailable':
    case 'unavailable':
    case 'plugins_disabled':
      return 'plgErrUnavailable';
    case 'plugin_inactive':
      return 'plgErrInactive';
    case 'network':
      return 'plgErrNetwork';
    case 'plugins_busy':
      return 'plgErrBusy';
    case 'rate_limited':
      return 'plgErrRate';
    default:
      return 'plgErrUnknown';
  }
}
