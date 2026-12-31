# ADR 0030: Publishing apps on the internet (plugin "Veröffentlichen")

- Status: **Accepted** (2026-12-29, D-C183). The plan is accepted and is built step by step (the build plan below): PUB0 and PUB1 are done, PUB2 (plugin, page, service) is built, unit-tested and board-checked (the reload of D-C185 on both cards), the flows of V8 on real hardware are open (see the results below). Nothing is Verified yet, and no requirement of the specification is changed. The release is `v0.2.0` (Q1); the questions at the end without "Decided" are open.
- Builds on [ADR 0012](0012-lan-access-https.md), [ADR 0015](0015-plugin-system.md), [ADR 0019](0019-containers-plugin.md), [ADR 0023](0023-app-list-and-own-containers.md). Related: ORB-SEC-010, -012, ORB-PLG-005, -012, ORB-NET-004, -005.

## Read this first: findings and risks

1. **This is the first function that lets strangers on the internet reach the hardware.** Until now every listener of Oarfish refuses foreign sources (ADR 0012 N1) and no document allows publishing. Accepting this ADR changes the baseline and needs new requirements in the specification.
2. **An app that was never set up can be taken over.** Several apps give the administrator account to the first visitor. Publishing must not be offered for such an app without a gate (V5).
3. **The optional login can be locked by a stranger.** Wrong passwords for an existing user name lock that name for 300 s, also for the right password (measured with the default of three; the design uses five, V6). Sessions that already exist keep working.
4. **An app with its own login gets no protection from Oarfish** against password guessing. The proxy has no rate limit.
5. **The login program had several security advisories in 2026**, among them [CVE-2026-137182](https://intel.fencer.dev/CVE-2026-137182) (critical, fixed in 5.2.0) and [CVE-2026-77561](https://intel.fencer.dev/CVE-2026-77561) (fixed in 5.1.0). Whoever ships it has to follow it.
6. **The direct way needs a public IPv4 address.** Many home connections have none (**Assumption** about the market, not measured). The owner wants publishing to work on any connection (2026-12-29), so the design has a second way through a tunnel (V10).
7. **The names of published apps become public.** Each certificate is listed in public certificate logs (**Assumption**, general property of public authorities).

8. **A publication must never outlive its app.** The proxy forwards to a port. Ports of apps are handed out again, so a name could lead to another, unprotected program (measured with a stand-in). V11 ties a name to its app.
9. **A stopped container starts again after a reboot** (`podman-restart.service`, [ADR 0023](0023-app-list-and-own-containers.md)). "Off" must therefore remove the containers, not stop them (V11).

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
- **The base name is one that is used for nothing else** (`home.example.org`, or a dynamic-DNS name), because the browser sends the login cookie to every name below it, also to a website hosted elsewhere. The page says so. The tunnel way has a narrower rule (V10).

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

`admin off` is required: with host networking the proxy's control port would otherwise listen on the hardware's loopback. A change is applied as V11 says. Certificates come from the proxy's default public authority over ports 80 and 443; its data folder is kept across updates so that no certificate is requested twice. Tests use the authority's staging service.

The login program listens on `127.0.0.1:8478` with: secure cookie on, analytics off, label provider `none`, one user from a file readable by the engine's user only, its database in its own folder.

### V5. Which apps can be published, and with which login

The person chooses per app "nur die Anmeldung der App" or "zusätzlich die Anmeldung davor". The extra login does not work with the phone apps of services such as Navidrome, Jellyfin or Vaultwarden, because they cannot follow a redirect to a login page (**Assumption**, checked per app in PUB4).

A table in the worker fixes the class of each app of the list; an app without an entry cannot be published.

| Class | Rule | Proposal for today's list |
|---|---|---|
| Own login | The extra login is preselected and can be switched off. A dialog first: "Ich habe in der App ein Konto angelegt" | jellyfin, navidrome, audiobookshelf, photoprism, paperless-ngx, immich, librechat |
| Own login, open registration | As above, and the dialog says that anyone can create an account | vaultwarden |
| Extra login forced | No choice | excalidraw, uptime-kuma, syncthing, safebucket, own containers |
| Never | Not offered | adguard, pihole (they steer the network), home-assistant until PUB4 has settled its proxy setting, Oarfish itself |

**Amendment D-C182 (2026-12-29):** LibreChat moves from "Extra login forced" to "Own login" because Oarfish creates the first account during setup and public registration is disabled (ADR 0019 A28). Unlike the other apps in the Own-login row, its publishing dialog must name the account Oarfish created instead of asking for a manual account creation. This publishing flow is not implemented or verified here; PUB4 stays open.

Oarfish's own page is never published; no name, port or template can express it. A new app of the list is "never" until the table names it.

Home Assistant answers a proxy only after its own configuration names it as trusted, and the address it sees differs per hardware (PUB0: the card's own network address, not 127.0.0.1). How Oarfish sets that is settled in PUB4; until then it is "never". The table rests on general knowledge of the apps. PUB4 confirms each entry on hardware, including what an app needs behind a proxy (some refuse forwarded requests until they are told to trust them).

### V6. The account of the extra login

A user name and password of its own, never the Oarfish password (the root side refuses a match with its verifier, as ADR 0029 H3 proposes), at least 12 characters. The page suggests a name that is not `admin`. The password travels to the worker like a share password (ADR 0020 N-6), is stored only as a bcrypt hash, and is never shown, logged or audited. A second factor (a code from an authenticator app, which the login program offers) is part of the first version, optional, with the pattern of [ADR 0024](0024-two-factor-login.md) (Q7). Checked in PUB1, see the result section below; `publish.setup` gets what it needs (the `second` flag and the one-time provisioning URI).

Settings of the login program: 5 wrong attempts lock a name for 300 s; a session lasts 7 days (its default is 1 day); sessions are kept on disk. The page has "Sperre aufheben", which stops and starts the login program: the lock is gone and sessions stay (both measured).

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
| `publish.on` | none | Change |
| `publish.unlock` | none | Change |
| `publish.update` | none | Change |

A base name is a checked DNS name, a sub-name a single label of `a-z0-9-`, never `auth`. No request carries a port, an address, a path, an image or a line of configuration. `publish.add` refuses class "never" and `login=app` for a forced class, on the root side.

"Alles abschalten" **removes** the containers and keeps settings, certificates and accounts (V11). The record keeps an **off flag** (review of PUB1, D-C187): while off, no operation starts either container and no name comes back — add, change, remove, unlock and update refuse with `publish_off`, and the paths that follow an app's container only keep the record. `publish.on` switches publishing on again from the kept record and the live state; it is idempotent and fails back to off. Deactivating the plugin does the same as "Alles abschalten". The emergency switch of the plugins also stops publishing: **this differs from ADR 0019 C8**, where containers keep running, because this one is open to the internet. Removing the engine or the containers plugin switches publishing off first and is blocked when that fails; uninstalling Oarfish removes the two containers (install.sh); deactivating the publishing plugin itself does the same once that plugin exists (PUB2). **Where the engine is already gone there is no container either** (second review of PUB1, D-C189): `publish.off` then marks the record off and succeeds without running any engine command, so the removal of the engine entry and of the containers plugin is not blocked for ever; every other operation still refuses with `publish_engine_missing`.

### V8. The page

One page, few words. Not set up: what it does, the two port forwards to make, the fields base name, user name, password. Set up: a table app, address (to copy), login, state; "App veröffentlichen" opens one dialog (app, sub-name, login) with the warning of its class. A line shows the state of the proxy, the login and the certificate with its expiry date; warnings for a pending security update, a lock and an open cleanup at the vendor. "Alles abschalten" is always visible. The page claims "reachable from outside" never, unless it was checked from outside, which Oarfish cannot do by itself (contract section 8, point 11).

### V9. Not in this design

Wildcard certificates and DNS challenges, updating DNS records, IPv6, several users or groups of the login, OAuth or LDAP, rate limiting, an own relay server (V10), publishing anything that is not an app of Oarfish.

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

**The tunnel way, all of it in the page** after three steps outside Oarfish that happen once (an account, the domain's name servers, an API token). The person pastes the token. Oarfish then creates the tunnel, sets its rules and the DNS records, removes them again and shows the state, [through the vendor's API](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/get-started/create-remote-tunnel-api/). The connector is one more hidden container, pinned by digest, that only dials out, with its own automatic update switched off. It hands requests to the proxy on loopback, which keeps the extra login and removes identity headers.

**The proxy in this way** listens on `127.0.0.1:8881` only, with no certificates and **nothing on 8880 or 8943**, so there is no second way past the tunnel. It trusts forwarded headers from 127.0.0.1 only, takes the visitor's address from `Cf-Connecting-Ip` and passes it on (`header_up X-Forwarded-For {client_ip}` for each app). Checked in a cloud container with a simulated connector: the redirect to the login uses `https`, the cookie is secure and set for the zone, the app sees the visitor's address.

**Names are one level below the zone** (`fotos.example.org`), because the vendor's free certificate [covers no deeper names](https://developers.cloudflare.com/ssl/edge-certificates/universal-ssl/limitations). The login cookie therefore goes to every name of the zone, so the page recommends a domain used for nothing else. A dynamic-DNS name cannot be used here.

**Uploads are limited to 100 MB per request** on the free plan ([source](https://developers.cloudflare.com/support/troubleshooting/http-status-codes/4xx-client-error/error-413)), which concerns large photos and videos in Immich or Paperless-ngx. The dialog says so.

The token needs "Cloudflare Tunnel: Edit" on the account and "DNS: Edit" on the one zone. **Named risk:** with it, every record of that zone can be changed, mail records included. It passes to the root side like the password of V6, is never shown again, and "Alles abschalten" can delete it. Oarfish removes only records and tunnels it created (ORB-PLG-011). No request of V7 carries an address of the API.

This changes ORB-NET-004 nowhere: Oarfish still works without any cloud service; the tunnel is a choice.

**Later, without a vendor: an own relay server.** A small rented server forwards ports 80 and 443 to the hardware, which dials out to it, and TLS stays on the hardware. Checked in the container with frp 0.72.1 and the PROXY protocol: the sign-in flow worked through the relay, the proxy saw the visitor's address, the certificate was the hardware's own, and a client with a wrong token was refused; plain HTTP needs its own redirect block. It is left out at first because the person has to rent and maintain the server, and setting it up without a shell needs its own design.

### V11. Staying closed when something goes wrong

The rule for every case: **when in doubt, a name answers nothing rather than something unprotected.**

| Case | Rule |
|---|---|
| An app is removed, replaced, moved to another port or stopped | The same root-side operation takes the name out of the proxy first. A name is bound to the app, not to a port number; it is written again only after the worker has seen that app's container on that port. A port of a published app is not handed to another one |
| "Alles abschalten", deactivating the plugin, the emergency switch, removing the Containers plugin or the engine, uninstalling Oarfish | The containers are **removed**, so that no reboot brings them back, and the record keeps an off flag so that no app change starts them again (review of PUB1, D-C187); `publish.on` switches on again. Removing the engine or the containers plugin is blocked when the off fails — except when the engine is already gone: there is no container then, `publish.off` marks the record off and succeeds (second review of PUB1, D-C189). Deactivating the publishing plugin itself follows with PUB2, when the plugin exists. It works without any connection to the internet or to a vendor; records and tunnel of V10 are deleted afterwards and the page says when that is still open |
| Reboot | The same `podman-restart.service` as for the apps starts the containers (restart policy `always`). The proxy starts with its last checked configuration. A change of how stopped containers start must keep this |
| A change of the configuration | Write beside the old file **for the engine's user** (a root-owned file is unreadable for the rootless container, review of PUB1), check the new file with `caddy validate` **before** the swap, swap, stop and start, check that the proxy answers (with a bounded wait of up to 15 tries, D-C188), otherwise put the old file back. **Never `podman restart`**: with published ports it can fail and leave the container stopped ([ADR 0019](0019-containers-plugin.md) A15; seen again in the cloud container). Start is retried. When a name must go out (before a container change, `publish.remove`, a login change towards more protection) and the apply fails, or the record or the container list cannot be read, the proxy is **removed** instead — no name keeps being served (review of PUB1, D-C187). **Every early return of the apply on such a path removes the proxy, including a failed record write and a failed folder step, and a container list that cannot be read answers "unknown", which never counts as absent** (second review of PUB1, D-C189). An absent proxy is not started by the name-follows-app paths. A reload without an interruption over a private control socket was examined in PUB1 (it works, see the result section) and is decided for PUB2 (Q8, D-C185): the proxy is stopped when a reload fails while a name is removed |
| The login program is down | Protected names answer 502 (measured). Nothing is let through |
| Update of the two or three components | No silent update. The status compares the running images with the ones the version of Oarfish names; the page and the dashboard warn, one button updates: download first, replace, check, go back on failure. Until the person clicks, a known flaw stays reachable |
| Update of Oarfish | `publish.status` and `publish.off` keep working across versions. Components are not rolled back after a successful update ([ADR 0010](0010-current.md)) |
| Restore from a backup, or a copied card | Publishing is off afterwards and is switched on by hand |
| Certificates (direct way) | One public authority, Let's Encrypt. Before the first request: the names resolve, no IPv6 address record, the clock is synchronised, and a first certificate from the staging service succeeds. Limits of the authority ([source](https://letsencrypt.org/docs/rate-limits/)): 5 failed checks per name and hour, 5 identical certificates per week. The data folder survives updates and "off". The page shows each expiry date and warns below 14 days |
| Little memory | Setup is refused below a free memory that PUB1 fixes by measurement on the Zero 2 W. The containers get a higher out-of-memory score than Oarfish, so that Oarfish survives. Memory limits only where the kernel offers them ([ADR 0019](0019-containers-plugin.md), finding 1) |
| Wear and secrets in logs | No access log; error logs capped like those of the apps; no token, password or cookie in a log or in the audit. Every operation of V7 is audited |

## Threats

| Threat | Control | Residual |
|---|---|---|
| Password guessing on the extra login | Lock per user name after 5 failures; optional second factor | A stranger who knows the name keeps it locked; sessions that exist keep working |
| Password guessing on an app's own login | The app's own rules | No limit from Oarfish |
| First visitor takes over a new app | Classes of V5 and the dialog | The person confirms wrongly |
| Forged identity headers | Removed on every name (measured) | none known |
| Flaw in proxy, login or app | Pinned versions, unprivileged user | A public flaw is reachable from anywhere until an Oarfish release |
| Proxy taken over reaches loopback | V3 | Sign-in attempts against Oarfish on loopback |
| Port of an app reached directly | The router forwards 80 and 443 only | A router that lets IPv6 in exposes app ports without the extra login |
| Flood from the internet | none | The Zero 2 W can be made unusable |
| The API token is read | Root-only file, one zone, never shown again | Root on the hardware, or a copy of the card, can change the zone's DNS |
| A name outlives its app and leads to another program | Bound to the app, not the port (V11) | A local program that takes the port of a crashed app |
| A reboot brings publishing back after "off" | "Off" removes the containers | none known |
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

### Second round: failure cases

Same kind of cloud container, 2026-12-29, pinned proxy image 2.11.4:

| Check | Result |
|---|---|
| Proxy with all capabilities dropped and `net_bind_service` added | Starts and works (without the one capability it does not) |
| Sessions after stop and start of the login program | Kept |
| `podman restart` of the login program after traffic | Failed once ("address already in use") and left it stopped; stop, then start with retry, worked |
| Lock, then stop and start | Lock gone |
| 400 sign-ins with unknown names, then the real user | 200: no global lock |
| Login program stopped, protected name | 502 |
| Another program on the app's port | **Served under the app's name**: the reason for V11 |
| Simulated connector of V10 on loopback | See V10 |

## Result of PUB1

Built on the branch `pub1-root` against `feature/publishing` (D-C183): the root side of V1 to V7 and V11 in the broker and the worker, one catalogue version (38), and unit tests for every refusal of V5/V6/V7 and every row of V11. Measured on 2026-12-29 on both reference cards inside the home network, with the configuration exactly as the worker generates it: a test binary of the worker wrote the configuration file, the argv and the login environment on the card itself; the only hand-made addition is `local_certs` in the global block, as in PUB0, because no public name exists in this gate. Setup per card: a throwaway unprivileged user with subordinate ids, lingering and `podman-restart.service` enabled; rootless Podman with the two images pulled by their pinned digests; a stand-in app (a second container of the pinned proxy image, answering with the headers it received) and a real app of the list (the lightest entry, run with the image the list pins) on loopback ports inside the publish range. Nothing was reachable from the internet; no router, firewall or network setting was touched; the installed system, its services and its user with its containers were not touched. Everything made was removed afterwards and compared against the before-state (listeners, users, packages, running services, subordinate ids, lingering): identical on both cards.

### Corrections and findings

1. **The validate step of V11 could not have worked as first written.** The pinned proxy image has no entrypoint (its Cmd is the run command), so an argv that appends `validate` after the image name makes the runtime look for a program called `validate`; the board check failed with exactly that error. The worker now names the binary itself, and the validate run answers "Valid configuration" on both cards with all capabilities dropped plus the one. The unit tests mock the runner and could not see this; the board check caught it. The design of V11 is unchanged, the first implementation of its validate row was wrong and is corrected here.
2. **The reload question of V11 is answered: yes, it works.** Examined on both cards with a throwaway container of the pinned proxy image: an admin socket as a unix socket in the proxy's data folder (which only the engine's user can read; no TCP listener appears) with the same capability form as the proxy. 60 of 60 requests answered 200 during the reload on both cards, and the new configuration was served after it. By contrast the specified stop and start interrupts: back to the first 200 after 4476 ms on the Zero 2 W and 1078 ms on the Pi 5; in the window 7 of 120 requests failed on the Zero 2 W (the connection fails, nothing is served unprotected). PUB1 keeps the specified stop and start; amending V4 and V11 to reload over the private socket is decided as Q8 (D-C185) and implemented in PUB2, with the proxy stopped when a reload fails while a name is removed.
3. **The free-memory minimum of V11 is measured: 128 MB stands.** On the Zero 2 W the available memory went from 201 MB before the stack to 190 MB idle with proxy, login, stand-in and the real app running, and to 181 MB at the lowest under load (four parallel authenticated request loops for 15 s); the proxy peaked at about 13 MB in its cgroup (about 24 MB host-side with the certificate cache), the login at about 3 MB. The threshold refuses setup only below 128 MB free, which leaves at least about 100 MB for Oarfish and the apps after the stack starts; on the reference card setup is allowed. The memory limits of the two containers are ceilings, not reservations, and their higher out-of-memory score lets them die before Oarfish.
4. **The second factor of V6 is checked end to end.** Setup writes the users file as the worker generates it (name, bcrypt hash, TOTP secret; 0600, in the login's own folder); the provisioning URI is returned once in the answer of `publish.setup` and is never recorded, logged or audited. Sign-in works through the proxy: password, then the code from the authenticator app, then the protected name answers 200. A wrong code answers 401; after five wrong codes the login stage itself answers 429 (the lock of V6), and an existing session keeps working during the lock (200). The lock is in memory: a stop and start of the login program clears it while sessions stay, re-measured on the card as V6 says. Sessions are kept on disk as V6 says: on the Pi 5 a session survived a full reboot (200 with the pre-reboot cookie). What the page of PUB2 needs is thereby fixed: the provisioning URI from the setup answer (shown once), the `second` flag of the record for the status, and "Sperre aufheben" as `publish.unlock`. One open point was recorded and is now decided: no operation of V7 switches the second factor on or off after the setup (the record carries the flag, `publish.setup` refuses when something is set up already) — decided as Q9 (D-C186): PUB2 adds the switch with the password and in admin mode.
5. **The capability form of the gate is measured on both containers.** Both hidden containers run with all capabilities dropped plus `net_bind_service` only (the process inside shows exactly that one effective capability), `no-new-privileges`, their memory and log limits, the higher out-of-memory score, restart policy `always` and the label that hides them from the app list; the proxy with host networking, the login published on loopback only. Listeners on both cards exactly as V2/V4 name them: the proxy on 8880 and 8943 on all addresses, the login and the apps on loopback only, no control port anywhere.
6. **Further rows of V11 measured on both cards.** "Off" (the worker removes both containers with `rm --force --ignore`) survives a reboot: nothing of the publishing stack comes back, while the test apps come back as normal apps do. The reboot row: with `podman-restart.service` enabled, all containers come back after a reboot and the proxy serves its last checked configuration. The login down: protected names answer 502, nothing is let through. A client-sent `Remote-User` never reaches an app (removed on every name). Plain HTTP answers 308; an unknown name fails the TLS handshake. The name follows the app, not the port: the configuration names only apps whose containers the worker sees running.
7. **One dependency decision is recorded outside this ADR.** The bcrypt hash of V6 is computed in the worker (D-C184); `golang.org/x/crypto/bcrypt` joins the import whitelist of the worker only, recorded as amendment A25 of [ADR 0009](0009-local-access-control-and-audit.md), with the architecture test and the licence notices updated in the same change.
8. **The review of the PUB1 pull request found eight defects, all fixed in the same pull request (D-C187).** (1) "Off" did not stay off: the record had no off state, and the name-follows-app paths started the proxy again after any app change — the record now keeps an off flag, the changing operations refuse with `publish_off`, and `publish.on` switches on again (V7). (2) A failed apply left the name published — every path that takes a name out now fails closed and removes the proxy (V11). (3) The configuration file was root-owned and unreadable for the rootless container — it is written for the engine's user now; the first board checks hid this because the test binary ran as that user, and they are repeated with the binary running as root. (4) `publish.unlock` could not work — the engine refuses a run whose name is in use; every run removes a leftover first. (5) The update check never matched — the engine lists pinned images without the tag; it compares by digest now, with the real engine form in the test. (6) The V11 rows for removing the engine, the containers plugin and uninstalling Oarfish had no code — hooks now switch publishing off first (blocked when that fails), and uninstall removes the containers; deactivating the publishing plugin itself is PUB2, when the plugin exists, and says so here instead of claiming it. (7) The validate happened after the swap — it happens before now. (8) `publish.off` works even when the record cannot be read; `publish.status` then answers the live components and guesses nothing. The claims of the findings above are corrected where the review contradicted them: finding 6 said "off survives a reboot", which was true for the reboot itself but not for app changes.
9. **The review checks were repeated on both cards with the ownership of an installed system, and they found one more defect (D-C188).** The test binary ran as root and started every container as the throwaway user, so the files are owned as on an installed system. Proven on both cards: the configuration file, the login environment and the users file belong to the engine's user with mode 0600 ((3) above); the engine lists both pinned images as `repository@sha256:…` without the tag (Podman 5.4.2 and 5.7.0, the form (5) compares by digest), the status says `pinned`, and `publish.update` replaces nothing — both containers keep their ids; a remove whose new configuration cannot be written answers `publish_failed` and the proxy is removed ((2), fail-closed, with the old file untouched and the login still running), and the recovery publishes again; the name follows its app out and back across stop and start, and a removed app loses its binding; the login locks after five wrong passwords (the sixth answers 429), `publish.unlock` starts it again with a new container id and the lock is gone ((4)); "off" removes both containers, an app start while off starts nothing, the changing operations refuse with `publish_off`, and after a reboot nothing of publishing comes back while the test app comes back as normal apps do ((1)); `publish.on` brings both containers and the name back; with an unreadable record, `publish.off` still removes both containers and `publish.status` answers the live components and guesses no setup ((8)). **The new defect:** the answer check after a start asked once, and a fresh container needs seconds before it listens — measured on both cards, the login needed about 2 to 6 seconds (up to six on the Zero 2 W) and the proxy about 2, so `publish.setup`, `publish.on`, `publish.unlock` and `publish.update` failed spuriously on slow hardware. The check now retries up to 15 times with the pause of the host (about half a minute bounded, D-C188); `publish.on` then succeeded on the Zero 2 W with the single ask of the production check. **What the review checks could not prove on the cards:** answers over HTTPS and certificates need the router forward of V2 (PUB4) — the authority refuses the example name, so TLS failed for every host and the HTTP port only redirected (host-agnostic, Location without the port, as the spike measured); name checks therefore read the configuration file, not HTTP answers. The hooks of (6) (engine and plugin removal, uninstall) are not tested on the cards, because that would touch the installed system; they are covered by unit and installer tests and are proven with a dev release later. The 308 of finding 6 was measured in the spike with local certificates; without them no name answers over HTTPS at all, which PUB4 re-proves with the router forward.
10. **The second review of the PUB1 pull request found three more defects, all fixed in the same pull request (D-C189); no board check was needed.** A fourth defect was found while verifying the fixes and fixed with the owner's decision in the same pull request (item 4 below). (1) A removed name could stay served: the apply returned early on a fail-closed path — a failed record write, a failed folder step, a container list that could not be read — after it had written the record but before the configuration was applied, so the record said removed while the proxy still served the name. Every early return of the apply on a fail-closed path now removes the proxy, and the presence check answers "unknown" when the list cannot be read; unknown never counts as absent, so the proxy is not kept on a guess (V11). (2) The hooks of finding 9 were claimed as "covered by unit and installer tests" before the tests existed — the review found none. Named tests now exist for each row: engine removal, deactivating, removing and purging the containers plugin, and the emergency switch in the broker (`TestPublishHookEngineRemove`, `TestPublishHookPluginDeactivate`, `TestPublishHookPluginRemovePurge`, `TestPublishHookEmergencySwitch`), and the uninstall hook in the installer suite (removal as the engine user, a failing removal that warns, and both guards: no engine user, no engine program). The claim of finding 9 is true now. (3) With the engine already removed outside Oarfish, `publish.off` failed and with it the removal of the engine entry and of the containers plugin stayed blocked for ever. Where there is no engine there is no container: `publish.off` marks the record off and succeeds without an engine command (V7, V11); every other operation still refuses with `publish_engine_missing`. The fail-closed paths of (1) and the off without an engine of (3) are proven by unit tests with a mocked runner; like the hooks of (2), they are proven on an installed system with a dev release later. (4) **Found while verifying (1), pre-existing from the first round, fixed with the owner's decision in the same pull request:** the worker answers a publish operation with raw words of the container list and of the image pull that the closed set of the broker did not hold — `engine_output_invalid` and the eight words of the pull (`image_rate_limited`, `not_enough_space`, `image_arch_mismatch`, `image_login_failed`, `image_not_found`, `registry_tls`, `registry_unreachable`, `image_auth_required`) — so the broker answered `result_invalid` instead of the refusal. The set is completed with the nine words (D-C189 item 4), one named subtest per word; it stays closed, an unknown word is still refused. Fail-closed held throughout: the operation failed, only the word was wrong.

## Result of PUB2

Built on the branch `pub2-page` against `feature/publishing` (D-C183, owner decisions D-C193 to D-C196): the plugin `publish` with the capability `publish.manage`, its entry in the broker's table and the off-hooks of V11; the service with the routes `/api/v1/plugins/publish` (session, CSRF, administration mode and audit as everywhere); the compiled page of V8 with the dashboard card and a scenario mode (`?mock=publish-…`) for every state; the followed operations (D-C194); the confirmation of the second factor with one verified code (D-C195) and its later switch with the password (D-C186, D-C196); and the reload over the private unix socket of D-C185 in the worker, with the proxy stopped when a reload fails while a name is removed (V11). One catalogue version (39). Nothing was installed on a board and nothing was reachable from the internet; no router, firewall or network setting was touched.

What ran: the unit tests of the broker, the worker (run under Linux in CI, green; compile-checked locally), the service, the broker client, the plugin and the audit — named tests for every refusal of V5 to V7 and D-C186/D-C195, for every row of V11 including the reload paths (reload under traffic, removed name, failed reload stops the proxy, fail-closed before and after the swap), for the followed operations and their audit, and for the hooks (deactivating, removing and purging the plugin); the installer suite (396 checks, among them the uninstall hook); the frontend tests (1051, every scenario state once) and the build without the scenario mode. The scenario mode was rendered in a real browser (headless, on the developer Mac): every state as a screenshot in light and dark, at desktop and phone width. The dashboard card was verified in unit tests only: without a backend the dashboard shows its load-error state, and one scenario name installs only one mock, so no scenario shows the card next to live dashboard data.

### Corrections and findings

1. **The audit dropped the first publish events silently.** The audit of ADR 0009 checks every event against closed sets; the new actions were not in them, so every publish entry was counted as dropped and nothing was written. The sets (`actions`, `pluginActions`, `aggregated`) and the texts in both languages are extended, and the test that enumerates the closed sets fails on any change without a decision record.
2. **The form check of the service route refused `publish.remove`.** It grouped remove with the operations that take no member and required the app id to be empty, while V7, the broker, the worker and the client all take the app id; found by the frontend session against the ADR, fixed with a named test.
3. **The two new operations were unknown on three sides before any test could pass.** The broker's answer check rejected every real worker answer for `publish.second` and `publish.secondconfirm` (`result_invalid`), the worker's operation table refused them (`exitWrongClass`), and the catalogue version stood at 38 with two new entries. All three are fixed; the catalogue is 39 and the generated files are regenerated.
4. **The reload of D-C185 is board-checked on both reference cards.** With a throwaway user and a build copy outside the repository (nothing installed on a board, no reboot, the installed 0.1.x untouched): requests kept answering during the reload — 64 of 64 on the Pi 5 and 168 of 168 on the Zero 2 W during an add, 61 and 150 during a remove, none failed; a removed name stopped answering; a failed reload answered `publish_failed` and stopped the proxy; and the files were owned as on an installed system: the configuration and login files belonged to the throwaway user with mode 0600 (the users file was verified on the Pi 5; on the Zero 2 W it was not re-checked before the cleanup). `publish.add` and `publish.change` answer inside one request with a limit of 22 s: measured 0.8–0.9 s on the Pi 5 and 3.4–5.6 s on the Zero 2 W, so they stay single requests and are not made followed operations. Both boards were proven as before afterwards: the throwaway user, its subuid ranges, all listeners and containers removed, the owner's containers and folders untouched. The flows of V8 on real hardware are moved after `v0.1.0`, because no feature build may be installed on a board (the installed 0.1.x stays untouched); they are open in the build plan below.
5. **The review of the PUB2 pull request found defects, all fixed in the same pull request.** (1) A pending second factor could get stuck for ever: `publish.second` with `second=false` returned early when no factor was confirmed yet, so the pending secret stayed and the page offered no way forward or back; the switch-off now always discards a pending secret, and the page offers set up again and discard while pending. (2) The one-time provisioning URI was consumed by whoever read first — every signed-in session, without the administration mode, and the dashboard card with its plain read; it is now served only on the page's explicit ask, only to the session that started the operation and only while the administration mode is open, and kept until it is confirmed, discarded or replaced. (3) The dialog showed the whole `otpauth://` URI as the key; it now shows a QR code, a link that opens the authenticator app and the key alone as text, as the second factor of the account does. (4) The page showed only "Angehalten" when the proxy was stopped after a failed reload; it now says that publishing is stopped and offers the button that starts it again (`publish.on`). (5) Worker tests still expected catalogue version 38, so the CI was red; the expectations use the constant now. (6) Main had moved on; it is merged into the branch, the publishing decisions are renumbered (D-C183 to D-C189 and D-C193 to D-C196; D-C190 to D-C192 stay reserved for the monitoring work, main's D-C182 is kept) and LibreChat moves to the own-login class as main's D-C182 amends. (7) Two texts did not match their codes: `publish_second_pending` now says that there is nothing to confirm, and the password hint and `publish_password_weak` name the colon that is not allowed.

## Build plan

| Step | Content | Accepted when |
|---|---|---|
| PUB0 | Spike on both boards inside the home network with local certificates: V3 with Podman 5, the two ports, ufw, start after a reboot, memory, removal | Done, see the results above |
| PUB1 | Root side: template, classes, containers, operations, V11, one catalogue version. On both boards: the one-capability form, start through `podman-restart.service` after a reboot, "off" survives a reboot, stop and start under traffic, reload without interruption, memory with a real app and under load on the Zero 2 W | Done, see the results above; unit tests for every refusal of V5 and V7 and every row of V11, and the board checks have results on both cards |
| PUB2 | Plugin, page, service | Built, unit-tested and board-checked, see the result above; **open:** the flows of V8 on real hardware, moved after `v0.1.0` because no feature build may be installed on a board; a failed change keeps the old state |
| PUB3 | The tunnel way of V10 with a test domain at home | Publish, use and remove without a shell; nothing left in the zone; real connector headers as simulated; an upload above 100 MB fails with an understandable message |
| PUB4 | Real test of the direct way with router forwarding: staging certificates first, then real ones; a phone on mobile data; each app of V5 | The owner at home; class of every app confirmed; no open redirect at the login; from outside nothing but the published names answers |

PUB3 and PUB4 end with a written check from outside of each threat in the table above. Publishing ships only after both, in `v0.2.0`: first on the dev channel, then as a preview, then as the release (Q1).

## Questions for the owner

| No. | Question | Recommendation |
|---|---|---|
| Q1 | In which release? | **Decided** (owner, 2026-12-29): `v0.2.0`, after the MVP `v0.1.0`; tried on the dev channel first, then as a preview, then released |
| Q2 | Accept that a proxy with host networking reaches loopback (V3)? | Yes, with the limits of V3 |
| Q3 | Take the classes of V5, in particular AdGuard and Pi-hole never? | Yes |
| Q4 | How are security fixes of the two components shipped? With an Oarfish release, or through the signed app list? | With a release in the first version: the list has no place for hidden entries, and older Oarfish versions refuse a list with unknown members |
| Q5 | Does your connection have a public IPv4 address? | Only decides where the direct way can be tested (PUB4) |
| Q6 | Is Cloudflare acceptable as the tunnel of the first version, with the limits of V10? | **Decided: yes** (owner, 2026-12-29). The first version has two ways: direct and Cloudflare Tunnel |
| Q7 | A second factor for the extra login in the first version? | **Decided: yes** (owner, 2026-12-29), optional for the person |
| Q8 | Amend V4/V11 after PUB1: reload over the private unix socket instead of stop and start (measured: no interruption, against 4.5 s / 1.1 s)? | **Decided: yes** (owner, 2026-12-29, D-C185), in PUB2; if the reload fails when a name is removed, the proxy is stopped. PUB1 keeps the specified form |
| Q9 | How does the person switch the second factor on or off after the setup (no operation of V7 does this yet)? | **Decided** (owner, 2026-12-29, D-C186): it can be switched on and off after the setup, with the password and in admin mode, in PUB2; this also helps with a lost phone |

## Kurzfassung (Deutsch)

1. Ein Plugin „Veröffentlichen“ macht ausgewählte Apps unter deiner Domain aus dem Internet erreichbar. Proxy und Anmeldung bringt es mit, in der App-Liste tauchen sie nicht auf.
2. Du leitest am Router zwei Ports weiter (80 und 443). Oarfish ändert den Router nie.
3. Pro App wählst du: nur die Anmeldung der App, oder zusätzlich eine Anmeldung davor. Handy-Apps vertragen meist nur die erste.
4. Oarfish selbst wird nie veröffentlicht, AdGuard und Pi-hole auch nicht. „Alles abschalten“ entfernt die Bausteine, damit kein Neustart sie zurückholt. Wird eine App entfernt, verschwindet zuerst ihr Name.
5. Risiken: Eine frisch installierte App kann von Fremden übernommen werden, deshalb die Rückfrage. Die Anmeldung davor lässt sich von Fremden für fünf Minuten sperren.
6. Zwei Wege: direkt über den Router (braucht eine öffentliche IPv4-Adresse) oder über einen Cloudflare-Tunnel (geht an jedem Anschluss, aber Cloudflare kann mitlesen).
