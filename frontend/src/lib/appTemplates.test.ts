import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { appTemplate, appTemplates, imageSource, type TemplateId } from './appTemplates';

it('says the same as the worker about images, memory and ports', () => {
  const source = readFileSync('../backend/cmd/oarfish-worker/deploy.go', 'utf8');
  const table = source.slice(source.indexOf('var containerTemplates = '), source.indexOf('\n}\n', source.indexOf('var containerTemplates = ')));
  const entries = table.split(/\n\t(?=")/).slice(1);
  const worker = Object.fromEntries(
    entries.map((e) => [
      /^"([a-z-]+)"/.exec(e)![1],
      {
        images: [...e.matchAll(/image:\s*"([^@"]+)@sha256:[0-9a-f]{64}"/g)].map((m) => m[1]),
        memoryMiB: [...e.matchAll(/\bmemoryMB:\s*(\d+)/g)].reduce((n, m) => n + Number(m[1]), 0),
        ports: [...new Set([...e.matchAll(/\{(\d+), "(?:tcp|udp)"\}/g)].map((m) => Number(m[1])))],
        data: /folders:|folder:/.test(e),
      },
    ]),
  );
  const page = Object.fromEntries(
    (Object.keys(appTemplates) as TemplateId[]).map((id) => {
      const { images, memoryMiB, ports, data } = appTemplate(id);
      return [id, { images: [...images], memoryMiB, ports: [...(ports ?? [])], data }];
    }),
  );
  expect(page).toEqual(worker);
});

it('names the source of an image', () => {
  expect(imageSource('docker.io/a/b')).toBe('Docker Hub (docker.io)');
  expect(imageSource('registry.example/a')).toBe('registry.example');
});
