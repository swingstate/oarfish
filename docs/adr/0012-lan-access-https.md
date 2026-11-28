# ADR 0012: LAN access with HTTPS: private addresses only, one self-signed certificate made by the service, a limiter with lanes, and a health check over the person's path

- Status: **Proposed** (2026-11-28, design block DB1; not accepted, nothing is implemented)
- Closes D-D10 when accepted. Rests on D-C105 (owner decisions of 2026-11-28), D-C70 and D-C101 items 2 and 4
- Written against: `main` at commit `7da4e2678c3b74ccb9b859497f96a0203276cfc5` (merge of PR #76), release `v0.1.0-alpha.17`
- Would be implemented by the transition TR1, together with [ADR 0013](0013-release-keys.md) and [ADR 0014](0014-privileged-system-service.md)

## How to read this ADR

Labels as in [ADR 0010](0010-update-helper.md#how-to-read-this-adr): **Fact** names a file and line at the commit above; **Device observation (DB1)** is a read-only reading of 2026-11-28 on one device (the reference device with the Raspberry Pi OS card), one image, one moment; **Assumption** was recalled and not checked; *estimate* is not a measurement. Everything else is a **proposal**. The draft decisions are listed at the end as `D-DRAFT-DB1-nn`, numbered through the three ADRs of DB1. "F-5" is the interim assessment of 2026-11-27, finding F-5 (private, not in the repository). Nothing is Verified.

## Context

D-C105 decides: after the installer has run, Oarfish is reachable in the local network over HTTPS without an SSH tunnel; an installer option keeps loopback only; the person can switch LAN access in the settings, commit-confirmed; the device is opened by `<name>.local` and by its addresses, both in the certificate. ORB-SEC-011 stays: no binding outside loopback without TLS. Access from outside the local network stays with the Tailscale plugin (D-C70 item 5), and there is no reverse proxy and no plain HTTP in the local network (D-C70 item 6).

Facts and observations the design rests on:

| # | Statement | Source |
|---|---|---|
| C1 | One listener, `-listen 127.0.0.1:8484`, written in the unit that belongs to the release; the service has no capability | **Fact** `install/oarfish.service:15`, `:34` |
| C2 | The helper's lint accepts only a literal loopback address after `-listen`, and the helper may reach `localhost` only | **Fact** `backend/cmd/oarfish-update-helper/unitrules.go:255-274`, `install/oarfish-update-helper.service` (`IPAddressDeny=any`, `IPAddressAllow=localhost`) |
| C3 | The service has no `AF_NETLINK`; it reads addresses from `/proc/net` | **Fact** `install/oarfish.service:50`, D-C32 |
| C4 | `Secure` and the `__Host-` name already follow `r.TLS` | **Fact** `backend/internal/server/auth.go:26-28`, `:187-209` |
| C5 | `wlan0` carries one private IPv4 address (DHCP), one **global** IPv6 address and one unique local IPv6 address; both IPv6 addresses contain the hardware address (EUI-64) | **Device observation (DB1)** |
| C6 | A tunnel interface of an installed VPN carries an address of the shared range 100.64.0.0/10 and a **unique local** IPv6 address, which a test "is this address private" accepts | **Device observation (DB1)** |
| C7 | `avahi-daemon` is active and enabled and publishes over IPv4 and IPv6 | **Device observation (DB1)** |
| C8 | No RTC device; the clock is synchronised by NTP | **Device observation (DB1)**, ADR 0010 A8 |
| C9 | The system `openssl` signs about 3,900 times per second with ECDSA P-256 on this device | **Device observation (DB1)**; OpenSSL, not Go's `crypto/tls`, which is not measured |
| C10 | On Ubuntu Server 24.04 name resolution and the link are systemd-resolved and networkd; whether the image answers mDNS was not checked | [`UBUNTU_PROBE.md`](../UBUNTU_PROBE.md); **Assumption**: it does not by default |

## Decisions proposed

### N1. Listeners, ports and addresses

- **Two kinds of listener in one process.** Plain HTTP on `127.0.0.1:8484` stays as it is (the helper's health check needs it, ADR 0010 U6; it is the way in through an SSH tunnel and for a browser on the device). HTTPS listens on **port 8484 of each LAN address**, one socket per address. The same port number is possible because the addresses differ, and the person learns one number.
- **A LAN address** is an address that (1) belongs to a physical interface (Ethernet or Wi-Fi, the classification of the network page, [`DASHBOARD.md`](../DASHBOARD.md)), never a tunnel, bridge or container interface (C6); (2) is IPv4 in 10.0.0.0/8, 172.16.0.0/12 or 192.168.0.0/16, or IPv6 in fc00::/7; (3) is usable (not tentative, not failed); (4) for IPv6, does not contain the hardware address, because ADR 0008 decision 9 keeps hardware addresses out of everything Oarfish sends, and the certificate would send it. Link-local addresses are left out: a browser cannot open an address with a zone.
- **Consequence on the reference device (C5):** IPv4 only. A browser that resolves `<name>.local` to an IPv6 address first gets a refused connection and falls back to IPv4 (**Assumption**, checked in TR1 with three browsers).
- **Public addresses are never bound,** and the MVP offers no setting for it. That meets ORB-SEC-010 without a warning dialog that nobody needs; a later decision may add the explicit configuration with its warning. This matters in practice: C5 shows a global IPv6 address on an ordinary home network.
- **No wildcard socket.** `0.0.0.0` or `[::]` with a filter after `accept` would complete the TCP handshake on a public address, so the port would be open there. Rejected.
- **Following addresses.** The service reads the addresses every 30 s from `/proc/net` (no netlink, C3), opens a listener for a new LAN address and closes the one of an address that is gone. *Estimate:* no measurable idle CPU (three small reads per 30 s, ORB-NFR-003).
- **Port 443** would need `CAP_NET_BIND_SERVICE` in the process that faces the network, or a root-owned socket unit that has to follow every address change. Both cost more than the five characters `:8484` in an address that the installer prints and the person bookmarks. A web server of a container (G10) also wants 443. Rejected for the MVP.
- **Plain HTTP sent to the HTTPS port** gets a fixed one-line `400` text that names `https://`, without cookie, redirect or device data. A redirect would be plain-HTTP service in the local network (D-C70 item 6). Rejected.
- **The guard** (`server.ValidateListen`) stays for `-listen`: the unit keeps the loopback address, so the unit and its lint (C2) do not change for LAN access. A LAN listener can only be created by the code that holds a loaded certificate; there is no code path from an address to a plain listener (ORB-SEC-011, AT-028).

### N2. The name in the local network

The name is `<hostname>.local`, with the host name from `/proc/sys/kernel/hostname`, read with the addresses. Oarfish does not answer mDNS itself: on Raspberry Pi OS avahi does (C7), and a second responder on UDP 5353 would compete with it. Where no responder runs (C10), the address works and the installer prints the address first; it installs no package (ADR 0006). Installing a responder later is a package operation of [ADR 0014](0014-privileged-system-service.md). Limit: when two devices have the same name, avahi publishes `<name>-2.local` and the service does not learn it (**Assumption**); the address still works.

### N3. The certificate

| Question | Proposal |
|---|---|
| Who makes it | The **service**, at start, when none exists or the rules below ask for a new one. Standard library only (`crypto/x509`). |
| Kind | **One self-signed end-entity certificate** (`CA:FALSE`, `serverAuth`), as D-C70 item 2 says. |
| Algorithm | ECDSA P-256 with SHA-256. Browsers do not accept Ed25519 server certificates (**Assumption**); RSA costs more per handshake. TLS 1.3 only, HTTP/1.1 only (the behaviour of today's event stream stays; HTTP/2 can come after a measurement). |
| Key | One key per device, **kept across renewals**; replaced only by the action "new certificate" (N8). |
| Names | `<hostname>.local` and every LAN address; in addition up to 8 addresses that were LAN addresses in the last 30 days, so that a device that alternates between two addresses keeps its certificate. No other text: the subject is the fixed string `Oarfish`. |
| Lifetime | 800 days (below the 825 days Apple platforms accept, **Assumption**), renewed 30 days before the end. |
| Clock (C8, F-5 item 12) | *Base* is the later of the device clock and the build date of the binary, because a clock before the build date is wrong. `notBefore` is base minus 48 h. A check every minute makes a new certificate when the clock has left the validity period, for example after the first NTP synchronisation. |
| Renewal | When the name or a LAN address is not in the certificate, or by time. The new certificate is used for new connections at once; no restart. At most one renewal per 10 minutes, so a flapping address cannot write the SD card in a loop. |
| Place | `/var/lib/oarfish/tls/` (0700), `key.pem` and `cert.pem` (0600), owner `oarfish`, written atomically (specification 8.2 already names this place and mode). |
| Fingerprint | SHA-256 of the certificate, in the installer output (`openssl x509 -fingerprint -sha256`, run as root on `cert.pem`; `openssl` is already required) and on the settings page with the date of the last renewal and its reason (ORB-SEC-011). After a renewal the page shows a notice with the new fingerprint until the person dismisses it. |

**What the person sees the first time.** The browser says that the connection is not private, because no public authority signed the certificate. The installer prints, above the link, what will happen and what to do: open the details of the warning, compare the fingerprint with the printed one, then continue. The browser remembers the choice for this certificate, some only for a limited time (**Assumption**; TR1 records it for Chromium, Firefox and Safari, ORB-NFR-012). After a renewal the warning comes again; the notice above and the release documents say so.

Alternatives:

- *A device-local authority plus a short-lived server certificate.* A person who installs the authority never sees a warning again, also after an address change. But its key lies on a device whose web process can read it, and an authority in a system trust store can sign for every site; name constraints limit that only where the verifier applies them to a trust anchor (**Assumption**: not everywhere). And the fingerprint to compare is then one level deeper in the browser's dialog. Rejected for TR1; may be offered later as a deliberate download.
- *Two certificates, chosen by SNI* (one for the name, one for the addresses): an address change would not disturb people who use the name. Two fingerprints to compare, and D-C105 item 3 puts both into the certificate. Rejected.
- *The helper or the privileged service makes the key:* a root process would hold a key only to hand it to the service. Rejected.
- *A public certificate through a domain name:* needs a cloud service and publishes device names. Rejected (D-D10 constraints).

### N4. First setup on the LAN

**Fact:** the setup token is 128 bits, is written to `/var/lib/oarfish/setup-token` (0600) and is regenerated at every start (ADR 0009 E5); setup goes through the shared limiter (`backend/internal/auth/manager.go:116-128`).

- The installer prints a **one-time setup link**: `https://<name>.local:8484/#/setup?token=<token>` and the same with the address. The token is in the **fragment**, so the browser does not send it in the request line, no server log or `Referer` holds it, and the page removes it from the address bar at once and sends it in the JSON body as today. The installer reads the token file as root and writes it **to the terminal only**, never to the journal or a file (ADR 0009 E5, AT-023). If the output is not a terminal, it prints the command that shows the link instead.
- **The token no longer changes at every start.** It is kept until the setup is done, so that a restart or a reboot between installing and opening the link does not need a shell again (D-C101 item 1). A new installer run on a device without an account makes a new token. This amends ADR 0009 E5. The token stays unguessable (128 bits); the cost is that an old terminal window stays valid until the setup is done, and the installer says so.
- While no account exists, the LAN listener serves the page files, the session status (`setup_required`), `/healthz` and the setup route, nothing else. Nobody without the token can create the account.
- Setup has its own lane (N6) and no shared backoff: comparing a 128-bit token is cheap and is done before any hash.
- The person compares the fingerprint **before** opening the link, because a machine in the middle would receive the token. The installer prints the steps in that order.

Alternatives: *the first visitor owns the device* (rejected by ADR 0009); *a short code on the terminal* (guessable, needs a lockout, which is a lever from the LAN); *setup on loopback only* (needs the tunnel that D-C105 removes).

### N5. ADR 0009 on TLS

| Rule | Loopback listener (HTTP) | LAN listener (HTTPS) |
|---|---|---|
| Cookie | as today, no `Secure` | `__Host-oarfish_session`, `Secure`, `HttpOnly`, `SameSite=Strict`, `Path=/` (already coded, C4) |
| Host check | `localhost` or a literal loopback address (A2), any port (SSH tunnel) | `<hostname>.local`, or the **literal address this connection arrived at**; the port must be 8484. The list follows N1 and N2 without a restart. A loopback name is refused here, a LAN name is refused on loopback. |
| Origin | must equal `http://` plus the `Host` header, port included | must equal `https://` plus the `Host` header, port included |
| `Sec-Fetch-Site` | `same-origin` where sent | the same |
| CSRF header, JSON only | unchanged | unchanged |
| HSTS | no | **no** |

- **Origin with scheme and port** answers D-D10 input 3 and F-5 item 4 (**Fact** `backend/internal/server/auth.go:126-130` compares host names only). With an SSH tunnel on another local port, `Host` and `Origin` both carry that port, so the comparison still holds.
- **A literal address cannot be rebound by DNS,** and tying it to the connection's own address means an old address is refused as soon as it is gone.
- **Other names** (for example the one a router invents) are refused with a page that names the two that work. An own name in the settings is not part of TR1.
- **No HSTS.** It applies to the whole host name on every port and would break other plain-HTTP services of the same device, and browsers ignore it for a certificate they warned about (**Assumption**).
- **Residual risk, new and named:** cookies are not separated by port. Another HTTPS service on the same device and name (a container, G10) receives the session cookie when the person visits it, and `SameSite` does not help, because the port is not part of the site. `GET /api/v1/session` returns the CSRF token to whoever holds the cookie. Today nothing else runs there. **This is an input for the G10 design stop** (for example a separate name per container application, or a session bound to a second secret that only the page holds).

### N6. The login limiter

**Fact:** one global limiter; after 5 consecutive failures the wait doubles up to 15 minutes and only a success resets it (`backend/internal/auth/limiter.go:17-22`, `:63-88`). Login, setup, password change and every password confirmation share it (`backend/internal/auth/manager.go:116-128`, `:219`, `:263-282`). So about four requests per hour keep the owner out **without limit** (F-5 item 1; D-D10 said "up to 15 minutes"), a signed-in owner can then neither update nor restart (item 2), and a local process can do the same (item 3).

**Proposal: lanes instead of one queue.** A failure in one lane never delays another.

| Lane | Who | Rule |
|---|---|---|
| L1 known browser | a sign-in attempt that carries a valid **device cookie** | per cookie: from the 5th consecutive failure 1 s, doubling to 15 min; 5 attempts per minute |
| L2 unknown source | a sign-in without one, from the LAN | per source (IPv4 address, IPv6 /64): from the 5th consecutive failure 1 s, doubling to 15 min. All of L2 together: 10 attempts per minute and 60 **failures** per hour; at most 256 sources are remembered, the oldest is dropped |
| L3 loopback | a sign-in without a device cookie on the loopback listener | as one source of its own, 10 attempts per minute; not counted in L2 |
| L4 signed-in | password of the administration mode, password change, every other confirmation | per session: from the 5th consecutive failure 1 s, doubling to 1 min; the **10th consecutive failure ends the session**. No other lane can delay it |
| L5 setup | the setup token | per source 10 per minute, no backoff, no hash before the token matches |

- **Device cookie.** After a successful sign-in the browser gets `__Host-oarfish_device` (on loopback without the prefix): a random 128-bit id and an HMAC-SHA-256 over it with a key in `/var/lib/oarfish/auth/device-key` (0600, written once). It proves only "this browser signed in here before". It is not a session and grants nothing but the lane. A password change replaces the key, which makes every device cookie void. A cookie with 20 consecutive failures falls back to L2.
- **One hash at a time stays** (ADR 0009 E1). The waiting order is L4, L1, L3, L2, so an owner waits for at most one foreign hash (443 ms on the reference device, ADR 0009 A5).
- **What an attacker in the LAN can do:** block L2 for everybody (60 failures per hour), that is sign-in from a browser that never signed in, as long as the attack runs. They cannot block a browser that signed in before, a signed-in session or the loopback. Guessing: at most 60 per hour, 1,440 per day, against a password of at least 12 characters and the refused common ones. Today's limiter allows fewer guesses but at the price of a permanent lockout.
- **Local processes** (F-5 item 3) land in L3 and block only sign-in on loopback without a device cookie.
- State is in memory except the HMAC key; a restart clears the counters, which costs an attacker nothing new (the service cannot be restarted from the LAN).

Alternatives: *per source only* (an attacker with many addresses exhausts the hash, and a shared address punishes the owner); *no global cap for L2* (constant Argon2id load on a small device); *keep the global limiter and add a bypass on loopback* (needs the tunnel again).

### N7. The twelve loopback assumptions of F-5

Line numbers are those of the commit above.

| # | Assumption | Answer |
|---|---|---|
| 1 | Lockout without limit (`limiter.go:17-22`, `:63-88`) | Lanes (N6): a known browser and loopback are never blocked from the LAN. |
| 2 | The same limiter blocks confirmations (`manager.go:116-128`, `:263-282`) | Lane L4 per session; setup has L5. |
| 3 | Local processes count as well | Lane L3 is apart; a container blocks only that lane. |
| 4 | Origin without scheme and port (`auth.go:126-130`) | Full origin comparison per listener (N5). |
| 5 | Fixed texts (`auth.go:154-158`, `install/install.sh:934-935`, `:1042`, `frontend/src/lib/locales/de.ts:269`, `:580-581` and the English ones) | Texts name the addresses that work now; the tunnel sentences appear only when the page was opened over loopback. |
| 6 | `/healthz` shows version and process ID (`server.go:116-124`) | On the LAN `status` and `version` only (the page needs the version to reload itself after an update, `frontend/src/lib/version.ts`; it is public data, D-C57); `pid` on loopback only. `/readyz` is loopback only. |
| 7 | No bound for connections (`server.go:95-104`) | LAN: 64 open connections, 16 per source, 4 handshakes at a time, 5 s per handshake; above that the connection is closed before TLS. Loopback keeps 32 of its own, so the helper's check and the tunnel always get through. *Estimate:* below 5 MB for 64 connections; TR1 measures it and the handshake time on the device. |
| 8 | Where the LAN setting lives (`install/oarfish.service:15`; no code reads `/etc/oarfish/config.json`; the helper takes the health address from `ExecStart`, `health.go:108`) | In the settings file of the service (N8), not in the unit. `ExecStart` stays loopback, so the helper's rule stays true. |
| 9 | Port 443 (`install/oarfish.service:34`) | Stays 8484 (N1). |
| 10 | Audit without a target (`api.go:122-147`, `auth.go:167-183`) | New fixed targets `update`, `services`, `power`, `settings`; a refused host name is recorded for every API route with its fixed target, unknown paths as `-`. Amends ADR 0009 E7. |
| 11 | Four live views device-wide (`backend/internal/metrics/sampler.go:14`) | 8 device-wide (the session maximum), at most 3 per session. One sampler serves all, so a viewer costs only its writes; TR1 measures CPU with 8. |
| 12 | Clock without a battery | Backdated start, build date as the floor, new certificate after a clock jump (N3). |

**Audit flood (D-D10 input 2).** Entries that a client without a session can cause (`login_failed`, `request_rejected`) go to a **second ring**, `audit/rejected.jsonl`, 2 files of 256 KiB, so a flood can never rotate out an administrative action. The window of a kind stays one minute and grows to 15 minutes after five full windows in a row. *Estimate:* with about 40 kinds at most 1 MB per day under a constant flood. No source address is stored (ADR 0009 E7 stays: no address in the audit). Amends ADR 0009 A4.

### N8. The setting, and commit-confirmed changes

- **Place.** `/var/lib/oarfish/settings.json` (0600, atomic write, schema version), with the one key `lan` (`on`, `off`) in TR1. It is the first key of the settings store of H1, not a second store; what that means for `/etc/oarfish/config.json` is in [ADR 0014](0014-privileged-system-service.md#s9-the-configuration-file-of-82). The installer writes `on` when the file does not exist, and `off` with the option `--loopback-only`. A later run without the option does not change an existing value; `--lan` and `--loopback-only` set it. `--loopback-only` is also the recovery "reset the binding to loopback" of specification 13.3.
- **Which changes are commit-confirmed:** LAN off, LAN on, and "new certificate" (new key). An automatic renewal (N3) is not a change by the person and is not confirmed.
- **Who keeps the timer: the service.** It writes the new value and the previous one with `pending`, applies it, and starts **3 minutes** on the monotonic clock. A confirmation is a request of a signed-in session with the administration mode that **arrives over a path that exists after the change**. Without one, the service applies the previous value and records it. For "new certificate" the old key and certificate stay beside the new ones until the confirmation.
- **Restart, crash or reboot in between:** at every start a `pending` value is rolled back before any listener opens. So a change that breaks the service cannot become permanent. No root process is needed, because the service opens its own sockets.
- **What the person sees.** Before: what changes, which addresses work afterwards, and "confirm within 3 minutes, otherwise Oarfish takes the change back". During: a countdown and one button. After a rollback: a notice at the next sign-in. For LAN off the page says that the confirmation is only possible over an SSH tunnel, on the device, or later through the Tailscale plugin; without one of them the change takes itself back. That is intended: a person without another way in would lock themselves out for good.
- Audit: `setting_changed`, `setting_confirmed`, `setting_rolled_back` with the target `settings`.

Alternatives: *a timer in the privileged service* (needed once root changes the network itself; ADR 0014 uses the same pattern there, with the timer at the root side); *confirming LAN off from the page before it is applied* (proves nothing about the state afterwards).

### N9. Update health over the person's path

**Fact:** the helper requires the systemd state, `/healthz` with version and `pid`, and `/readyz`, all over loopback (`backend/cmd/oarfish-update-helper/health.go:191-229`). A broken TLS path, page or sign-in route would be committed (interim assessment, finding F-2).

- The loopback criteria stay as they are. The loopback `/healthz` gains `lan`: the list of LAN addresses with an open listener and the SHA-256 of the certificate in use. It comes from the process whose `pid` the helper has just matched with systemd, so the helper needs no access to the service's files.
- **New criteria,** when the setting is on: for the first LAN address, over TLS pinned to that SHA-256, with the `Host` a browser would send: (1) `GET /` is 200 and names a script, and that script is 200 with a JavaScript type; (2) `GET /api/v1/session` is 200 with `login_required` or `setup_required`; (3) `POST /api/v1/session` with an empty JSON object, the right `Origin` and the JSON type is the typed `400`, which shows that the Host, Origin and body layers and the route work, without a hash, a limiter slot or an audit entry; (4) `/readyz` (loopback) additionally reports that the account file parses and that one Argon2id run on the dummy hash succeeded since the start.
- **The LAN is down during an update.** A connection to an own address is delivered inside the device, so a lost access point does not matter while the address exists. If the address is gone, the helper finds that it cannot bind a socket to it (`EADDRNOTAVAIL`); the LAN criteria are then **not testable**, the loopback criteria decide, and the result says `lan_untested`, which the page shows. If the address exists and the LAN criteria fail, the update is rolled back. The pre-check runs the same criteria on the old release, so a LAN path that was broken before the update is reported as that (`current_unhealthy` is not used for it; the update may be the fix) and does not decide.
- **What it needs:** `crypto/tls` in the helper (standard library; `net/http` stays out, U1) and `IPAddressAllow=` for the private ranges of N1 in the helper's unit (C2). Both change the component set, so they come with the installer run of TR1.
- **Residual risk, stated:** a page whose script loads and then fails in the browser passes. The device decides by itself (D-C101 item 4), so there is no "confirm or roll back" by the person for updates.

### N10. The SSID

**Fact:** the SSID needs nl80211, so `AF_NETLINK` (ADR 0008 S1.5); the service has none (C3). **Recommendation: not in the service, and not in TR1.** With LAN access on, the service is the process that faces the network; a new address family with the whole generic netlink surface is a poor trade for one SOLL row (ORB-NET-002). It becomes the read-only operation `network.wifi` of the privileged side ([ADR 0014](0014-privileged-system-service.md#s4-first-list-of-operations)), which can come after TR1 without an installer run.

### N11. The installer

**Fact:** `install.sh` has 54,304 bytes, the limit is 80,000 (D-C89). It must: write the setting (N8); parse `--lan` and `--loopback-only`; after the health check read the certificate and print fingerprint, addresses, the setup link and the three steps of N3 and N4; check HTTPS once over a LAN address with `curl --cacert` on the certificate; replace the tunnel texts. *Estimate:* 3,000 to 4,500 bytes. Together with ADR 0013 (*estimate* 3,000 to 4,000) and ADR 0014 (*estimate* 3,000 to 5,000) the installer stays below about 68,000 bytes; the limit does not change.

## Threats added by the LAN

| # | Threat | Answer | Residual |
|---|---|---|---|
| TL1 | Somebody in the LAN creates the first account | Setup token (N4) | Whoever sees the terminal output |
| TL2 | Machine in the middle at the first visit | Fingerprint comparison | A person who skips it |
| TL3 | Lockout of the owner | Lanes (N6) | New browsers while an attack runs |
| TL4 | DNS rebinding, cross-site requests | Host and Origin rules (N5) | none known |
| TL5 | Handshake and connection floods | Bounds (N7 item 7), loopback reserve | The LAN page is slow while a flood runs |
| TL6 | Reachable from the internet | Only private addresses of physical interfaces (N1) | A router that forwards the port on purpose |
| TL7 | Another service on the same name gets the cookie | named in N5 | open until G10 |
| TL8 | A web-layer bug is now reachable from the LAN | Service stays unprivileged; root actions need the proof at the root side (ADR 0014) | what the service itself may read |

## Amendments this ADR needs when accepted

ADR 0009 (E3, E5, E6, E7, E8, A2 to A4), ADR 0008 decision 10, ADR 0010 (U2 lists, U6, U10: health criteria, `crypto/tls`, `IPAddressAllow=`), specification 8.2 and 9.4, AGENT_RULES 5.10 (the default listen address). None is made by DB1.

## Draft decisions for the owner

| # | Draft decision | Recommendation |
|---|---|---|
| D-DRAFT-DB1-01 | Listeners and port | HTTP on `127.0.0.1:8484` stays; HTTPS on port 8484 of each LAN address; no 443; no redirect from HTTP |
| D-DRAFT-DB1-02 | Which addresses | Private addresses of physical interfaces only; no public address and no setting for one; IPv6 only without a hardware address in it |
| D-DRAFT-DB1-03 | Name | `<hostname>.local` through the system's responder; Oarfish answers no mDNS and installs nothing |
| D-DRAFT-DB1-04 | Certificate | One self-signed ECDSA P-256 certificate made by the service, key kept, 800 days, start backdated 48 h, TLS 1.3 |
| D-DRAFT-DB1-05 | Renewal | When a name or address is missing or 30 days before the end; addresses of the last 30 days stay in it; notice with the new fingerprint |
| D-DRAFT-DB1-06 | First setup | One-time link with the token in the fragment, terminal only; the token is kept until the setup is done |
| D-DRAFT-DB1-07 | ADR 0009 on TLS | Host per listener and connection, Origin with scheme and port, no HSTS |
| D-DRAFT-DB1-08 | Limiter | The five lanes of N6 with their numbers and the device cookie |
| D-DRAFT-DB1-09 | F-5 items 5 to 7, 10, 11 | As in the table of N7 (texts, `/healthz` without `pid` on the LAN, 64/16/4 connections, audit targets, 8 live views) |
| D-DRAFT-DB1-10 | Audit flood | A second ring for entries without a session; windows grow to 15 minutes |
| D-DRAFT-DB1-11 | Setting and commit confirmation | `settings.json` of the service, 3 minutes, timer in the service, rollback at every start, confirmation over a path that remains |
| D-DRAFT-DB1-12 | Update health | The LAN criteria of N9; "not testable" when the address is gone; a failing existing LAN path rolls back |
| D-DRAFT-DB1-13 | SSID | Not in the service and not in TR1; later a read operation of the privileged side |
| D-DRAFT-DB1-14 | Installer | Options `--lan` and `--loopback-only`; the limit of 80,000 bytes stays |

## Not decided here

- A public or chosen binding with its warning, an own host name, a device-local authority as a download, HTTP/2.
- The separation of the session cookie from other services on the same name (G10).
- Access through the Tailscale interface (G9 design stop).
- The settings page itself (SET1) and the assistant (ONB1); TR1 brings only the switch, the fingerprint and the confirmation.
- The wording of the texts (TR1, under the rules of [`UI.md`](../UI.md)).
- Browser behaviour with the certificate and with IPv6 fallback, the cost of a TLS handshake in Go on the device, mDNS on Ubuntu: assumptions, checked in TR1.
