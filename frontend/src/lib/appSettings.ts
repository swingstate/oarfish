// What the window of an app changes (ADR 0019 A30), in one form for an app of
// the list and for an own container: the fields a kind does not have stay empty.
import type { OwnFolder, OwnPort, OwnSpec } from './ownContainer';
import { foldersValid, maxArguments, maxVariables, portsValid } from './ownContainer';
import type { AppSettingsChange, AppSettingsView, GivenFolder } from './plugins.svelte';

export const hiddenValue = '••••••••';

/** keep: a value that is there and was never shown; it stays. */
export interface VarRow {
  name: string;
  value: string;
  keep?: boolean;
}

export interface AppDraft {
  ports: OwnPort[];
  host: string | null;
  memory_mb: number;
  log_mb: number;
  boot: boolean;
  env: VarRow[];
  args: string[];
  folders: OwnFolder[];
}

export function draftOfApp(view: AppSettingsView): AppDraft {
  return {
    ports: [{ host: view.port, inside: null, proto: 'tcp' }],
    host: view.host ?? null,
    memory_mb: view.memory_mb * view.memory,
    log_mb: view.log_mb,
    boot: true,
    env: view.env.map((v) => (v.secret ? { name: v.name, value: '', keep: true } : { name: v.name, value: v.value ?? '' })),
    args: [],
    folders: (view.folders ?? []).map((f) => ({ inside: f.inside, existing: true, drive: f.drive, path: f.path, write: f.write === true })),
  };
}

export function draftOfOwn(spec: OwnSpec): AppDraft {
  const { ports, memory_mb, log_mb, boot, env, args, folders } = structuredClone(spec);
  return { ports, host: null, memory_mb, log_mb: log_mb ?? 5, boot, env, args, folders };
}

const filled = (env: VarRow[]): VarRow[] => env.filter((v) => v.name.trim() !== '' || v.value !== '');

const given = (folders: OwnFolder[]): GivenFolder[] => folders.map((f) => ({ inside: f.inside, drive: f.drive, path: f.path, write: f.write }));

/** What the root side takes for an app of the list. Folders that did not change are not named. */
export function changeOfApp(d: AppDraft, view: AppSettingsView): AppSettingsChange {
  const folders = given(d.folders);
  return {
    port: d.ports[0]!.host as number,
    memory: d.memory_mb / view.memory_mb,
    log_mb: d.log_mb,
    env: filled(d.env).map((v) => (v.keep ? { name: v.name.trim(), keep: true } : { name: v.name.trim(), value: v.value })),
    ...(d.host === null ? {} : { host: d.host.trim() }),
    ...(JSON.stringify(folders) === JSON.stringify(given(draftOfApp(view).folders)) ? {} : { folders }),
  };
}

/** The description of an own container with the changes of the draft. */
export function specOfOwn(d: AppDraft, spec: OwnSpec): OwnSpec {
  const { ports, memory_mb, log_mb, boot, args, folders } = d;
  return { ...spec, ports, memory_mb, log_mb, boot, args, folders, env: filled(d.env).map((v) => ({ ...v, name: v.name.trim() })) };
}

export type EnvProblem = { kind: 'line' | 'twice' | 'locked' | 'long'; text: string };

/** The first variable that will not be taken, and why. */
export function envProblem(env: VarRow[], locked: string[] = [], beside = 0): EnvProblem | null {
  const seen = new Set<string>();
  const rows = filled(env);
  for (const v of rows) {
    const name = v.name.trim();
    // eslint-disable-next-line no-control-regex
    if (!/^[A-Za-z_][A-Za-z0-9_]{0,127}$/.test(name) || v.value.length > 1024 || /[\u0000-\u001f\u007f-\u009f\u2028\u2029]/.test(v.value)) return { kind: 'line', text: (name || v.value).slice(0, 60) };
    if (seen.has(name)) return { kind: 'twice', text: name };
    if (locked.includes(name)) return { kind: 'locked', text: name };
    seen.add(name);
  }
  // The bound of one change; the root side checks it too.
  if (rows.length > maxVariables || new TextEncoder().encode(JSON.stringify(rows)).length + beside > 2900) return { kind: 'long', text: '' };
  return null;
}

/** Lines of NAME=value from the clipboard; null when the text is something else. */
export function pastedVars(text: string): VarRow[] | null {
  const out: VarRow[] = [];
  for (const line of text.split(/\r?\n/)) {
    if (line.trim() === '' || line.trim().startsWith('#')) continue;
    const at = line.indexOf('=');
    const name = line.slice(0, Math.max(at, 0)).replace(/^\s*(export\s+)?/, '').trim();
    if (!/^[A-Za-z_][A-Za-z0-9_]{0,127}$/.test(name)) return null;
    out.push({ name, value: line.slice(at + 1) });
  }
  return out.length ? out : null;
}

const own = (kind: 'list' | 'own', yes: boolean, no: boolean): boolean => (kind === 'own' ? yes : no);

/** The places of the folders that the app list sets: a volume the image asks for may be replaced. */
export const fixedPaths = (mounts: { kind: string; path: string }[]): string[] => mounts.filter((m) => m.kind === 'bind').map((m) => m.path);

/** Whether a place in the container is one the app keeps its data in, or lies above one. */
export const coversFixed = (inside: string, fixed: string[]): boolean => inside !== '' && fixed.some((p) => `${p}/`.startsWith(`${inside}/`));

/** Which parts of the draft will not be taken. fixed: the folders the app list sets. */
export function draftProblems(d: AppDraft, kind: 'list' | 'own', locked: string[] = [], fixed: string[] = []): { ports: boolean; host: boolean; folders: boolean; args: boolean; env: EnvProblem | null } {
  const p = d.ports[0]?.host ?? null;
  return {
    ports: !own(kind, portsValid(d.ports), p !== null && Number.isInteger(p) && p >= 8080 && p <= 8099),
    // The same form the root side takes: a name or an IPv4 address.
    host: d.host !== null && !/^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$/.test(d.host.trim()),
    folders: !foldersValid(d.folders) || d.folders.some((f) => coversFixed(f.inside, fixed)),
    args: d.args.length > maxArguments || d.args.some((a) => a === ''),
    env: envProblem(d.env, locked, own(kind, false, d.folders.length > 0) ? new TextEncoder().encode(JSON.stringify(given(d.folders))).length : 0),
  };
}
