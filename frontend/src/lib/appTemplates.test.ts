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
  // The only second container is the worker's own (partsByFeature).
  const part = /FeatureSafebucket: \{name: "store", image: "([^@"]+)@sha256:[0-9a-f]{64}",\s*memoryMB: (\d+)/.exec(readFileSync('../backend/cmd/oarfish-worker/deploy.go', 'utf8'))!;
  const worker = Object.fromEntries(
    apps.map((a) => {
      const second = a.requires?.includes('safebucket-store');
      return [
        a.id,
        {
          images: [a.image.split('@')[0], ...(second ? [part[1]] : [])],
          memoryMiB: a.memory_mb + (second ? Number(part[2]) : 0),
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
