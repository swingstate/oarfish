# ADR 0030: Publishing apps on the internet (plugin "Veröffentlichen")

- Status: **Proposed** (2026-12-29). A design only: nothing is built, nothing is Verified, and no requirement of the specification is changed. The owner asked for the draft; the release and the questions at the end are open.
- Builds on [ADR 0012](0012-lan-access-https.md), [ADR 0015](0015-plugin-system.md), [ADR 0019](0019-containers-plugin.md), [ADR 0023](0023-app-list-and-own-containers.md). Related: ORB-SEC-010, -012, ORB-PLG-005, -012, ORB-NET-004, -005.

## Read this first: findings and risks

1. **This is the first function that lets strangers on the internet reach the hardware.** Until now every listener of Oarfish refuses foreign sources (ADR 0012 N1) and no document allows publishing. Accepting this ADR changes the baseline and needs new requirements in the specification.
2. **An app that was never set up can be taken over.** Several apps give the administrator account to the first visitor. Publishing must not be offered for such an app without a gate (V5).
3. **The optional login can be locked by a stranger.** Three wrong passwords for an existing user name lock that name for 300 s, also for the right password (measured). Sessions that already exist keep working.
4. **An app with its own login gets no protection from Oarfish** against password guessing. The proxy has no rate limit.
5. **The login program had several security advisories in 2026**, among them [CVE-2026-137182](https://intel.fencer.dev/CVE-2026-137182) (critical, fixed in 5.2.0) and [CVE-2026-77561](https://intel.fencer.dev/CVE-2026-77561) (fixed in 5.1.0). Whoever ships it has to follow it.
6. **The direct way needs a public IPv4 address.** Many home connections have none (**Assumption** about the market, not measured). The owner wants publishing to work on any connection (2026-12-29), so the design has a second way through a tunnel (V10).
7. **The names of published apps become public.** Each certificate is listed in public certificate logs (**Assumption**, general property of public authorities).

## Context

The owner wants to use some apps from outside the home network, under a domain, without a VPN. [ADR 0012](0012-lan-access-https.md) T-9 and [ADR 0016](0016-tailscale-plugin.md) cover the tailnet only; the vendor's public tunnel was left out there. The apps are rootless Podman containers of the user `oarfish-containers` that publish ports 8080 to 8099 (ADR 0019, 0023). That user cannot open a port below 1024.

## Decisions proposed

### V1. One plugin, two hidden components

The plugin "Veröffentlichen" (id `publish`) installs a reverse proxy (Caddy) and a login program (Tinyauth) as two containers of `oarfish-containers`. It needs the Containers plugin with its engine. The two containers are not in the list of apps and cannot be stopped or removed there; the plugin page shows their state. Both images are pinned by digest. Oarfish itself works without them.

### V2. Ports, router and addresses

- The proxy listens on **8880** (HTTP) and **8943** (HTTPS). Both are outside the range of apps (8080 to 8099) and not 8484. HTTP/3 is off.
- The person forwards on the router: external 80 to 8880, external 443 to 8943. **Oarfish never changes the router** (no UPnP) and writes no firewall rule.
- IPv4 only in the first version. The page warns when the domain has an IPv6 address record.
- **It works with any DNS provider** (owner's goal, 2026-12-29). The person brings a domain or a dynamic-DNS name and points the base name and every name below it at the connection, once, at the provider. The certificates are proven over ports 80 and 443, so **Oarfish needs no access to the DNS and stores no credential of a provider**. It does not update a changing address; the router or the provider does. This is the direct way; V10 covers connections without a public IPv4 address.
- **One base name, one sub-name per app** (`fotos.name.example.org`), and `auth.name.example.org` for the login. The login cookie is set for the base name, so apps on unrelated domains cannot share it (measured: `Domain=` is the parent of the login's host).

### V3. The proxy runs with host networking

This is a fixed exception to ADR 0023 D2, for this one built-in container only; own containers and apps never get it. Measured with rootless Podman 4.9.3 on amd64 (table below):

| Network of the proxy | Sees the client's address | Reaches the apps |
|---|---|---|
| Shared user network with the apps | **No** | Yes, by name, but every app container has to be re-created |
| Own `pasta` network | Yes | **No** (connection refused to the host's address) |
| **Host network** | **Yes** | **Yes**, on loopback |

**Residual risk, named.** A proxy that is taken over reaches every listener on loopback, among them Oarfish's own on 8484, and every other local service. It runs as the unprivileged user of the containers with `no-new-privileges`, and it still needs Oarfish's password to do anything there. **Corrected after the spike PUB0** (see [Result of the spike PUB0](#result-of-the-spike-pub0)): the proxy drops all capabilities, **adds back `net_bind_service` only**, and runs with `no-new-privileges`. With none at all the pinned image does not start: its binary carries the file capability `cap_net_bind_service`, and the kernel refuses to execute it when that capability is not in the bounding set (measured on both cards). The form with the one capability added was run with the pinned image in a cloud container only (amd64, Podman 4.9.3, 2026-12-29); PUB1 checks it on both boards. The first check of this ADR had used a newer image of the proxy, which starts with none. The configuration is written by the worker only, and it can name no upstream but 127.0.0.1 on a port of a published app (8080 to 8099) or of the login.

Rejected: the proxy as a package of the distribution (the same reach on loopback, an old version on one of the two systems, a second privileged port capability); TLS and proxying inside the Oarfish service like ADR 0012 A10 (the process that holds the sign-in would face the internet); a tunnel service of a vendor (a cloud dependency; it stays a candidate for connections without a public address, V9).

### V4. The configuration

Written by the worker from a fixed template, never from text a person typed except the checked names:

```
{
	admin off
	http_port 8880
	https_port 8943
	servers {
		protocols h1 h2
	}
}
(strip_identity) {
	request_header -Remote-User
	request_header -Remote-Name
	request_header -Remote-Email
	request_header -Remote-Groups
}
auth.<base> {
	import strip_identity
	reverse_proxy 127.0.0.1:8478
}
<app with the extra login>.<base> {
	route {
		import strip_identity
		forward_auth 127.0.0.1:8478 {
			uri /api/auth/caddy
			copy_headers Remote-User Remote-Name Remote-Email Remote-Groups
		}
		reverse_proxy 127.0.0.1:<app port>
	}
}
<app with its own login>.<base> {
	import strip_identity
	reverse_proxy 127.0.0.1:<app port>
}
```

`admin off` is required: with host networking the proxy's control port would otherwise listen on the hardware's loopback. A change writes the file, checks it and restarts the container. Certificates come from the proxy's default public authority over ports 80 and 443; its data folder is kept across updates so that no certificate is requested twice. Tests use the authority's staging service.

The login program listens on `127.0.0.1:8478` with: secure cookie on, analytics off, label provider `none`, one user from a file readable by the engine's user only, its database in its own folder.

### V5. Which apps can be published, and with which login

The person chooses per app "nur die Anmeldung der App" or "zusätzlich die Anmeldung davor". The extra login does not work with the phone apps of services such as Navidrome, Jellyfin or Vaultwarden, because they cannot follow a redirect to a login page (**Assumption**, checked per app in PUB4).

A table in the worker fixes the class of each app of the list; an app without an entry cannot be published.

| Class | Rule | Proposal for today's list |
|---|---|---|
| Own login | Either choice. A dialog first: "Ich habe in der App ein Konto angelegt" | jellyfin, navidrome, audiobookshelf, photoprism |
| Own login, open registration | As above, and the dialog says that anyone can create an account | vaultwarden |
| Extra login forced | No choice | excalidraw, uptime-kuma, syncthing, safebucket, own containers |
| Never | Not offered | adguard, pihole (they steer the network), Oarfish itself |

Oarfish's own page is never published; no name, port or template can express it. A new app of the list is "never" until the table names it.

The table rests on general knowledge of the apps. PUB4 confirms each entry on hardware, including what an app needs behind a proxy (some refuse forwarded requests until they are told to trust them).

### V6. The account of the extra login

A user name and password of its own, never the Oarfish password (the root side refuses a match with its verifier, as ADR 0029 H3 proposes), at least 12 characters. The page suggests a name that is not `admin`. The password travels to the worker like a share password (ADR 0020 N-6), is stored only as a bcrypt hash, and is never shown, logged or audited. A second factor of the login program is left to a later step.

### V7. Typed operations

Worker class of the containers (`containers-deploy`), new capability `publish.manage`, every change needs the administration mode. Names are proposals.

| Operation | Arguments | Level |
|---|---|---|
| `publish.status` | none | State |
| `publish.setup` | base name, user name, password | Extra |
| `publish.add` | app id, sub-name, login `app` or `extra` | Extra |
| `publish.change` | app id, login | Extra |
| `publish.remove` | app id | Change |
| `publish.off` | none | Change |

A base name is a checked DNS name, a sub-name a single label of `a-z0-9-`, never `auth`. No request carries a port, an address, a path, an image or a line of configuration. `publish.add` refuses class "never" and `login=app` for a forced class, on the root side.

Removing or updating a published app: removal takes its name out of the proxy first. "Alles abschalten" stops both containers and keeps the settings. Deactivating the plugin does the same. The emergency switch of the plugins also stops publishing: **this differs from ADR 0019 C8**, where containers keep running, because this one is open to the internet.

### V8. The page

One page, few words. Not set up: what it does, the two port forwards to make, the fields base name, user name, password. Set up: a table app, address (to copy), login, state; "App veröffentlichen" opens one dialog (app, sub-name, login) with the warning of its class. A line shows the state of the proxy, the login and the certificate. "Alles abschalten" is always visible. The page claims "reachable from outside" never, unless it was checked from outside, which Oarfish cannot do by itself (contract section 8, point 11).

### V9. Not in this design

Wildcard certificates and DNS challenges, updating DNS records, IPv6, several users or groups of the login, OAuth or LDAP, a second factor, rate limiting, an own relay server (V10), publishing anything that is not an app of Oarfish.

### V10. Two ways in

The page asks which way to use. Everything else (classes of V5, the extra login, the operations of V7) is the same.

| | Direct (V2) | Cloudflare Tunnel |
|---|---|---|
| Works without a public IPv4 address | No | Yes |
| Router | Two forwards | Nothing |
| DNS | Any provider, records set once by the person | The domain must use Cloudflare's name servers; Oarfish sets one record per app |
| Who can read the traffic | Only the hardware and the visitor | Also Cloudflare, which ends TLS |
| Limits | none of a vendor | The free plan [does not allow video streaming](https://developers.cloudflare.com/fundamentals/reference/policies-compliances/delivering-videos-with-cloudflare/), which concerns Jellyfin |
| Stored credential | none | An API token and the tunnel token, readable by root only |

**The tunnel way, all of it in the page** after three steps outside Oarfish that happen once (an account, the domain's name servers, an API token). The person pastes the token. Oarfish then creates the tunnel, sets its rules and the DNS records, removes them again and shows the state, [through the vendor's API](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/get-started/create-remote-tunnel-api/). The connector is one more hidden container, pinned by digest, that only dials out. It hands requests to the proxy on loopback, which keeps the extra login and removes identity headers. The visitor's address arrives in a header that the proxy takes from the connector only.

The token needs "Cloudflare Tunnel: Edit" on the account and "DNS: Edit" on the one zone. **Named risk:** with it, every record of that zone can be changed, mail records included. It passes to the root side like the password of V6, is never shown again, and "Alles abschalten" can delete it. Oarfish removes only records and tunnels it created (ORB-PLG-011). No request of V7 carries an address of the API.

This changes ORB-NET-004 nowhere: Oarfish still works without any cloud service; the tunnel is a choice.

**Later, without a vendor: an own relay server.** A small rented server forwards ports 80 and 443 to the hardware, which dials out to it, and TLS stays on the hardware. Checked in the container with frp 0.72.1 and the PROXY protocol: the sign-in flow worked through the relay, the proxy saw the visitor's address, the certificate was the hardware's own, and a client with a wrong token was refused; plain HTTP needs its own redirect block. It is left out at first because the person has to rent and maintain the server, and setting it up without a shell needs its own design.

## Threats

| Threat | Control | Residual |
|---|---|---|
| Password guessing on the extra login | Lock per user name after 3 failures | A stranger who knows the name keeps it locked; sessions that exist keep working |
| Password guessing on an app's own login | The app's own rules | No limit from Oarfish |
| First visitor takes over a new app | Classes of V5 and the dialog | The person confirms wrongly |
| Forged identity headers | Removed on every name (measured) | none known |
| Flaw in proxy, login or app | Pinned versions, unprivileged user | A public flaw is reachable from anywhere until an Oarfish release |
| Proxy taken over reaches loopback | V3 | Sign-in attempts against Oarfish on loopback |
| Port of an app reached directly | The router forwards 80 and 443 only | A router that lets IPv6 in exposes app ports without the extra login |
| Flood from the internet | none | The Zero 2 W can be made unusable |
| The API token is read | Root-only file, one zone, never shown again | Root on the hardware, or a copy of the card, can change the zone's DNS |
| Unknown host name | No certificate, handshake fails (measured) | The address itself is visible to scanners |

## What was checked

In a cloud container on 2026-12-29 (amd64, Ubuntu 24.04, Podman 4.9.3 rootless, Caddy 2.11, Tinyauth 5.2.0 built from the source of that tag, **local test certificates, no internet exposure**):

| Check | Result |
|---|---|
| Browser without login on a protected name | 302 to the login, with the way back in the address |
| Other client without login | 401 |
| Sign in, then open the app | 200, the app sees the user name |
| `Remote-User` sent by the client, with and without login | Removed |
| Plain HTTP | 308 to HTTPS |
| Unknown name | TLS handshake fails |
| Sign out, then the old cookie | 401 |
| Three wrong passwords for the user | 429, also for the right password; an existing session still works |
| Publishing port 443 as the unprivileged user | Refused |
| Resident memory | proxy about 45 MB, login about 34 MB (amd64) |

**Not checked:** anything of the Cloudflare way (it needs an account), arm64 and both boards, Podman 5.x (the versions on the boards), a public certificate, a router, a phone app, the ufw rules of the Ubuntu card, memory on the Zero 2 W, the released images themselves (the image host was not reachable; both digests exist with an arm64 build). Both boards, arm64, Podman 5.x, the ufw state and the pinned images are now checked in [Result of the spike PUB0](#result-of-the-spike-pub0).

## Result of the spike PUB0

Measured on 2026-12-29 on both reference cards inside the home network; nothing was reachable from the internet, and no router or firewall rule was touched. Setup per card: a throwaway unprivileged user with its own subordinate id range of 65536 ids and lingering; rootless Podman with the two images of V1 pulled by their pinned digests on arm64; the configuration of V4 with `local_certs` added to the global block, base name `home.example.org`, resolved with `curl --resolve`; the proxy with host network, the engine's default capabilities and `no-new-privileges` (see the correction in V3); the login published on loopback only, with secure cookie on, analytics off, label provider `none` and one throwaway user; and a stand-in app — a second container of the same pinned proxy image, no third image — published on loopback port 8099, answering with the headers it received. The client was the other card. Everything was removed afterwards and compared against the before-state.

### Pi OS card (Zero 2 W, Raspberry Pi OS 13, Podman 5.4.2)

| Check | Result | Not checked |
|---|---|---|
| Browser without login on a protected name | 302 to the login, with the way back in the address | |
| Other client without login | 401 | |
| Sign in, then the app | 200, the app sees the user name | |
| `Remote-User` sent by the client | Never reaches the app: removed without login; with login the app sees the authenticated name, not the sent one; removed also on the name without the extra login | |
| Plain HTTP | 308; `Location` is `https://<name>/` without the port, correct once the router maps external 443 to 8943 (V2) | following the redirect (no router in the spike) |
| Unknown host name | TLS handshake fails, no page | |
| Sign out, then the old cookie | 401 | |
| Three wrong passwords | each wrong attempt 401; the next attempt, also with the right password, 429; an existing session keeps working (200) | the exact lock duration (consistent with the 300 s default; attempts during the lock stay refused) |
| Listeners | proxy on 8880 and 8943 on all addresses, login and app on loopback only, no control port anywhere | |
| Address the proxy sees | the client card's own address, passed on as `X-Forwarded-For`; the app sees the connection from the card's own LAN address (engine address translation), not from 127.0.0.1 | |
| Proxy with all capabilities dropped | does not start: the exec of the proxy binary is refused (it carries the file capability `cap_net_bind_service`); with `no-new-privileges` alone it runs — see the correction in V3 | all dropped with `net_bind_service` added back (PUB1) |
| ufw | not present on this system | |
| Memory | proxy about 10 MB, login about 6 MB, stand-in app about 7 MB; all processes of the throwaway user about 103 MB; available memory 195 MB before and 168 MB with all three running | memory under load |
| Images, pull and start | images 61 MB and 44.2 MB; pull 27 s in total; each container answers 1 to 4 s after start | |
| After a reboot | the containers do **not** come back: restart policy and lingering leave the user manager running but start no container; manual start works and the stack answers as before. The engine user's own app containers were listening again after the reboot (see below the tables) | |
| Removal | user, containers, images, subordinate ids, lingering and all files removed; listeners, users and packages match the before-state | |

### Ubuntu card (Pi 5, Ubuntu 26.04, Podman 5.7.0)

| Check | Result | Not checked |
|---|---|---|
| Browser without login on a protected name | 302 to the login, with the way back in the address | |
| Other client without login | 401 | |
| Sign in, then the app | 200, the app sees the user name | |
| `Remote-User` sent by the client | Never reaches the app, in all variants as on the Pi OS card | |
| Plain HTTP | 308 as on the Pi OS card | following the redirect (no router in the spike) |
| Unknown host name | TLS handshake fails, no page | |
| Sign out, then the old cookie | 401 | |
| Three wrong passwords | as on the Pi OS card: 401 per wrong attempt, then 429 also for the right password; an existing session keeps working | the exact lock duration |
| Listeners | as on the Pi OS card: 8880/8943 on all addresses, login and app on loopback only, no control port | |
| Address the proxy sees | as on the Pi OS card | |
| Proxy with all capabilities dropped | does not start, same cause as on the Pi OS card — see the correction in V3 | all dropped with `net_bind_service` added back (PUB1) |
| ufw | **inactive**; 8880 and 8943 reachable from the other card with it inactive; no rule changed | reachability with ufw active (no rule change allowed) |
| Memory | proxy about 13 MB, login about 8 MB, stand-in app about 10 MB; all processes of the throwaway user about 182 MB — the same images show notably higher resident memory on this card; available 3388 MB before and 3330 MB with all three running | memory under load |
| Images, pull and start | images 61 MB and 44.2 MB; pull 8 s in total; each container answers 1 to 4 s after start | |
| After a reboot | as on the Pi OS card: the containers do **not** come back, manual start works; the engine user's own app containers were listening again after the reboot (see below the tables) | |
| Removal | everything of the spike removed and verified against the before-state; the engine user's own app containers, which the approved reboot had started although they were stopped before, were left running (owner's decision) | |

**Start after a reboot needs no new mechanism.** Oarfish's apps come back because the engine user's `podman-restart.service` is enabled and starts every container with the restart policy `always` ([ADR 0019](0019-containers-plugin.md), device test of G10.1). The spike did not enable that unit for its throwaway user. PUB1 uses the same unit for the two containers and checks it on both boards. The same unit also starts a container that a person had stopped ([ADR 0023](0023-app-list-and-own-containers.md), result of AP1); that is why stopped apps were running after the reboot, and it has to be considered for "Alles abschalten" (V7).

Not checked on both cards: a public certificate, router forwarding, anything reachable from the internet, the tunnel way of V10, phone apps, IPv6, HTTP/3, rate limiting, a real app of the catalogue instead of the stand-in, long-run stability, memory under load, the AppArmor audit on the Ubuntu card.

## Build plan

| Step | Content | Accepted when |
|---|---|---|
| PUB0 | Spike on both boards inside the home network with local certificates: V3 with Podman 5, the two ports, ufw, start after a reboot, memory, removal | Every assumption about the boards has a result; the boards are as before |
| PUB1 | Root side: template, table of classes, containers, operations, one catalogue version | Unit tests for every refusal of V5 and V7; nothing to click yet |
| PUB2 | Plugin, page, service | The flows of V8 on both boards, still not exposed |
| PUB3 | The tunnel way of V10 with a test domain at home | Publish, use and remove without a shell; nothing left in the zone |
| PUB4 | Real test of the direct way with router forwarding: staging certificates first, then real ones; a phone on mobile data; each app of V5 | The owner at home; the list of apps with their class is confirmed |

## Questions for the owner

| No. | Question | Recommendation |
|---|---|---|
| Q1 | In which release? | `0.2.0` or later, not before the MVP |
| Q2 | Accept that a proxy with host networking reaches loopback (V3)? | Yes, with the limits of V3 |
| Q3 | Take the classes of V5, in particular AdGuard and Pi-hole never? | Yes |
| Q4 | How are security fixes of the two components shipped? With an Oarfish release, or through the signed app list? | With a release in the first version: the list has no place for hidden entries, and older Oarfish versions refuse a list with unknown members |
| Q5 | Does your connection have a public IPv4 address? | Only decides where the direct way can be tested (PUB4) |
| Q6 | Is Cloudflare acceptable as the tunnel of the first version, with the limits of V10? | **Decided: yes** (owner, 2026-12-29). The first version has two ways: direct and Cloudflare Tunnel |

## Kurzfassung (Deutsch)

1. Ein Plugin „Veröffentlichen“ macht ausgewählte Apps unter deiner Domain aus dem Internet erreichbar. Proxy und Anmeldung bringt es mit, in der App-Liste tauchen sie nicht auf.
2. Du leitest am Router zwei Ports weiter (80 und 443). Oarfish ändert den Router nie.
3. Pro App wählst du: nur die Anmeldung der App, oder zusätzlich eine Anmeldung davor. Handy-Apps vertragen meist nur die erste.
4. Oarfish selbst wird nie veröffentlicht, AdGuard und Pi-hole auch nicht.
5. Risiken: Eine frisch installierte App kann von Fremden übernommen werden, deshalb die Rückfrage. Die Anmeldung davor lässt sich von Fremden für fünf Minuten sperren.
6. Zwei Wege: direkt über den Router (braucht eine öffentliche IPv4-Adresse) oder über einen Cloudflare-Tunnel (geht an jedem Anschluss, aber Cloudflare kann mitlesen).
