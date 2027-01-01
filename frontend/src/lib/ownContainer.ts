import { getJSON, type Fetched } from './plugins.svelte';
import { postJSON } from './session';

// Own containers and the sign-ins at registries (ADR 0023 D, E). The service
// and the root side check every field again; the rules here only say early what
// will not be taken.

export interface OwnPort {
  host: number | null;
  inside: number | null;
  proto: 'tcp' | 'udp';
}
export interface OwnFolder {
  inside: string;
  /** A folder that is on a drive already; else one of the container's own. */
  existing: boolean;
  drive: string;
  path: string;
  write: boolean;
}
export interface OwnSpec {
  image: string;
  name: string;
  ports: OwnPort[];
  folders: OwnFolder[];
  /** keep: a value that is there and was never shown; it stays. */
  env: { name: string; value: string; keep?: boolean }[];
  args: string[];
  memory_mb: number;
  boot: boolean;
  log_mb?: number;
  /** The description replaces the one of a container that is there. */
  change?: boolean;
}
export interface OwnPlan {
  id: string;
  registry: string;
  image: string;
  arch: string;
  digest?: string;
  folder?: string;
}
export interface RegistrySignIn {
  id: string;
  registry: string;
  user: string;
}

export const memoryChoices = [64, 128, 256, 512, 1024, 2048, 4096];
export const maxPorts = 8;
export const maxFolders = 4;
export const maxVariables = 32;
export const maxArguments = 16;

export const nameValid = (s: string): boolean => /^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$/.test(s);
export const insideValid = (s: string): boolean =>
  s.length <= 128 && /^(\/[A-Za-z0-9_.-]{1,64}){1,8}$/.test(s) && !/\/\.\.?(\/|$)/.test(s) && !/^\/(proc|sys|dev|run|var\/run)(\/|$)/.test(s);
const whole = (n: number | null, from: number): boolean => n !== null && Number.isInteger(n) && n >= from && n <= 65535;
export const portsValid = (ports: OwnPort[]): boolean =>
  ports.every((p) => whole(p.host, 1024) && p.host !== 8484 && whole(p.inside, 1)) && new Set(ports.map((p) => `${p.host}/${p.proto}`)).size === ports.length;
export const foldersValid = (folders: OwnFolder[]): boolean =>
  folders.every((f) => insideValid(f.inside) && (!f.existing || f.path !== '')) && new Set(folders.map((f) => f.inside)).size === folders.length;
export const variablesValid = (env: { name: string }[]): boolean =>
  env.every((v) => /^[A-Za-z_][A-Za-z0-9_]{0,127}$/.test(v.name)) && new Set(env.map((v) => v.name)).size === env.length;

/** A name from an image: ghcr.io/someone/My_App:2 becomes my-app. */
export function suggestName(image: string): string {
  const last = image.split('@')[0]!.split('/').pop()!.split(':')[0]!;
  return last.toLowerCase().replace(/[^a-z0-9]+/g, '-').slice(0, 32).replace(/^-+|-+$/g, '');
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);
const shape = { ok: false, code: 'shape', retryAfter: null } as const;
// The registry is asked meanwhile.
const long = 180000;

/** Checks the description and the image; nothing is downloaded. */
export async function planOwn(spec: OwnSpec, place: string, fetchFn: typeof fetch = fetch): Promise<Fetched<OwnPlan>> {
  const folders = spec.folders.map((f) => (!f.existing ? { inside: f.inside } : { inside: f.inside, drive: f.drive, path: f.path, write: f.write }));
  const r = await postJSON('/api/v1/apps/own/plan', { ...spec, folders, place, log_mb: spec.change ? spec.log_mb : 0, min_free_gb: 0 }, fetchFn, long);
  if (!r.ok) return r;
  const p = isObj(r.body) ? r.body.plan : null;
  return isObj(p) && ['id', 'registry', 'image', 'arch'].every((k) => typeof p[k] === 'string') ? { ok: true, value: p as unknown as OwnPlan } : shape;
}

/** The description of a container to change; the values of variables are not sent. */
export async function fetchOwnSettings(name: string, fetchFn: typeof fetch = fetch): Promise<Fetched<{ spec: OwnSpec; place: string }>> {
  const r = await postJSON('/api/v1/apps/own/settings', { name }, fetchFn, long);
  if (!r.ok) return r;
  const s = isObj(r.body) ? r.body.spec : null;
  if (!isObj(s) || typeof s.image !== 'string' || typeof s.name !== 'string' || typeof s.memory_mb !== 'number' || typeof s.log_mb !== 'number') return shape;
  const list = (v: unknown): Record<string, unknown>[] => (Array.isArray(v) ? v.filter(isObj) : []);
  const spec: OwnSpec = {
    image: s.image,
    name: s.name,
    ports: list(s.ports).map((p) => ({ host: Number(p.host), inside: Number(p.inside), proto: p.proto === 'udp' ? 'udp' : 'tcp' })),
    folders: list(s.folders).map((f) => ({ inside: String(f.inside), existing: !!f.drive, drive: String(f.drive ?? ''), path: String(f.path ?? ''), write: f.write === true })),
    env: list(s.env).map((v) => ({ name: String(v.name), value: '', keep: true })),
    args: Array.isArray(s.args) ? s.args.map(String) : [],
    memory_mb: s.memory_mb,
    boot: s.boot === true,
    log_mb: s.log_mb,
    change: true,
  };
  return { ok: true, value: { spec, place: typeof s.place === 'string' ? s.place : '' } };
}

/** Creates exactly what the plan says; answers the operation to follow. */
export async function createOwn(plan: string, fetchFn: typeof fetch = fetch): Promise<Fetched<string>> {
  const r = await postJSON('/api/v1/apps/own/create', { plan }, fetchFn, 60000);
  if (!r.ok) return r;
  return isObj(r.body) && typeof r.body.operation === 'string' ? { ok: true, value: r.body.operation } : shape;
}

/** The drives, or with a drive the folders below a path of it. */
export async function listFolders(drive: string, path: string, fetchFn: typeof fetch = fetch): Promise<Fetched<string[]>> {
  const r = await postJSON('/api/v1/apps/own/folders', { drive, path }, fetchFn, long);
  if (!r.ok) return r;
  return isObj(r.body) && Array.isArray(r.body.names) && r.body.names.every((n) => typeof n === 'string') ? { ok: true, value: r.body.names as string[] } : shape;
}

export async function fetchRegistries(fetchFn: typeof fetch = fetch): Promise<Fetched<RegistrySignIn[]>> {
  const r = await getJSON('/api/v1/apps/registries', fetchFn, 60000);
  if (!r.ok) return r;
  const list = isObj(r.body) ? (r.body.registries ?? []) : null;
  return Array.isArray(list) && list.every((e) => isObj(e) && typeof e.id === 'string' && typeof e.registry === 'string' && typeof e.user === 'string')
    ? { ok: true, value: list as RegistrySignIn[] }
    : shape;
}

/** Tries the sign-in at the registry; only one that works is kept. */
export async function addRegistry(registry: string, user: string, token: string, fetchFn: typeof fetch = fetch): Promise<Fetched<true>> {
  const r = await postJSON('/api/v1/apps/registries', { registry, user, token }, fetchFn, long);
  return r.ok ? { ok: true, value: true } : r;
}

export async function removeRegistry(id: string, fetchFn: typeof fetch = fetch): Promise<Fetched<true>> {
  const r = await postJSON('/api/v1/apps/registries/remove', { id }, fetchFn, 60000);
  return r.ok ? { ok: true, value: true } : r;
}
