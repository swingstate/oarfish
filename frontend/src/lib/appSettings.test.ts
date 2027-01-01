import { describe, expect, it } from 'vitest';
import { envText, hiddenValue, parseEnv } from './appSettings';

const view = { env: [{ name: 'TZ', value: 'UTC' }, { name: 'API_KEY', secret: true }], locked: ['ADMIN_PASSWORD'] };

describe('the variables of an app', () => {
  it('keeps a hidden value that was left alone', () => {
    expect(envText(view.env)).toBe(`TZ=UTC\nAPI_KEY=${hiddenValue}`);
    expect(parseEnv(envText(view.env), view)).toEqual({ env: [{ name: 'TZ', value: 'UTC' }, { name: 'API_KEY', keep: true }] });
    expect(parseEnv('API_KEY=a=b\n\n', view)).toEqual({ env: [{ name: 'API_KEY', value: 'a=b' }] });
  });

  it('names what is wrong', () => {
    const problem = (text: string) => {
      const r = parseEnv(text, view);
      return 'problem' in r ? r.problem.kind : null;
    };
    expect(problem('TZ')).toBe('line');
    expect(problem('1A=x')).toBe('line');
    expect(problem(`NEW=${hiddenValue}`)).toBe('line');
    expect(problem('A=1\nA=2')).toBe('twice');
    expect(problem('ADMIN_PASSWORD=x')).toBe('locked');
    expect(problem(`A=${'x'.repeat(1000)}\nB=${'x'.repeat(1000)}\nC=${'x'.repeat(1000)}`)).toBe('long');
  });
});
