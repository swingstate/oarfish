// The texts of the page Netzwerk (task N1, ORB-NET-001, ORB-NET-002 in part,
// docs/UI.md, "Network page"). Values come from the service and are text only.
import { fmt, has, msg, t } from './i18n';
import type { NetworkInterface, WifiSignal } from './metrics';

/**
 * The plain word for a signal level (a proposal, docs/UI.md): good from -60 dBm,
 * fair from -70 dBm, weak below. Without a level in dBm there is no word.
 */
export type SignalWord = 'good' | 'fair' | 'weak';

export function signalWord(levelDbm: number | null): SignalWord | null {
  if (levelDbm === null) return null;
  if (levelDbm >= -60) return 'good';
  if (levelDbm >= -70) return 'fair';
  return 'weak';
}

/** The signal as a value ("-52 dBm, Linkqualität 58") and its word as the note; null when nothing is known. */
export function signalText(s: WifiSignal | null | undefined): { value: string | null; note: string | null } {
  if (!s || (s.level_dbm === null && s.link_quality === null)) return { value: null, note: null };
  const word = signalWord(s.level_dbm);
  const note = word ? t[`netSignalWord.${word}`] : null;
  if (s.level_dbm !== null && s.link_quality !== null) return { value: fmt('netSignalValue', { level: s.level_dbm, quality: s.link_quality }), note };
  if (s.level_dbm !== null) return { value: fmt('netSignalLevel', { level: s.level_dbm }), note };
  return { value: fmt('netSignalQuality', { quality: s.link_quality ?? 0 }), note };
}

/** The addresses with prefix where the service sent them (task N1), else the plain ones. */
export function addressesOf(nic: NetworkInterface): string[] {
  return [...ipv4Of(nic), ...ipv6Of(nic)];
}

/** The IPv4 addresses with prefix where the service sent them. */
export function ipv4Of(nic: NetworkInterface): string[] {
  return nic.ipv4_cidr && nic.ipv4_cidr.length === nic.ipv4.length ? nic.ipv4_cidr : nic.ipv4;
}

/** The IPv6 addresses with prefix where the service sent them; the page shows them under "Erweitert" (D-C132). */
export function ipv6Of(nic: NetworkInterface): string[] {
  return nic.ipv6_cidr && nic.ipv6_cidr.length === nic.ipv6.length ? nic.ipv6_cidr : nic.ipv6;
}

/** The address of the card "Heimnetz": the first IPv4 address, else the first IPv6 address, without prefix. */
export function frontAddress(nic: NetworkInterface): string | null {
  return nic.ipv4[0] ?? nic.ipv6[0] ?? null;
}

export const linkLabel = (state: string) => msg(has('linkState.' + state) ? 'linkState.' + state : 'linkState.unknown');
export const kindLabel = (kind: string) => msg(has('netKind.' + kind) ? 'netKind.' + kind : 'netKind.other');

/** Ethernet, WLAN or Tailscale; null for an interface that has no such plain word. */
function plainKind(nic: NetworkInterface): string | null {
  if (nic.kind === 'ethernet' || nic.kind === 'wifi') return kindLabel(nic.kind);
  return /^tailscale\d+$/.test(nic.name) ? 'Tailscale' : null;
}

/** The plain word where only one interface of that kind is there; with several, the system name is added. */
export function interfaceName(nic: NetworkInterface, all: NetworkInterface[]): string {
  const word = plainKind(nic);
  if (word === null) return nic.name;
  return all.filter((n) => plainKind(n) === word).length > 1 ? `${word} · ${nic.name}` : word;
}
