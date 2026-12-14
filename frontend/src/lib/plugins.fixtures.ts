// Fixtures of the plugin routes (G8.3), in the shape of the service's answers.
import type { PluginDetail, PluginEntry, PluginsOverview, ViewAnswer } from './plugins.svelte';

export const probeTexts = {
  de: {
    'plg.probe.name': 'Probe',
    'plg.probe.summary': 'Prüft die Erweiterungspunkte.',
    'plg.probe.why.system_read': 'Zeigt den Arbeitsspeicher.',
    'plg.probe.status.ready': 'Bereit',
    'plg.probe.text': 'Ein Absatz für {who}.',
    'plg.probe.label': 'Bezeichnung',
    'plg.probe.value': 'Wert',
    'plg.probe.action.service': 'Dienst prüfen',
    'plg.probe.action.interface': 'Schnittstelle prüfen',
    'plg.probe.action.ping': 'Ping senden',
    'plg.probe.col': 'Spalte',
    'plg.probe.group': 'Gruppe',
    'plg.probe.meter': 'Arbeitsspeicher',
    'plg.probe.notice': 'Ein Hinweis.',
    'plg.probe.empty': 'Nichts gefunden',
    'plg.probe.form.save': 'Speichern',
    'plg.probe.field': 'Name',
    'plg.probe.secret': 'Schlüssel des Dienstes',
    'plg.probe.plan': 'Datei anlegen',
    'plg.probe.phase': 'Lädt herunter',
    'plg.probe.copy': 'Code',
    'plg.probe.ext': 'Zur Anleitung',
    'plg.probe.link': 'Zur Startansicht',
    'plg.probe.confirm': 'Das sendet einen Ping.',
  },
  en: {} as Record<string, string>,
};
probeTexts.en = Object.fromEntries(Object.keys(probeTexts.de).map((k) => [k, 'EN ' + k]));

export function probeEntry(state = 'active', extra: Partial<PluginEntry> = {}): PluginEntry {
  return {
    id: 'probe',
    version: '0.2.0',
    name_key: 'plg.probe.name',
    summary_key: 'plg.probe.summary',
    state,
    failures: 0,
    contributions:
      state === 'active' || state === 'needs_approval'
        ? [
            { point: 'page', group: 'system', view: 'start' },
            { point: 'section', page: 'device', view: 'device' },
            { point: 'dashboard.card', view: 'card' },
            { point: 'settings.section', view: 'settings' },
            { point: 'object.action', object: 'service', label_key: 'plg.probe.action.service', view: 'service' },
            { point: 'object.action', object: 'network.interface', label_key: 'plg.probe.action.interface', view: 'interface' },
          ]
        : [],
    texts: probeTexts,
    ...extra,
  };
}

export function overviewOf(entries: PluginEntry[], system = 'ok'): PluginsOverview {
  return { schema_version: 1, system, any_available: entries.length > 0, plugins: entries };
}

export function viewOf(elements: ViewAnswer['elements'], stale = false): ViewAnswer {
  return { schema_version: 1, read_at: '2026-12-13T10:00:00Z', stale, elements };
}

export function probeDetail(state = 'available'): PluginDetail {
  return {
    schema_version: 1,
    plugin: probeEntry(state),
    publisher: 'first_party',
    sandbox: 'none',
    state_max_bytes: 4096,
    platforms: { arch: ['arm64'], os_adapters: ['raspberry_pi_os', 'ubuntu'], boards: ['*'], requires: ['systemd'] },
    keeps_packages: true,
    capabilities: [{ id: 'system.read', reason_key: 'plg.probe.why.system_read', granted: false }],
    packages: [],
    host_software: [],
    host_touches: [],
    effects: [],
    host_facts: [],
    host_read: 'known',
    diagnostic: null,
    diagnostic_provided: true,
  };
}
