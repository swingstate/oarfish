import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expect, it } from 'vitest';
import { de } from './locales/de';
import { en } from './locales/en';

const root = resolve(process.cwd(), '../backend/internal/plugin/manifest/builtin');
const read = (id: string, file: string) => JSON.parse(readFileSync(resolve(root, id, file), 'utf8'));
const ids = readdirSync(root);

it('has a plain sentence for every capability of the plugins of this build', () => {
  const missing = ids.flatMap((id) => read(id, 'manifest.json').capabilities.map((c: { id: string }) => 'plgCap.' + c.id)).filter((k: string) => !(k in de) || !(k in en));
  expect(missing).toEqual([]);
});

it('addresses the person formally in German', () => {
  const informal = /\b(du|dir|dich|dein(e[rnms]?)?)\b/i;
  const texts = [de as Record<string, string>, ...ids.map((id) => read(id, 'de.json') as Record<string, string>)];
  expect(texts.flatMap((t) => Object.entries(t).filter(([, v]) => typeof v === 'string' && informal.test(v)))).toEqual([]);
});
