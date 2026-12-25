// What the page Apps says about the apps it can add. The images, the limits and
// the ports are those of the app list (release/apps/apps.json) and, for a second
// container, the worker's (deploy.go); appTemplates.test.ts keeps this copy equal.
export interface AppTemplate {
  name: string;
  /** The key of its sentence in the texts. */
  text: 'appsExcalidraw' | 'appsSafebucket' | 'appsSyncthing' | 'appsUptimeKuma';
  /** It keeps data in the place for app data. */
  data: boolean;
  /** One per container, without the digest that pins its content. */
  images: string[];
  /** The memory limits of its containers together, in MiB. */
  memoryMiB: number;
  /** Further ports with a fixed number. */
  ports?: number[];
}

export const appTemplates = {
  excalidraw: { name: 'Excalidraw', text: 'appsExcalidraw', data: false, images: ['docker.io/excalidraw/excalidraw'], memoryMiB: 128 },
  safebucket: { name: 'Safebucket', text: 'appsSafebucket', data: true, images: ['ghcr.io/safebucket/safebucket', 'docker.io/rustfs/rustfs'], memoryMiB: 768 },
  syncthing: { name: 'Syncthing', text: 'appsSyncthing', data: true, images: ['docker.io/syncthing/syncthing'], memoryMiB: 256, ports: [22000] },
  'uptime-kuma': { name: 'Uptime Kuma', text: 'appsUptimeKuma', data: true, images: ['docker.io/louislam/uptime-kuma'], memoryMiB: 256 },
} as const satisfies Record<string, AppTemplate>;

export type TemplateId = keyof typeof appTemplates;

export const appTemplate = (id: TemplateId): AppTemplate => appTemplates[id];

export const knownTemplate = (id: string | undefined): TemplateId | null => (id && Object.hasOwn(appTemplates, id) ? (id as TemplateId) : null);

const registries: Record<string, string> = { 'docker.io': 'Docker Hub', 'ghcr.io': 'GitHub Container Registry' };

/** Where an image is downloaded from, for example "Docker Hub (docker.io)". */
export function imageSource(image: string): string {
  const host = image.slice(0, image.indexOf('/'));
  return registries[host] ? `${registries[host]} (${host})` : host;
}
