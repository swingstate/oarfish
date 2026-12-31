// Fixtures of the publish routes (ADR 0030 V8, PUB2), in the shape of the
// service's answers. Synthetic values only: the documentation domain
// example.org, a made-up user name, a throwaway TOTP secret.
import type { Container, ContainerList, PluginEntry, PluginsOverview } from './plugins.svelte';
import type { PublishAnswer, PublishState } from './publish';

export const publishBase = 'home.example.org';
export const publishUser = 'lesia';
/** A throwaway secret of the RFC examples; it protects nothing. */
export const publishProvisioning = 'otpauth://totp/Publish:lesia@home.example.org?secret=JBSWY3DPEHPK3PXP&issuer=Example';

/** The class table of V5, as the broker answers it (the fixtures name a subset). */
export const publishClasses: Record<string, string> = {
  jellyfin: 'own',
  navidrome: 'own',
  audiobookshelf: 'own',
  photoprism: 'own',
  'paperless-ngx': 'own',
  immich: 'own',
  librechat: 'own',
  vaultwarden: 'own-open',
  excalidraw: 'forced',
  'uptime-kuma': 'forced',
  syncthing: 'forced',
  adguard: 'never',
  pihole: 'never',
  'home-assistant': 'never',
};

const component = (running: boolean, pinned = true) => ({ running, pinned });

export function notSetupAnswer(): PublishAnswer {
  return {
    schema_version: 1,
    state: { setup: false, second: false, off: false, pending: false, proxy: component(false), login: component(false), apps: [], classes: publishClasses },
  };
}

export function setupAnswer(over: Partial<PublishState> = {}): PublishAnswer {
  return {
    schema_version: 1,
    state: {
      setup: true,
      base: publishBase,
      user: publishUser,
      second: false,
      off: false,
      pending: false,
      proxy: component(true),
      login: component(true),
      apps: [{ app: 'jellyfin', sub: 'fotos', login: 'extra', class: 'own', up: true }],
      classes: publishClasses,
      ...over,
    },
  };
}

/**
 * The scenarios of the page, by the name the address carries (?mock=<name>).
 * Plain answers: the one-time URI never travels with a read (Blocker 3); the
 * scenario "publish-provisioning" keeps it beside, for the explicit ask.
 */
export function publishScenarios(): Record<string, PublishAnswer> {
  return {
    'publish-not-setup': notSetupAnswer(),
    'publish-setup': setupAnswer(),
    'publish-off': setupAnswer({ off: true, proxy: component(false), login: component(false), apps: [{ app: 'jellyfin', sub: 'fotos', login: 'extra', class: 'own', up: false }] }),
    'publish-pending': setupAnswer({ second: true, pending: true }),
    'publish-provisioning': setupAnswer({ second: true, pending: true }),
    'publish-update': setupAnswer({ proxy: component(true, false) }),
    'publish-lock': { ...setupAnswer(), work: { operation: '0123456789abcdef', action: 'unlock', done: true, result: 'publish_failed' } },
    'publish-error': { schema_version: 1, code: 'publish_engine_missing' },
    'publish-refusal': setupAnswer(),
    'publish-working': { ...setupAnswer(), work: { operation: 'fedcba9876543210', action: 'update', done: false } },
    // Fail-closed (V11): a reload that failed while a name was removed stops the proxy.
    'publish-halted': setupAnswer({ proxy: component(false) }),
  };
}

/** The scenarios that keep a one-time URI for the explicit ask (provisioning=1). */
export function publishKeptUri(name: string): string | null {
  return name === 'publish-provisioning' ? publishProvisioning : null;
}

/**
 * The containers list the page reads beside the publish state, to offer the
 * running apps in the dialog of "App veröffentlichen": one published app, five
 * running ones that come infrage (three own — among them LibreChat, which main
 * moved from "forced" to "own" —, one own-open, one forced), one own container,
 * one of class "never" and one stopped app.
 */
export function publishContainers(): ContainerList {
  const row = (id: string, name: string, extra: Partial<Container> = {}): Container => ({ id, name, image: 'docker.io/example/' + name + ':latest', state: 'running', ...extra });
  return {
    control: true,
    deploy: true,
    place: '',
    engines: [
      {
        engine: 'podman',
        usable: true,
        more: false,
        rows: [
          row('a'.repeat(64), 'oarfish-jellyfin', { template: 'jellyfin', port: 8096 }),
          row('b'.repeat(64), 'oarfish-navidrome', { template: 'navidrome', port: 4533 }),
          row('c'.repeat(64), 'oarfish-vaultwarden', { template: 'vaultwarden', port: 8080 }),
          row('d'.repeat(64), 'oarfish-excalidraw', { template: 'excalidraw', port: 8081 }),
          row('e'.repeat(64), 'oarfish-own-web', { own: 'web', port: 8090 }),
          row('f'.repeat(64), 'oarfish-adguard', { template: 'adguard', port: 3000 }),
          row('g'.repeat(64), 'oarfish-photoprism', { template: 'photoprism', state: 'exited', port: 2342 }),
          row('h'.repeat(64), 'oarfish-librechat', { template: 'librechat', port: 3080 }),
        ],
      },
    ],
  };
}

/** The publish plugin as the overview lists it; the page route resolves through it. */
export function publishEntry(state = 'active'): PluginEntry {
  return {
    id: 'publish',
    version: '0.1.0',
    name_key: 'plg.publish.name',
    summary_key: 'plg.publish.summary',
    state,
    failures: 0,
    contributions: state === 'active' || state === 'needs_approval' ? [{ point: 'page', group: 'workload', view: 'start' }] : [],
    texts: {
      de: { 'plg.publish.name': 'Veröffentlichen', 'plg.publish.summary': 'Stellt Apps unter Ihrem Domainnamen bereit.' },
      en: { 'plg.publish.name': 'Publish', 'plg.publish.summary': 'Provides apps under your domain name.' },
    },
  };
}

/** The overview of the scenario mode: the publish plugin is active. */
export function publishOverview(): PluginsOverview {
  return { schema_version: 1, system: 'ok', any_available: true, plugins: [publishEntry()] };
}
