import { describe, expect, it } from 'vitest';
import { changeOfApp, draftOfApp, draftProblems, envProblem, pastedVars } from './appSettings';

const view = { port: 8081, memory: 2, memory_mb: 256, hardware_mb: 4096, log_mb: 5, env: [{ name: 'TZ', value: 'UTC' }, { name: 'API_KEY', secret: true }], locked: ['ADMIN_PASSWORD'] };

describe('the settings of an app', () => {
  it('come back unchanged, and a hidden value stays hidden', () => {
    expect(changeOfApp(draftOfApp(view), view)).toEqual({ port: 8081, memory: 2, log_mb: 5, env: [{ name: 'TZ', value: 'UTC' }, { name: 'API_KEY', keep: true }] });
    expect(changeOfApp({ ...draftOfApp(view), env: [{ name: '', value: '' }] }, view).env).toEqual([]);
  });

  it('name the variable that is wrong', () => {
    const kind = (...env: [string, string][]) => envProblem(env.map(([name, value]) => ({ name, value })), view.locked)?.kind ?? null;
    expect(kind(['TZ', 'UTC'], ['', ''])).toBeNull();
    expect(kind(['', 'x'])).toBe('line');
    expect(kind(['1A', 'x'])).toBe('line');
    expect(kind(['A', '1'], ['A', '2'])).toBe('twice');
    expect(kind(['ADMIN_PASSWORD', 'x'])).toBe('locked');
    expect(kind(['A', 'x'.repeat(1000)], ['B', 'x'.repeat(1000)], ['C', 'x'.repeat(1000)])).toBe('long');
  });

  it('take lines of a .env file from the clipboard', () => {
    expect(pastedVars('# time\nTZ=UTC\nexport KEY=a=b\n\n')).toEqual([{ name: 'TZ', value: 'UTC' }, { name: 'KEY', value: 'a=b' }]);
    expect(pastedVars('TZ')).toBeNull();
    expect(pastedVars('no name=x')).toBeNull();
  });

  it('keep the ports of the two kinds apart', () => {
    const d = { ...draftOfApp(view), ports: [{ host: 9000, inside: 80, proto: 'tcp' as const }] };
    expect(draftProblems(d, 'list').ports).toBe(true);
    expect(draftProblems(d, 'own').ports).toBe(false);
  });
});
