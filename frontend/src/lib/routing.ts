// The texts of the default routes and the name servers on the Dashboard's
// network card and the page Netzwerk (tasks N0 and N1, ORB-NET-001, docs/UI.md). Addresses and interface
// names come from the service and are text only.
//
// IPv4 first (D-C132): the Dashboard and the upper cards of the page Netzwerk
// show the IPv4 default route and the IPv4 name servers; IPv6 stands in the
// area "Erweitert" of the page, and in front only when the device has no IPv4.
// A gateway or a server hidden because it contains a hardware address is left
// out without a note (task SF1 as changed by D-C132).
import { fmt, t } from './i18n';
import type { DefaultRoute, DnsServer, Routing } from './metrics';
import type { KeyValueItem } from './ui';

function routeItem(label: string, r: DefaultRoute, testid: string): KeyValueItem {
  const item: KeyValueItem = { label, value: null, mono: true, testid };
  if (r.status === 'none') return { ...item, placeholder: t.netRouteNone };
  if (r.status !== 'found' || r.interface === null) return item; // "Nicht verfügbar"
  const iface = r.interface;
  if (r.gateway_hidden) return { ...item, value: fmt('netRouteHidden', { interface: iface }) };
  if (r.gateway === null) return { ...item, value: fmt('netRouteDirect', { interface: iface }) };
  return { ...item, value: fmt('netRouteVia', { gateway: r.gateway, interface: iface }) };
}

const isV6 = (s: DnsServer) => s.address.includes(':');

/** The name servers of one family; 'front' is IPv4, and all of them when there is no IPv4 server. */
export function dnsServers(d: Routing['dns'], family: 'front' | 'ipv6'): DnsServer[] {
  if (family === 'ipv6') return d.servers.filter(isV6);
  const v4 = d.servers.filter((s) => !isV6(s));
  return v4.length > 0 ? v4 : d.servers;
}

function dnsItem(d: Routing['dns'], family: 'front' | 'ipv6', label = t.netDns, testid = 'dns-servers'): KeyValueItem {
  const item: KeyValueItem = { label, value: null, mono: true, testid };
  if (d.status === 'none') return { ...item, placeholder: t.netDnsNone };
  if (d.status !== 'found') return item;
  const servers = dnsServers(d, family);
  if (servers.length === 0) return { ...item, placeholder: family === 'ipv6' || d.hidden === 0 ? t.netDnsNone : undefined };
  const notes: string[] = [];
  // The notes stand once, at the servers in front.
  if (family === 'ipv6') return { ...item, value: servers.map((s) => s.address).join(', ') };
  if (d.via_local_resolver) notes.push(t.netDnsViaResolver);
  if (servers.some((s) => s.local)) notes.push(t.netDnsLocal);
  const value = servers.map((s) => (s.local ? fmt('netDnsLocalServer', { address: s.address }) : s.address)).join(', ');
  return { ...item, value, note: notes.length > 0 ? notes.join('; ') : null };
}

/** The family the front shows: IPv4, unless the device has no IPv4 default route but an IPv6 one (an unreadable IPv4 route stays IPv4). */
function frontRoute(r: Routing): { route: DefaultRoute; label: string; testid: string } {
  if (r.ipv4.status === 'none' && r.ipv6.status === 'found') return { route: r.ipv6, label: t.netRouteIPv6, testid: 'route-ipv6' };
  return { route: r.ipv4, label: t.netRouteIPv4, testid: 'route-ipv4' };
}

/** The rows of the Dashboard's routing part: the front default route, then the name servers. */
export function routingItems(r: Routing): KeyValueItem[] {
  const f = frontRoute(r);
  return [routeItem(f.label, f.route, f.testid), dnsItem(r.dns, 'front')];
}

/** The gateway of the card "Heimnetz": the address alone, the interface stands in the card's head. */
export function gatewayItem(r: Routing, testid = 'gateway'): KeyValueItem {
  const { route } = frontRoute(r);
  const item: KeyValueItem = { label: t.netGateway, value: null, mono: true, testid };
  if (route.status === 'none') return { ...item, placeholder: t.netRouteNone };
  if (route.status !== 'found' || route.interface === null) return item;
  if (route.gateway_hidden) return { ...item, value: fmt('netRouteHidden', { interface: route.interface }) };
  if (route.gateway === null) return { ...item, value: fmt('netRouteDirect', { interface: route.interface }) };
  return { ...item, value: route.gateway };
}

/** The name servers of the card "Heimnetz". */
export function frontDnsItem(r: Routing): KeyValueItem {
  return dnsItem(r.dns, 'front');
}

/** The rows of the area "Erweitert": the IPv6 default route and the IPv6 name servers. */
export function ipv6RoutingItems(r: Routing): KeyValueItem[] {
  return [routeItem(t.netRouteIPv6, r.ipv6, 'route-ipv6'), dnsItem(r.dns, 'ipv6', t.netDnsIPv6, 'dns-ipv6')];
}

/** The interface of the front default route, or null. */
export function frontInterface(r: Routing | undefined): string | null {
  if (!r) return null;
  const f = frontRoute(r);
  return f.route.status === 'found' ? f.route.interface : null;
}
