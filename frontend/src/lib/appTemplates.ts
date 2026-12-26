// What the page Apps says about the apps it can add. The images, the limits and
// the ports are those of the app list (release/apps/apps.json) and, for a second
// container, the worker's (deploy.go); appTemplates.test.ts keeps this copy equal.
import { fmt, t } from './i18n';

export interface AppTemplate {
  name: string;
  /** The key of its sentence in the texts. */
  text: 'appsAdguard' | 'appsAudiobookshelf' | 'appsExcalidraw' | 'appsJellyfin' | 'appsNavidrome' | 'appsPhotoprism' | 'appsPihole' | 'appsSafebucket' | 'appsSyncthing' | 'appsUptimeKuma';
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
  adguard: { name: 'AdGuard Home', text: 'appsAdguard', data: true, images: ['docker.io/adguard/adguardhome'], memoryMiB: 256, ports: [53] },
  audiobookshelf: { name: 'Audiobookshelf', text: 'appsAudiobookshelf', data: true, images: ['ghcr.io/advplyr/audiobookshelf'], memoryMiB: 512 },
  jellyfin: { name: 'Jellyfin', text: 'appsJellyfin', data: true, images: ['docker.io/jellyfin/jellyfin'], memoryMiB: 1536 },
  navidrome: { name: 'Navidrome', text: 'appsNavidrome', data: true, images: ['docker.io/deluan/navidrome'], memoryMiB: 256 },
  photoprism: { name: 'PhotoPrism', text: 'appsPhotoprism', data: true, images: ['docker.io/photoprism/photoprism'], memoryMiB: 3072 },
  pihole: { name: 'Pi-hole', text: 'appsPihole', data: true, images: ['docker.io/pihole/pihole'], memoryMiB: 256, ports: [53] },
  safebucket: { name: 'Safebucket', text: 'appsSafebucket', data: true, images: ['ghcr.io/safebucket/safebucket', 'docker.io/rustfs/rustfs'], memoryMiB: 768 },
  syncthing: { name: 'Syncthing', text: 'appsSyncthing', data: true, images: ['docker.io/syncthing/syncthing'], memoryMiB: 256, ports: [22000] },
  'uptime-kuma': { name: 'Uptime Kuma', text: 'appsUptimeKuma', data: true, images: ['docker.io/louislam/uptime-kuma'], memoryMiB: 256 },
} as const satisfies Record<string, AppTemplate>;

export type TemplateId = keyof typeof appTemplates;

export const appTemplate = (id: TemplateId): AppTemplate => appTemplates[id];

export const knownTemplate = (id: string | undefined): TemplateId | null => (id && Object.hasOwn(appTemplates, id) ? (id as TemplateId) : null);

/** The name of an app for the person: that of the list, its own, else the container's. */
export function appName(row: { id: string; name: string; template?: string; own?: string }): string {
  const known = knownTemplate(row.template);
  return known ? appTemplates[known].name : row.own || row.name || row.id.slice(0, 12);
}

const registries: Record<string, string> = { 'docker.io': 'Docker Hub', 'ghcr.io': 'GitHub Container Registry' };

/** Where an image is downloaded from, for example "Docker Hub (docker.io)". */
export function imageSource(image: string): string {
  const host = image.slice(0, image.indexOf('/'));
  return registries[host] ? `${registries[host]} (${host})` : host;
}

/** The place for app data in words; "" is the system card. */
export const placeText = (place: string): string => (place ? fmt('appsPlaceNamed', { name: place }) : t.appsPlaceSystem);

/** The folder of an app at that place, as the root side makes it. */
export const appFolder = (place: string, app: string): string => `${place ? '/mnt/' + place : '/srv'}/oarfish-apps/${app}`;
