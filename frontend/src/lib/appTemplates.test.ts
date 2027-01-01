import { readFileSync } from 'node:fs';
import { expect, it } from 'vitest';
import { appTemplate, appTemplates, imageSource, type TemplateId } from './appTemplates';

interface ListedApp {
  id: string;
  image: string;
  memory_mb: number;
  folders?: unknown[];
  extra_ports?: { port: number }[];
  requires?: string[];
}

it('says the same as the app list and the worker about images, memory and ports', () => {
  const { apps } = JSON.parse(readFileSync('../release/apps/apps.json', 'utf8')) as { apps: ListedApp[] };
  // The further containers are the worker's own (parts.go).
  const source = readFileSync('../backend/cmd/oarfish-worker/parts.go', 'utf8');
  const valkey = /valkeyImage = "([^@"]+)@sha256:[0-9a-f]{64}"/.exec(source)![1];
  const db = (name: string) => new RegExp(`postgresPart\\("(${name}[^@"]*)@sha256:[0-9a-f]{64}"`).exec(source)![1];
  const own = (name: string) => {
    const m = new RegExp(`Feature${name}: \\{\\{[^\n]*image: "([^@"]+)@sha256:[0-9a-f]{64}",\\s*memoryMB: (\\d+)`).exec(source)!;
    return [m[1], Number(m[2])] as const;
  };
  const redis = [valkey, 128] as const;
  const parts: Record<string, (readonly [string, number])[]> = {
    'safebucket-store': [own('Safebucket')],
    'paperless-parts': [redis],
    'librechat-parts': [own('LibreChat')],
    'affine-parts': [redis, [db('docker.io/pgvector/'), 1024]],
    'immich-parts': [redis, [db('docker.io/tensorchord/'), 1024]],
  };
  const worker = Object.fromEntries(
    apps.map((a) => {
      const further = (a.requires ?? []).flatMap((r) => parts[r] ?? []);
      return [
        a.id,
        {
          images: [a.image.split('@')[0], ...further.map((p) => p[0])],
          memoryMiB: further.reduce((sum, p) => sum + p[1], a.memory_mb),
          ports: [...new Set([...(a.requires?.includes('port-53') ? [53] : []), ...(a.extra_ports ?? []).map((p) => p.port)])],
          data: (a.folders ?? []).length > 0,
          https: !!a.requires?.includes('https'),
        },
      ];
    }),
  );
  const page = Object.fromEntries(
    (Object.keys(appTemplates) as TemplateId[]).map((id) => {
      const { images, memoryMiB, ports, data } = appTemplate(id);
      return [id, { images: [...images], memoryMiB, ports: [...(ports ?? [])], data, https: !!appTemplate(id).https }];
    }),
  );
  expect(page).toEqual(worker);
});

it('names the source of an image', () => {
  expect(imageSource('docker.io/a/b')).toBe('Docker Hub (docker.io)');
  expect(imageSource('registry.example/a')).toBe('registry.example');
});
