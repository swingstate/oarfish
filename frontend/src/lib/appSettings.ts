// The text of the field "Erweitert": one variable per line as NAME=value
// (ADR 0019 A30). A hidden value stands as dots and stays as it is when the
// line is left alone.
import type { AppSettingsView, SettingVar } from './plugins.svelte';

export const hiddenValue = '••••••••';

const name = /^[A-Za-z_][A-Za-z0-9_]{0,127}$/;

export function envText(env: AppSettingsView['env']): string {
  return env.map((v) => `${v.name}=${v.secret ? hiddenValue : (v.value ?? '')}`).join('\n');
}

export type EnvProblem = { kind: 'line' | 'twice' | 'locked' | 'long'; text: string };

export function parseEnv(text: string, view: Pick<AppSettingsView, 'env' | 'locked'>): { env: SettingVar[] } | { problem: EnvProblem } {
  const env: SettingVar[] = [];
  const seen = new Set<string>();
  const hidden = new Set(view.env.filter((v) => v.secret).map((v) => v.name));
  for (const line of text.split(/\r?\n/)) {
    if (line.trim() === '') continue;
    const at = line.indexOf('=');
    const key = line.slice(0, at).trim();
    const value = line.slice(at + 1);
    // eslint-disable-next-line no-control-regex
    if (at < 0 || !name.test(key) || value.length > 1024 || /[\u0000-\u001f\u007f-\u009f\u2028\u2029]/.test(value) || (value === hiddenValue && !hidden.has(key))) {
      return { problem: { kind: 'line', text: line.slice(0, 60) } };
    }
    if (seen.has(key)) return { problem: { kind: 'twice', text: key } };
    if (view.locked.includes(key)) return { problem: { kind: 'locked', text: key } };
    seen.add(key);
    env.push(value === hiddenValue ? { name: key, keep: true } : { name: key, value });
  }
  // The bound of one change; the root side checks it too.
  if (env.length > 32 || new TextEncoder().encode(JSON.stringify(env)).length > 2900) return { problem: { kind: 'long', text: '' } };
  return { env };
}
