// What the page Apps says about the apps it can add. The images, the limits and
// the ports are those of the app list (release/apps/apps.json) and, for a second
// container, the worker's (deploy.go); appTemplates.test.ts keeps this copy equal.
import { fmt } from './i18n';
import { driveText } from './driveNames.svelte';
import { systemPlaceText } from './systemDrive.svelte';

export const appCategories = { media: 'appsCatMedia', network: 'appsCatNetwork', files: 'appsCatFiles', tools: 'appsCatTools' } as const;
export type AppCategory = keyof typeof appCategories;

export interface AppTemplate {
  name: string;
  /** The key of its sentence in the texts. */
  text: 'appsAdguard' | 'appsAffine' | 'appsAudiobookshelf' | 'appsExcalidraw' | 'appsHomeAssistant' | 'appsImmich' | 'appsJellyfin' | 'appsLibrechat' | 'appsNavidrome' | 'appsPaperless' | 'appsPhotoprism' | 'appsPihole' | 'appsSafebucket' | 'appsSyncthing' | 'appsUptimeKuma' | 'appsVaultwarden';
  /** What the person looks for it under, in the choice of a new app. */
  category: AppCategory;
  /** It keeps data in the place for app data. */
  data: boolean;
  /** One per container, without the digest that pins its content. */
  images: string[];
  /** The memory limits of its containers together, in MiB. */
  memoryMiB: number;
  /** Further ports with a fixed number. */
  ports?: number[];
  /** Its page works over HTTPS only; Oarfish answers its port with HTTPS. */
  https?: boolean;
}

export const appTemplates = {
  excalidraw: { name: 'Excalidraw', category: 'tools', text: 'appsExcalidraw', data: false, images: ['docker.io/excalidraw/excalidraw'], memoryMiB: 128 },
  adguard: { name: 'AdGuard Home', category: 'network', text: 'appsAdguard', data: true, images: ['docker.io/adguard/adguardhome'], memoryMiB: 256, ports: [53] },
  affine: { name: 'AFFiNE', category: 'tools', text: 'appsAffine', data: true, images: ['ghcr.io/toeverything/affine', 'docker.io/valkey/valkey', 'docker.io/pgvector/pgvector'], memoryMiB: 3200 },
  audiobookshelf: { name: 'Audiobookshelf', category: 'media', text: 'appsAudiobookshelf', data: true, images: ['ghcr.io/advplyr/audiobookshelf'], memoryMiB: 512 },
  'home-assistant': { name: 'Home Assistant', category: 'tools', text: 'appsHomeAssistant', data: true, images: ['docker.io/homeassistant/home-assistant'], memoryMiB: 1024 },
  immich: { name: 'Immich', category: 'media', text: 'appsImmich', data: true, images: ['docker.io/altran1502/immich-server', 'docker.io/valkey/valkey', 'docker.io/tensorchord/vchord-postgres'], memoryMiB: 2688 },
  jellyfin: { name: 'Jellyfin', category: 'media', text: 'appsJellyfin', data: true, images: ['docker.io/jellyfin/jellyfin'], memoryMiB: 1536 },
  librechat: { name: 'LibreChat', category: 'tools', text: 'appsLibrechat', data: true, images: ['docker.io/librechat/librechat', 'docker.io/library/mongo'], memoryMiB: 1536 },
  navidrome: { name: 'Navidrome', category: 'media', text: 'appsNavidrome', data: true, images: ['docker.io/deluan/navidrome'], memoryMiB: 256 },
  'paperless-ngx': { name: 'Paperless-ngx', category: 'files', text: 'appsPaperless', data: true, images: ['docker.io/paperlessngx/paperless-ngx', 'docker.io/valkey/valkey'], memoryMiB: 1664 },
  photoprism: { name: 'PhotoPrism', category: 'media', text: 'appsPhotoprism', data: true, images: ['docker.io/photoprism/photoprism'], memoryMiB: 3072 },
  pihole: { name: 'Pi-hole', category: 'network', text: 'appsPihole', data: true, images: ['docker.io/pihole/pihole'], memoryMiB: 256, ports: [53] },
  safebucket: { name: 'Safebucket', category: 'files', text: 'appsSafebucket', data: true, images: ['ghcr.io/safebucket/safebucket', 'docker.io/rustfs/rustfs'], memoryMiB: 768 },
  syncthing: { name: 'Syncthing', category: 'files', text: 'appsSyncthing', data: true, images: ['docker.io/syncthing/syncthing'], memoryMiB: 256, ports: [22000] },
  'uptime-kuma': { name: 'Uptime Kuma', category: 'network', text: 'appsUptimeKuma', data: true, images: ['docker.io/louislam/uptime-kuma'], memoryMiB: 256 },
  vaultwarden: { name: 'Vaultwarden', category: 'tools', text: 'appsVaultwarden', data: true, images: ['docker.io/vaultwarden/server'], memoryMiB: 256, https: true },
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

/** The place for app data in words; "" is the system drive. */
export const placeText = (place: string): string => (place ? driveText(place) : systemPlaceText());

/** The folder of all apps at that place, and the one of an app, as the root side makes them. */
export const appsFolder = (place: string): string => `${place ? '/mnt/' + place : '/srv'}/oarfish-apps`;
export const appFolder = (place: string, app: string): string => `${appsFolder(place)}/${app}`;
