# ADR 0012: LAN access with HTTPS: private addresses only, one self-signed certificate made by the service, a limiter with lanes, and a health check over the person's path

- Status: **Accepted** (2026-11-28, accepted by the owner in chat with the changes of the second review of 2026-11-28; D-C106, [amendment A1](#amendment-a1-owner-decisions)). Implemented by TR1c-1 to TR1c-3 ([A3](#amendment-a3-tr1c-1-as-implemented), [A4](#amendment-a4-tr1c-2-as-implemented), [A5](#amendment-a5-tr1c-3-as-implemented)), class C only; nothing is Verified, and no release carries it before TR1d.
- Amended: [A1](#amendment-a1-owner-decisions) (owner decisions), [A2](#amendment-a2-spike-before-tr1-spk1-findings) (SPK1 findings), A3 to A5 (TR1c as implemented), [A6](#amendment-a6-reachability-through-the-tailnet-g94) (reachability through the tailnet, G9.4; D-C133), [A7](#amendment-a7-a-new-device-name-onb2) (a new device name, ONB2; D-C137), [A8](#amendment-a8-cable-and-wireless-in-one-network), [A9](#amendment-a9-an-own-certificate-authority-for-the-persons-computers-and-phones) (own certificate authority; D-C161), [A11](#amendment-a11-plain-http-is-redirected) (redirect from `http://`; D-C167)
- Closes D-D10. Rests on D-C105 (owner decisions of 2026-11-28), D-C70 and D-C101 items 2 and 4
- Written against: `main` at commit `7da4e2678c3b74ccb9b859497f96a0203276cfc5` (merge of PR #76), release `v0.1.0-alpha.17`
- Implemented by the transition TR1, together with [ADR 0013](0013-release-keys.md) and [ADR 0014](0014-privileged-system-service.md)

## How to read this ADR

Labels as in [ADR 0010](0010-update-helper.md#how-to-read-this-adr): **Fact** names a file and line at the commit above; **Device observation (DB1)** is a read-only reading of 2026-11-28 on one device (the reference device with the Raspberry Pi OS card), one image, one moment; **Assumption** was recalled and not checked; *estimate* is not a measurement. Everything else is a **proposal**; since the acceptance (A1) a proposal is decided design that is not implemented yet, as in ADR 0010. The draft decisions are listed at the end as `D-DRAFT-DB1-nn`, numbered through the three ADRs of DB1. "F-5" is the interim assessment of 2026-11-27, finding F-5 (private, not in the repository). Nothing is Verified.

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
| C10 | On Ubuntu Server 24.04 name resolution and the link are systemd-resolved and networkd; whether the image answers mDNS was not checked | [`UBUNTU_PROBE.md`](https://github.com/swingstate/oarfish/blob/a4a2ef01d448ccee7e041fcaeed16fe61dfeab9b/docs/UBUNTU_PROBE.md); **Assumption**: it does not by default |

## Decisions proposed

### N1. Listeners, ports and addresses

- **Two kinds of listener in one process.** Plain HTTP on `127.0.0.1:8484` stays as it is (the helper's health check needs it, ADR 0010 U6; it is the way in through an SSH tunnel and for a browser on the device). HTTPS listens on **port 8484 of each LAN address**, one socket per address. The same port number is possible because the addresses differ, and the person learns one number.
- **A LAN address** is an address that (1) belongs to a physical interface: `/sys/class/net/<if>/device` exists and the interface is not a bridge (no `/sys/class/net/<if>/bridge`), so never a tunnel, bridge, veth or container interface (C6). The kind of the network page is not enough, because every interface of type 1 is "Ethernet" there, bridges and veth included (**Fact** `backend/internal/metrics/collector.go:724-725`); (2) is IPv4 in 10.0.0.0/8, 172.16.0.0/12 or 192.168.0.0/16, or IPv6 in fc00::/7; (3) is usable (not tentative, not failed); (4) for IPv6, does not contain the hardware address, because ADR 0008 decision 9 keeps hardware addresses out of everything Oarfish sends, and the certificate would send it; (5) for IPv4, is not in the network of a non-physical interface (**changed by [A8](#amendment-a8-cable-and-wireless-in-one-network): it said "exactly one interface"**): the page assigns an address to the most specific connected network (**Fact** `collector.go:786-796`), which can put a tunnel's /32 address on `wlan0`; an address that more than one interface's network contains is not a LAN address. Link-local addresses are left out: a browser cannot open an address with a zone.
- **Consequence on the reference device (C5):** IPv4 only. A browser that resolves `<name>.local` to an IPv6 address first gets a refused connection and falls back to IPv4 (**Assumption**, checked in TR1 with three browsers).
- **Public addresses are never bound,** and the MVP offers no setting for it. That meets ORB-SEC-010 without a warning dialog that nobody needs; a later decision may add the explicit configuration with its warning. This matters in practice: C5 shows a global IPv6 address on an ordinary home network.
- **Foreign sources are refused.** A LAN listener closes a connection whose source address is not in the ranges of (2), before TLS. That closes the common case of a router that forwards the port (TL6).
- **No wildcard socket.** `0.0.0.0` or `[::]` with a filter after `accept` would complete the TCP handshake on a public address, so the port would be open there. Rejected.
- **Following addresses.** The service reads the addresses every 30 s from `/proc/net` (no netlink, C3), opens a listener for a new LAN address and closes the one of an address that is gone. *Estimate:* no measurable idle CPU (three small reads per 30 s, ORB-NFR-003).
- **Port 443** would need `CAP_NET_BIND_SERVICE` in the process that faces the network, or a root-owned socket unit that has to follow every address change. Both cost more than the five characters `:8484` in an address that the installer prints and the person bookmarks. A web server of a container (G10) also wants 443. Rejected for the MVP.
- **Plain HTTP sent to the HTTPS port** gets a fixed one-line `400` text that names `https://`, without cookie, redirect or device data. A redirect would be plain-HTTP service in the local network (D-C70 item 6). Rejected. **Changed by [A11](#amendment-a11-plain-http-is-redirected):** `GET` and `HEAD` are redirected.
- **The guard** (`server.ValidateListen`) stays for `-listen`: the unit keeps the loopback address, so the unit and its lint (C2) do not change for LAN access. The lint therefore no longer guarantees "loopback only": LAN on or off is a setting of the service (N8). A LAN listener can only be created by the code that holds a loaded certificate; there is no code path from an address to a plain listener (ORB-SEC-011, AT-028).

### N2. The name in the local network

The name is `<hostname>.local`, with the host name from `/proc/sys/kernel/hostname`, read with the addresses. Oarfish does not answer mDNS itself: on Raspberry Pi OS avahi does (C7), and a second responder on UDP 5353 would compete with it. Where no responder runs (C10), the address works and the installer prints the address first; it installs no package (ADR 0006). Installing a responder would be a later operation `mdns.install` with one fixed package per OS adapter ([ADR 0014](0014-privileged-system-service.md#s4-first-list-of-operations)); it is not part of TR1. Limit: when two devices have the same name, avahi publishes `<name>-2.local` and the service does not learn it (**Assumption**); the address still works.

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
| Place | `/var/lib/oarfish/tls/` (0700), `key.pem` and `cert.pem` (0600), owner `oarfish`, written atomically. Specification 8.2 names only `/var/lib/oarfish/` for the certificate; the row is completed with TR1. |
| Fingerprint | Two values, in the installer output and on the settings page (ORB-SEC-011): the SHA-256 of the certificate (`openssl x509 -fingerprint -sha256` on `cert.pem`, run as root; `openssl` is already required), and the SHA-256 of the **public key** (of the DER `SubjectPublicKeyInfo`), which stays the same across renewals because the key is kept. The page also shows the date of the last renewal and its reason. After a renewal the page shows a notice with the new certificate fingerprint and says that the key fingerprint is unchanged, until the person dismisses it. |

**What the person sees the first time.** The browser says that the connection is not private, because no public authority signed the certificate. The installer prints, above the link, what will happen and what to do: open the details of the warning, compare the fingerprint with the printed one, then continue. The browser remembers the choice for this certificate, some only for a limited time (**Assumption**; TR1 records it for Chromium, Firefox and Safari, ORB-NFR-012). After a renewal the warning comes again. The person then compares the **key** fingerprint, which they already know; the notice is reachable only after passing the warning, so it is no protection by itself (TL2).

Alternatives:

- *A device-local authority plus a short-lived server certificate.* A person who installs the authority never sees a warning again, also after an address change. But its key lies on a device whose web process can read it, and an authority in a system trust store can sign for every site; name constraints limit that only where the verifier applies them to a trust anchor (**Assumption**: not everywhere). And the fingerprint to compare is then one level deeper in the browser's dialog. Rejected for TR1; may be offered later as a deliberate download.
- *Two certificates, chosen by SNI* (one for the name, one for the addresses): an address change would not disturb people who use the name. Two fingerprints to compare, and D-C105 item 3 puts both into the certificate. Rejected.
- *The helper or the privileged service makes the key:* a root process would hold a key only to hand it to the service. Rejected.
- *A public certificate through a domain name:* needs a cloud service and publishes device names. Rejected (D-D10 constraints).

### N4. First setup on the LAN

**Fact:** the setup token is 128 bits and is written to `/var/lib/oarfish/setup-token` (0600). At the design it was regenerated at every start (ADR 0009 E5); since TR1c-1 a valid one is kept (ADR 0009 A9); setup goes through the shared limiter (`backend/internal/auth/manager.go:116-128`).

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

- **Device cookie.** After a successful sign-in, and after the setup, the browser gets `__Host-oarfish_device` (on loopback without the prefix): a random 128-bit id and an HMAC-SHA-256 over it with a key in `/var/lib/oarfish/auth/device-key` (0600, written once). It has `Max-Age` of 180 days and is renewed at every successful sign-in. It proves only "this browser signed in here before". It is not a session and grants nothing but the lane. A password change replaces the key, which makes every device cookie void. A cookie with 20 consecutive failures falls back to L2.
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
| 7 | No bound for connections (`server.go:95-104`) | LAN: 64 open connections, 16 per source, 4 handshakes at a time, 5 s per handshake; above that the connection is closed before TLS. Loopback keeps 32 of its own, so the helper's check and the tunnel always get through. **A connection whose source is an own address of the device counts against the loopback reserve, not the LAN bounds**, so a flood from the LAN cannot fail the helper's probe (N9). *Estimate:* below 5 MB for 64 connections; TR1 measures it and the handshake time on the device. |
| 8 | Where the LAN setting lives (`install/oarfish.service:15`; no code reads `/etc/oarfish/config.json`; the helper takes the health address from `ExecStart`, `health.go:108`) | In the settings file of the service (N8), not in the unit. `ExecStart` stays loopback, so the helper's rule stays true. |
| 9 | Port 443 (`install/oarfish.service:34`) | Stays 8484 (N1). |
| 10 | Audit without a target (`api.go:122-148`, `auth.go:167-183`) | New fixed targets `update`, `services`, `power`, `settings`; a refused host name is recorded for every API route with its fixed target, unknown paths as `-`. Amends ADR 0009 E7. |
| 11 | Four live views device-wide (`backend/internal/metrics/sampler.go:14`) | 8 device-wide (the session maximum), at most 3 per session. One sampler serves all, so a viewer costs only its writes; TR1 measures CPU with 8. |
| 12 | Clock without a battery | Backdated start, build date as the floor, new certificate after a clock jump (N3). |

**Audit flood (D-D10 input 2).** Entries that a client without a session can cause (`login_failed`, `request_rejected`) go to a **second ring**, `audit/rejected.jsonl`, 2 files of 256 KiB, so a flood can never rotate out an administrative action. The window of a kind stays one minute and grows to 15 minutes after five full windows in a row. *Estimate:* with about 40 kinds at most 1 MB per day under a constant flood. No source address is stored (ADR 0009 E7 stays: no address in the audit). Amends ADR 0009 A4.

### N8. The setting, and commit-confirmed changes

- **Place.** `/var/lib/oarfish/settings.json` (0600, atomic write, schema version), with the one key `lan` (`on`, `off`) in TR1. It is the first key of the settings store of H1, not a second store; what that means for `/etc/oarfish/config.json` is in [ADR 0014](0014-privileged-system-service.md#s9-the-configuration-file-of-82). The installer writes `on` when the file does not exist, and `off` with the option `--loopback-only`; it writes **as the service user**, because the directory belongs to `oarfish` and root must not follow a link there. A later run without the option does not change an existing value; `--lan` and `--loopback-only` set it. `--loopback-only` is also the recovery "reset the binding to loopback" of specification 13.3.
- **Which changes are commit-confirmed:** LAN off, LAN on, and "new certificate" (new key). An automatic renewal (N3) is not a change by the person and is not confirmed.
- **Who keeps the timer: the service.** It writes the new value and the previous one with `pending`, applies it, and starts **3 minutes** on the monotonic clock. A confirmation is a request of a signed-in session with the administration mode that **arrives over a path that exists after the change**. Without one, the service applies the previous value and records it. For "new certificate" the old key and certificate stay beside the new ones until the confirmation.
- **Restart, crash or reboot in between:** at every start a `pending` value is rolled back before any listener opens. So a change that breaks the service cannot become permanent. No root process is needed, because the service opens its own sockets.
- **What the person sees.** Before: what changes, which addresses work afterwards, and "confirm within 3 minutes, otherwise Oarfish takes the change back". During: a countdown and one button. After a rollback: a notice at the next sign-in. **LAN off is offered only in a session that did not arrive over a LAN listener** (an SSH tunnel, the device itself, later the Tailscale plugin), because from a LAN session it could never be confirmed. A LAN session shows the switch disabled with that reason. A person without another way in cannot lock themselves out for good.
- Audit: `setting_changed`, `setting_confirmed`, `setting_rolled_back` with the target `settings`. (Since SET1-FIX1 the target names the setting, [A5](#amendment-a5-tr1c-3-as-implemented).)

Alternatives: *a timer in the privileged service* (needed once root changes the network itself; ADR 0014 uses the same pattern there, with the timer at the root side); *confirming LAN off from the page before it is applied* (proves nothing about the state afterwards).

### N9. Update health over the person's path

**Fact:** the helper requires the systemd state, `/healthz` with version and `pid`, and `/readyz`, all over loopback (`backend/cmd/oarfish-update-helper/health.go:191-229`). A broken TLS path, page or sign-in route would be committed (interim assessment, finding F-2).

- The loopback criteria stay as they are. The loopback `/healthz` gains `lan`: the list of LAN addresses with an open listener and the SHA-256 of the certificate in use. It comes from the process whose `pid` the helper has just matched with systemd, so the helper needs no access to the service's files.
- **The probe target.** Only an address the helper can itself bind as a source address (so an own address of the device), only in the ranges of N1, and only port 8484; the helper ignores any other address in `lan`. Because the source is an own address, the probe counts against the loopback reserve (N7 item 7), not the LAN bounds.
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
| TL2 | Machine in the middle at the first visit or after a renewal | Comparison of the certificate fingerprint, after a renewal of the unchanged key fingerprint | A person who skips it. Every renewal brings the warning back, the notice page is reachable only after passing it, and a machine in the middle shows its own values, so people learn to click warnings away |
| TL3 | Lockout of the owner | Lanes (N6) | New browsers while an attack runs |
| TL4 | DNS rebinding, cross-site requests | Host and Origin rules (N5) | none known |
| TL5 | Handshake and connection floods | Bounds (N7 item 7), loopback reserve | The LAN page is slow while a flood runs |
| TL6 | Reachable from the internet | Only private addresses of physical interfaces; connections from non-private sources refused (N1) | A router that forwards the port and rewrites the source |
| TL7 | Another service on the same name gets the cookie | named in N5 | open until G10 |
| TL8 | A web-layer bug is now reachable from the LAN | Service stays unprivileged; root actions need the proof at the root side (ADR 0014) | what the service itself may read |

## Amendments this ADR needs when accepted

ADR 0009 (E3, E5, E6, E7, E8, A2 to A4), ADR 0008 decisions 9 (the certificate sends the name and the addresses to whoever connects) and 10, ADR 0010 (U2 lists, U6, U10: health criteria, `crypto/tls`, `IPAddressAllow=`), specification 8.2 and 9.4, AGENT_RULES 5.10 (the default listen address). None is made by DB1; TR1 makes them with the code.

## Draft decisions for the owner (as proposed; decided in A1)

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

## Amendment A1: owner decisions

Accepted by the owner in chat on 2026-11-28 after the review in chat and the second review of 2026-11-28 (private, not in the repository), recorded as **D-C106**. The body above already carries the changes; this list says what they are.

- **As recommended:** D-DRAFT-DB1-01, 03, 06, 07, 10, 13, 14.
- **With changes:**
  - **02:** "physical" means `/sys/class/net/<if>/device` exists and the interface is not a bridge; an IPv4 address without a unique interface is not a LAN address; a LAN listener refuses connections from a source that is not private (N1; second review M4, N12).
  - **04:** the wrong reference to specification 8.2 is gone; ADR 0008 decision 9 is in the list of amendments (N3; N1, N4).
  - **05:** the residual risk of repeated warnings is named in TL2; the SHA-256 of the public key is printed and shown besides the certificate fingerprint (N3; M5).
  - **08:** the device cookie has `Max-Age` 180 days and is set at the setup as well (N6; N7).
  - **09, 12:** connections from an own address count against the loopback reserve; the probe target is only an address the helper can bind, port 8484, the ranges of N1 (N7 item 7, N9; M3, N6).
  - **11:** LAN off is offered only in a session that did not arrive over a LAN listener (N8); the installer writes the setting as the service user (N8; second review N8).
- **Also applied:** the sentence about a responder names the later operation `mdns.install` (N2; second review N3); the line range of N7 item 10; the sentence in N1 that the unit lint no longer guarantees loopback only.
- **Not adopted:** the alternative of the second review that the service checks its own LAN path in `/readyz` instead of the helper (N9 stays).

Nothing of this is implemented; TR1 implements it. Nothing is Verified.

## Amendment A2: spike before TR1 (SPK1) findings

**A2 (SPK1, written 2026-11-29).** A throwaway Go HTTPS server ran on the reference device with the Raspberry Pi OS card, as an unprivileged user, on port 18443 of the private IPv4 address only, for the duration of the test. It was not the service and had none of its limits. **No decision is taken here.** *Device observation (SPK1)*: one device, one image, one moment; the browser results are class D with one Mac. Nothing is Verified.

**The server.** `crypto/tls` and `net/http` of the Go standard library; at start it made an ECDSA P-256 key in memory (never written) and a self-signed certificate by the rules of N3; TLS 1.3 only, HTTP/1.1 only (`NextProtos` `http/1.1`, HTTP/2 switched off).

| Item | Result (device observation, SPK1) |
|---|---|
| **N3 in Go as written** | **Holds.** `x509.CreateCertificate` made the certificate in 2.08 ms. `openssl x509 -text` on the Mac shows: subject `CN=Oarfish`; `notBefore` 48 h before the start; `notAfter` 800 days after `notBefore`; `Basic Constraints: critical, CA:FALSE`; `Key Usage: critical, Digital Signature`; `Extended Key Usage: TLS Web Server Authentication`; SAN `DNS:<name>.local` and the IPv4 address; P-256, `ecdsa-with-SHA256`. Both fingerprints of N3 (certificate, and the `SubjectPublicKeyInfo`), computed in Go, are equal to those `openssl` computes. A reviewer fetched the certificate separately from the Mac and saw the same fields and TLS 1.3 with ChaCha20-Poly1305. |
| **Handshake cost** | Full handshakes, no resumption, client pinned to the certificate. From the Mac over Wi-Fi (round trip about 5 ms): one at a time 47.5 to 52.2 per second, median 18.5 to 19.7 ms; four at a time 165.7 per second, median 23.3 ms. On the device itself (client and server share the four cores): one at a time 88.8 per second, median 10.8 ms; four at a time 256.0 per second, median 14.5 ms. **CPU time of the server per handshake** (from `/proc/<pid>/stat`, connection and HTTP layer included): 5.6 to 8.3 ms. So one handshake costs about as much CPU as 20 to 30 ECDSA signatures of the `openssl` measurement C9. With four at a time, the limit of N7 item 7, the device completed about 256 handshakes per second, so this is about what a handshake flood can make the service do. |
| **Memory** | RSS of a newly started server: 6,464 kB with 0 connections, 8,380 kB with 16 idle TLS connections, 11,980 kB with 64; heap in use 0.8, 2.1 and 3.3 MB. 64 connections cost about 5.5 MB, a little above the *estimate* "below 5 MB" of N7 item 7. The memory is not handed back after the connections close (11,988 kB). After 1,400 handshakes the RSS stayed at about 12.7 MB, and 64 idle connections then added less than 0.1 MB. |
| **Safari** (macOS) | `https://<name>.local:18443/` works: the name resolved, the page loaded after "Website besuchen". The choice was kept after Safari was quit and started again. For the IPv4 address the warning came again: Safari keeps the exception per address, not per certificate. Whether macOS asked for a password was not observed. Where Safari shows the fingerprints was not reported. Whether the name was first tried over IPv6 was not observed; the server had no IPv6 listener, and the page was served over IPv4. |
| **Embedded Chromium browser** (of a desktop application) | Refuses the page with `ERR_CERT_AUTHORITY_INVALID` and offers no way past the warning; the name resolved and TLS was reached. A client like it cannot use the LAN listener; it uses the loopback path (SSH tunnel to `127.0.0.1:8484`), which N1 keeps. |
| **Firefox** | Not tested. |

**Observation for TL2 (SPK1).** The person who tested did **not** compare the fingerprint before continuing, and went straight to the page. This is what TL2 expects and confirms it in practice. **Input for TR1:** the installer text and the notice on the page must make the comparison short and concrete (where to click, which value), and must not depend on the person doing it.

**What changes in the open points of this ADR.** The cost of a Go handshake is measured (the open point of "Not decided here"). Browser behaviour is measured for Safari and one embedded Chromium browser only; Firefox, a full Chromium browser, the IPv6 fallback of N1 with a listener that refuses on IPv6, and mDNS on Ubuntu stay open for TR1. Not measured: the service with its real limits (64, 16 per source, 4 handshakes at a time).

## Amendment A3: TR1c-1 as implemented

**A3 (TR1c-1, written 2026-11-30; D-C113).** The service side of N1, N3, N4, N5, N7 and the service half of N8 and N9. Class C only; nothing is Verified. TR1c-2 does the rest.

**Built (service).** The settings file `/var/lib/oarfish/settings.json` (`internal/settings`; strict decode, schema 1, one key `lan`; absent, unreadable or refused means off; the service only reads it). The address reader (`internal/lanaddr`) applies the five rules of N1 to `/proc` and `/sys` every 30 s. The certificate manager (`internal/tlscert`) makes and renews the certificate of N3, standard library only, and gives both fingerprints (`Fingerprints`). The supervisor (`server.LAN`) binds one HTTPS listener per LAN address and closes it when the address is gone. It is the only code that creates a LAN socket, it needs a loaded certificate, and it refuses any address outside the private ranges again before it binds; there is no wildcard and no plain listener. `server.Gate` holds the bounds of N7 item 7 and `server.TLSListener` does the handshake with its own place and time limit. The handler asks which listener it serves: Host, Origin, cookie, `/healthz` and `/readyz` follow the table of N5 and N7 items 4 and 6. `/healthz` on loopback gains `lan` (N9). The setup token is kept until the setup is done (ADR 0009 A9), and the page takes it out of the address bar. At most 3 live views per session, 8 device-wide.

**Where the design left a choice.**

- *The memory of earlier addresses (N3)* is `tls/addresses.json` (0600): the addresses that were LAN addresses and are gone, with the date they went, at most 8 and at most 30 days old. It is written together with the certificate and never alone, so it adds no write; an address that is only in the old certificate counts as gone from the first check after a start.
- *The 10-minute limit* counts renewals, not the first certificate, so a new address one minute after the first start is not delayed. The clock check of N3 runs with every address pass (every 30 s), so at least every minute; the base is the later of the clock and the commit time of the binary (`version.BuildDate`, set at link time, with a floor date in the source).
- *The name* is the first label of the host name when it is a valid DNS label; otherwise the certificate has the addresses only and the Host check accepts only the address.
- *A full handshake place* closes the connection before TLS (it does not queue). A connection from an own address of the device or from loopback counts against the reserve of 32 and not against the LAN bounds; the own addresses come from the same read as the LAN addresses.
- *Origin on loopback* now also equals `http://` plus the `Host` header, port included (before: host name only). With an SSH tunnel on another local port both carry that port.
- *The refused-Host answer* is the typed error `host_rejected` (JSON) with the two addresses that work, not an HTML page.
- *Setup over the LAN* uses the existing shared limiter until TR1c-2 (the setup lane and the new limiter are N6).

**Measured on the development machine, not the device** (macOS arm64, Go test with the server in a child process, loopback client, TLS 1.3): the server process grew by about 3.7 MB with 16 and 7.2 MB with 64 idle TLS connections, and one full handshake cost 0.41 ms of server CPU time (SPK1 on the device: 5.6 to 8.3 ms and 5.5 MB). The device numbers are TR1d's.

**What TR1d must check on the device** (not verified): the three browsers and the warning flow; the IPv6 fallback of N1 with `<name>.local`; the mDNS name and its `-2` form; the handshake time, CPU and memory with 64 connections under the real limits; that `/sys/class/net/<if>/device` and the routes give the LAN address on the card; the clock after the first synchronisation on a device without a clock battery; and the helper's probe through an own address, which is TR1c-2 code, so only with it.

**Not here (TR1c-2 and TR1c-3, D-C114):** the limiter lanes and the device cookie, the second audit ring and the new audit targets (TR1c-2, A4); the commit-confirmed switch, the helper's LAN criteria and `IPAddressAllow=`, the installer output with both fingerprints and the setup link (TR1c-3).

## Amendment A4: TR1c-2 as implemented

**A4 (TR1c-2, written 2026-11-30; D-C114).** N6, the audit-flood paragraph and items 5 and 10 of N7. Class C only; nothing is Verified. TR1c-3 does the setting, the helper's criteria and the installer.

**Built.** The table L1 to L5 of N6 as written (`internal/auth/lanes.go`); the one hash at a time now serves the waiting lanes in the order L4, L1, L3, L2, the setup last (`gate.go`). The old global limiter is gone; no other code path uses it. The source of a request is the remote address of the connection on a LAN listener, never a header; a request on the loopback listener has none. The device cookie and its key file are as in N6 (`device.go`); the cookie is set after a successful sign-in and after the setup. The second ring `audit/rejected.jsonl` holds `login_failed` and `request_rejected`, with the growing window of N7; the fixed targets `update`, `services`, `power` and `settings` exist, and a refused Host is recorded for every route with its target and for any other path as `-`. Texts: the page and the typed error for a refused Host name the addresses that work now (the `lan` status of N9 on loopback); the sentences about an SSH tunnel appear only for a page opened over loopback (`frontend/src/lib/reach.ts`).

**Where the design left a choice.**

- *L3 backoff.* L3 gets the same backoff as L2 besides its 10 attempts per minute, so a local process that fails five times delays only sign-in on loopback without a cookie.
- *L4 and the administration mode.* The broker's own limiter stays. The service counts the wrong passwords of the mode per session as well and ends the session at the 10th, so one session cannot make more than 9 guesses in a row at either side. The enrolment check (`ConfirmPassword`) takes the session.
- *The end of a session by L4* is answered as `401 unauthenticated` with the session cookie cleared, so every page goes to the sign-in without a new code.
- *A password change* replaces the key but does not give the browser a new cookie; the next sign-in does.
- *Consecutive failures do not age.* As before, only a success resets a count; the wait is bounded by the table.
- *The second ring's window* grows when a kind is seen again before a quiet window has passed; five such windows in a row make the next one 15 minutes, and a quiet window starts again at one minute. Only the second ring has this; the main ring keeps the one-minute window of A4 of ADR 0009.
- *The refused-Host page* is a small fixed page (no script, no echo of the name that was sent) in German or English by `Accept-Language`; an API call gets the typed error.
- *No new request limit for static files.* The lanes cover sign-in, setup and confirmations only.

**What TR1d must check on the device** (not verified): the waits in a real flood from another computer in the network (lane L2 closed, a browser with a cookie still signs in); that the device cookie is kept by Safari, Chrome and Firefox over HTTPS with the `__Host-` prefix and the exception for the self-signed certificate, and that it is not sent after a certificate change; the hash waiting order with real Argon2id costs under a flood (the owner's wait should stay below one hash, 443 ms on the reference device); the size of `rejected.jsonl` under a flood; and the page of a refused Host in the three browsers.

## Amendment A5: TR1c-3 as implemented

**A5 (TR1c-3, written 2026-11-30; D-C115).** N8, N9 and N11, and the probe path of N9 criterion 3. Class C only; nothing is Verified. With it TR1c is complete in the code; TR1d checks the device.

**Built.**

- *Setting (N8).* `settings.json` is schema 2 (schema 1 is still read); besides `lan` it can hold `pending` (kind `lan_on`, `lan_off` or `certificate`, and the previous value) and `notice` (the kind and time of a change that was taken back). Decoding stays strict. `internal/lanset` keeps the one pending change and the 3-minute timer on the monotonic clock; it writes the pending record before it applies the change, takes the change back when the time is over, and at every start rolls a pending record back before any listener opens (`Open` calls nothing on the network). "New certificate" keeps `key.old.pem` and `cert.old.pem` beside the new pair until the confirmation (`tlscert.ReplaceKey`, `KeepKey`, `RestoreKey`, and `RestoreKeyFiles` for the start). `server.LANRuntime` switches the listeners at run time; a new key ends every LAN connection, so none goes on with the old certificate. Audit: `setting_changed`, `setting_confirmed`, `setting_rolled_back`, target `settings`; new results `path_required` and `change_pending`.
- *API.* `GET /api/v1/settings` (state, pending with the seconds left, notice, whether the request came over a LAN listener), `POST /api/v1/settings` (`{"op":"set_lan","lan":"on"|"off"}` or `{"op":"new_certificate"}`), `POST /api/v1/settings/confirm` (`{}`), `DELETE /api/v1/settings/notice`. CSRF, Origin and the JSON type as for every state-changing route; a change and a confirmation need the administration mode of the session (403 `admin_required`); bodies are strict (400 `invalid_request`). Refusals are typed: `change_pending`, `nothing_pending`, `path_required` (LAN off from a LAN session, with the reason), `already_in_state`, `lan_off` (a new certificate while LAN is off), `io_error`, `apply_failed`.
- *Probe path (N9, D-C115 item 2).* `POST /api/v1/session` with an empty JSON object (neither member present) answers `400 invalid_request` before a hash, a limiter slot, a device cookie or an audit entry; any other body is a sign-in as before. `/readyz` on loopback adds `account_file` (the file is read and parsed again; true while no account exists and no file does) and `argon2` (one run on the dummy hash at start, off the request path, lowest lane); `status` stays first.
- *Helper (N9).* `health_lan.go`: when the loopback `/healthz` lists `lan` addresses, the first one in the ranges of N1 is probed on port 8484 (any other address is ignored) with `crypto/tls` pinned to the SHA-256 of the certificate from `lan`, source address = that address, Host and Origin as a browser sends them: criteria 1 to 4 of N9. The address must be bindable as a source (a UDP bind); `EADDRNOTAVAIL` is `lanUntested`. The unit has `IPAddressAllow=localhost 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 fc00::/7`; the lint accepts that text and TR1b-2's. Results (ADR 0010 A26): a failed criterion in the check after the restart rolls back with `lan_failed`; `lan_untested` and `lan_broken_before` are reasons of a successful result.
- *Installer (N11).* `--lan` and `--loopback-only` (exclusive; install only). `settings.json` is written by the service user through `setpriv` (a temporary file, then `mv`, so a link is replaced and never followed): `on` when no file exists, `off` with `--loopback-only`, the option's value with an option, the file left alone otherwise. After the health check it prints the addresses (the name first only where `avahi-daemon` runs), both fingerprints (certificate, public key; upper case with colons), the three steps in the order compare, continue, open, and the link with the token last, to a terminal only; otherwise it prints the command that shows the link. The certificate is read as the service user and piped to `openssl` as root; HTTPS is checked once with `curl --cacert`; a failing check is a warning. The tunnel texts remain only for LAN off. `install.sh` grew from 65,823 to 70,853 bytes.

**SET1-FIX1 (changes the audit targets of N8 and above).** An entry names the setting it is about with a fixed target: `settings/lan`, `settings/certificate` or `settings/update_notice`, for `setting_changed`, `setting_confirmed`, `setting_rolled_back` and the refusals of these (also `admin_required`). `settings` stays where no one setting is known: a confirmation while nothing waits, and a refusal before the body is read (host, origin, CSRF). No target carries a value, a host or an address. Dismissing the rollback notice writes no entry, because it changes nothing in the behaviour of the device. The installer writes `settings.json` in schema 3, keeps `update_notice` (on when there is none), drops `pending` and `notice` when it writes, and writes nothing when the content stays the same.

**SET1 (pointer).** The page that uses the API, the settings schema 3 and the operation `set_update_notice`, which needs no administration mode: D-C119 and [`UI.md`](../UI.md#settings-page-step-set1).

**Where the design left a choice.**

- *Setup mode.* In setup mode the route answers `401 setup_required` before the body is read, so criterion 3 accepts that answer when criterion 2 said `setup_required`; it shows the same layers and costs the same nothing.
- *Which path confirms.* A LAN off needs a confirmation that does not come over a LAN listener (the same rule as for the change); a LAN on and a new certificate may be confirmed over any listener, because both exist after the change. "A session that did not arrive over a LAN listener" is judged per request.
- *A change that cannot be written or applied* is refused, the old value is written back, no timer runs, and the audit entry says `error`. A rollback that cannot be written at start leaves the record, so the next start rolls back again; the run uses the previous value.
- *Where the LAN criteria run.* After the restart (they decide) and in the pre-check (they only inform); never in the check of the rollback target. A LAN path that was broken before and still is after the update commits with `lan_broken_before`. The codes are values of `reason_code`, not a new member, because the strict state decoder of the previous helper refuses unknown members of `state.json`.
- *Residual risk.* A service with LAN on that could not open its listeners lists no address, so only the loopback criteria apply. The helper cannot tell that from a device without a network address.
- *The notice* lives in `settings.json` until the person dismisses it or a new change starts.

**What TR1d must check on the device** (not verified): the real update with the LAN criteria through an own address, including the effect of `IPAddressAllow=` on a connection whose source and destination are the same LAN address, and the time the four requests take; a rollback by a broken LAN path (for example a release whose script has the wrong type) and `lan_untested` with the address taken away; the installer on a real terminal (`setpriv`, `openssl pkey`, `curl --cacert` with the self-signed certificate, `avahi-daemon` detection, the printed fingerprints against the three browsers' warnings); the 3-minute flow for LAN on, LAN off over an SSH tunnel and "new certificate" from a browser, and a reboot in the middle; that a connection with the old certificate is really ended by a new key; and the unit-forms dry run, which reports the new helper unit as refused by the preceding helper (D-C111).

**TR1d-4 (device).** Observed on one device, class D, not Verified, with one failure (no audit entry for a rollback at start; fixed in TR1-FIX3, not yet observed on the device): [INSTALL.md](../INSTALL.md#results-on-the-reference-device-tr1d-4) and [AUTH.md](../AUTH.md#observations-on-the-reference-device-tr1d-4).

## Amendment A6: reachability through the tailnet (G9.4)

**A6 (G9.4 stop point 1, written 2026-12-20; accepted 2026-12-20 with the owner's answers E1 to E4, D-C133).** [ADR 0016](0016-tailscale-plugin.md) T7 chose option (b): Oarfish itself listens on the tailnet, as a core function, after the plugin. This amendment is the design of that step; the owner's answers are at its end.

**Facts it builds on.**

- A LAN listener binds only addresses of physical interfaces in private ranges (N1 rule 1 and 2); `tailscale0` has no `device` entry, so today no listener and no certificate name exists for a tailnet address ([ADR 0016](0016-tailscale-plugin.md) T7, device observation).
- The daemon runs with `--shields-up=true` and `--netfilter-mode=off` ([ADR 0016](0016-tailscale-plugin.md) T8): nothing on the tailnet reaches any port of the device, and the daemon adds no firewall rule.
- The core reads the provider `network.connectivity` (`state`: state, object state, up to 4 addresses, interface) since D-C132 (pull request 120, not merged when this was written), and checks the answer with its own decoder.
- `oarfish.service` has no `IPAddressAllow=`; the update helper's unit allows loopback and the private ranges of N1 only, and its health criteria (N9) use the loopback and one LAN address.

**T-1. Which address is a tailnet address.** An address of the device on which a tailnet listener may open. All of: (1) it is one of the addresses in the last `state` answer of an active provider whose `state` is `connected`; (2) it lies in `100.64.0.0/10` or `fd7a:115c:a1e0::/48`; (3) `/proc` shows it on the interface that the same answer names (`if_inet6` for IPv6; for IPv4 the rule 5 of N1, the most specific connected network, on that interface); (4) it is not a LAN address. The provider is asked when the service starts with the setting on, when the setting is switched on, when the plugin list changes and every 5 minutes; the addresses in `/proc` are read every 30 s with the LAN addresses, so a vanished address closes its listener within 30 s. *Estimate:* one provider answer every 5 minutes, kept by the host for its minimum age; no measurable idle CPU.

**T-2. The listener.** The supervisor of N1 opens one HTTPS socket on port 8484 per tailnet address, with the same certificate, the same TLS rules (N5), the same connection bounds (N7 item 7) and the same handler. A tailnet listener **closes before TLS** every connection whose source is not in `100.64.0.0/10` or `fd7a:115c:a1e0::/48`. No wildcard socket, no plain listener, and no tailnet listener without a loaded certificate (ORB-SEC-011). A request over it is marked as coming over the tailnet; the page shows that path like a LAN path.

**T-3. The certificate.** The certificate of N3 names the tailnet addresses too, under the same renewal rules (at most one renewal per 10 minutes, kept key, two fingerprints). Consequence the person sees: switching tailnet access on renews the certificate once, so the browser warning comes again on the LAN as well; the key fingerprint stays the same. The node's DNS name of the tailnet (`<label>.<tailnet>.ts.net`) is **not** named in G9.4: it is data of the daemon, the device cannot resolve it (`--accept-dns=false`, ADR 0016 T8), and it would put the tailnet's name into a certificate that every LAN browser sees.

**T-4. Sign-in, lanes and the loopback assumptions.** Unchanged in kind: the sign-in, CSRF, the Host and Origin checks per listener (N5), the administration mode and its grant (ORB-TS-009: the tailnet is a network, not an identity). The lanes of N6 count a tailnet source like a LAN source: L2 per source, in the same global bound as the LAN, so a busy tailnet cannot lock out a known browser (L1), a session (L4) or loopback (L3). The twelve answers of N7 treat a tailnet request like a LAN request; `/healthz` over the tailnet answers like over the LAN, `/readyz` stays loopback only.

**T-5. The setting `tailnet_access`.** A new key of `settings.json` (schema 4), values `on` and `off`, default **off**, also after an update and when the plugin is installed. It is offered only while the plugin is active and its daemon is `managed` (set up or taken over by Oarfish): Oarfish does not change the flags of a daemon it only uses (`in_use`, ADR 0016 T5). Changing it needs the administration mode and follows N8: commit-confirmed with 3 minutes, a pending record that a restart rolls back, the audit target `settings/tailnet`. "On" may be confirmed over any path; "off" is offered and confirmed only in a session that did not arrive over the tailnet. With the setting on and the provider not connected, nothing listens and the page says why.

**T-6. The daemon's side (owner question E1).** For a connection from the tailnet to reach port 8484, the daemon must let it in. Two ways exist:

| | (i) `shields-up` follows the setting, `netfilter-mode=off` stays (recommended) | (ii) `netfilter-mode=on` |
|---|---|---|
| What changes | The fixed argument list of `up` gets a second form with `--shields-up=false`, used only while `tailnet_access` is on; off and on are a new `up` with the same fixed list otherwise | The daemon writes its own firewall chains: it accepts everything on `tailscale0` and drops spoofed tailnet sources on other interfaces |
| Firewall of the device | Untouched by Oarfish and by the daemon | Changed by the daemon, outside Oarfish's catalogue; ORB-NET-005 needs the dialog to name it, and it can bypass a firewall the person set up (UFW) |
| What else is reachable from the tailnet | Every service of the device that listens on all addresses, for example SSH on port 22 | The same, because the accept rule is for the whole interface |
| A host firewall that blocks `tailscale0` (UFW by default on Ubuntu when enabled) | Blocks port 8484 too; nobody can confirm over the tailnet, so the change is taken back after 3 minutes and the page says that a firewall of the device may block it | Bypassed |
| Undo | `tailnet_access` off, or "Trennen", or the rollback: `up` with `--shields-up=true` | Chains stay until `down` or the daemon's cleanup |

**Recommendation (i).** Oarfish changes no firewall, the daemon changes none either, and the person's firewall keeps the last word. Neither way limits the tailnet to port 8484; that limit belongs in the tailnet's own access rules, which the person controls. The dialog before "on" says so plainly:

> Geräte in Ihrem Tailnet erreichen Oarfish dann unter https://100.x.y.z:8484. Die Anmeldung bleibt nötig. Auch andere Dienste dieses Geräts, die auf allen Adressen lauschen, zum Beispiel SSH, sind dann aus Ihrem Tailnet erreichbar. Beschränken können Sie das in den Zugriffsregeln Ihres Tailnets. Bestätigen Sie die Änderung innerhalb von 3 Minuten über die neue Adresse oder hier, sonst nimmt Oarfish sie zurück.

The host inventory (ADR 0015 P10 H1) already names an active firewall; when it names one, the dialog adds: "Auf diesem Gerät ist eine Firewall aktiv. Sie kann den Zugriff aus dem Tailnet blockieren."

**T-7. What this costs in the privileged parts.** The daemon's shield is a fact the broker keeps, not an argument of each call, because the plugin's "Verbinden" runs `up` too and must not close the tailnet path again. As built (see "G9.4 as built" below): two operations of the class `tailscale` for a `managed` daemon, `tailscale.shields_down` (grant of the administration mode) and `tailscale.shields_up` (the core's own, no grant); the kept value is a marker file of the broker; `login_start` and `up` carry it. The worker vectors and the catalogue rows are in the signed component set, so the switch works only with the **next component set** after G9.4 is merged (owner answer E4). The core part (T-1 to T-5) needs no root and is inert until then.

**T-8. Update health.** The helper's criteria (N9) do not use the tailnet path, and its unit's `IPAddressAllow=` is not widened: an update never depends on the tailnet, and a broken tailnet path does not roll back an update. The service lists the tailnet addresses in `/healthz` on loopback under a new member `tailnet`, which the helper ignores.

**T-9. Not in G9.4.** The vendor's `serve` and `funnel`, any access from the internet, a DNS name in the certificate, a tailnet listener on a daemon that Oarfish does not manage, a firewall rule written by Oarfish, the exit node (G9.5).

**Tests the code must bring (class C).** The address rule of T-1 with fixtures (a tailnet address on another interface, outside the ranges, not in the provider's answer, the provider not connected); the source filter before TLS; the certificate names with and without tailnet; the setting with commit-confirmed, rollback at start, "off" refused over the tailnet; the worker's two vectors and the refusal of any other value; the dialog texts in both languages.

**What only a device can show (class D, owner's devices; not verified).** On the Raspberry Pi Zero 2 W with Raspberry Pi OS and on the Raspberry Pi 5 with Ubuntu, each with a second device in a test tailnet: sign-in over `https://<tailnet address>:8484` works and the administration mode is needed as on the LAN; the certificate warning names the tailnet address; confirming over the tailnet keeps the change, not confirming takes it back after 3 minutes and closes the listener; "Trennen" while signed in over the tailnet cuts the session and the LAN path still works; SSH from the tailnet is reachable exactly while the setting is on (to see that the dialog is right); on Ubuntu with UFW enabled the change is taken back and the page names the firewall; an update with the setting on commits; `nft list ruleset` and `iptables -S` are the same before and after.

**G9.4 as built (2026-12-20; class C, nothing on a device; not released).** Where the build is more exact than T-1 to T-8:

- *Addresses (T-1).* The core reads the addresses from the broker's `tailscale.status`, the source the provider reads too, so no plugin process has to run. The interface name is not in that answer, so rule (3) is: an IPv6 address must be in `if_inet6` on an interface that is not physical; an IPv4 address must be a local address of the device in `fib_trie` (the kernel's local table has no interface, and the daemon's routes are not in the main table that `/proc/net/route` shows). Both must be in the ranges and must not be a LAN address (`lanaddr.Reader.Tailnet`).
- *Listener (T-2, T-4).* `TailnetTLSListener`: the gate takes a source from a tailnet range only (an own address of the device counts against the reserve, as on the LAN) and shares the LAN bounds. The certificate store never remembers a tailnet address, because its file keeps private addresses only.
- *Setting (T-5).* `settings.json` schema 4 is written only while the setting, or a change or notice of it, is in the file; otherwise the service writes schema 3, which a release before G9.4 still reads. The installer writes schema 3 and so switches the setting off; the next start brings the shield up. On needs LAN access on, the two operations in the broker, the active plugin, a `managed` daemon and a connected one; it waits 3 minutes and may be confirmed over any path. Off is applied at once without a confirmation (it cannot cut the person off, because it is refused over the tailnet). LAN off is refused while the setting is on (`tailnet_on`), because the tailnet listeners live with the LAN ones.
- *Keeping in step (T-7).* Every 5 minutes, and once at the start after the rollback of a pending change: with the setting on and its prerequisites met, the addresses are read again; otherwise the listeners close and `tailscale.shields_up` is sent (at the start always, later after something was open, and again after a failure). When the plugin is no longer active, the daemon is no longer `managed` or the broker lost the operations, the service switches the setting off itself and leaves the notice "taken back" (`DropTailnet`, audit `setting_rolled_back`, target `settings/tailnet`); a broker that does not answer for a moment does not end it. `tailscale.shields_up` passes an inactive plugin and the switch against plugins, because bringing the shield up is always safe.
- *Health (T-8).* No new member in `/healthz`: the `lan` member lists LAN addresses only, and the helper's strict decoder stays as it is.
- *Kept shield.* A file `tailscale-shields-down` in the broker's state folder; any other form, or none, is up. A broker of an earlier component set ignores it and brings the shield up with its next `up`. A new installation or a takeover removes it.
- *Not built.* The firewall sentence of T-6 is always shown, not only when the inventory names a firewall.

**Owner answers (2026-12-20, D-C133).**

- **E1.** (i): `shields-up` follows the setting, `netfilter-mode=off` stays, nobody changes the firewall.
- **E2.** One certificate; it names the tailnet addresses too, and the browser warning comes once more after switching on.
- **E3.** The setting exists only for a `managed` daemon.
- **E4.** G9.4 is built now and ships with the next component set that is due anyway; no own release only for it.

## Amendment A7: a new device name (ONB2)

**A7 (ONB2 design stop, written 2026-12-22; proposed, accepted with D-C137 when its pull request is merged).** The person can change the device name in the first-start assistant and on the page Einstellungen (specification ORB-ONB-006). The operation at the root side and the facts from both cards are in [ADR 0014 A9](0014-privileged-system-service.md#amendment-a9-the-device-name-as-a-typed-operation-onb2). This amendment says what the change means for N2, N3, N5 and N8. Nothing is Verified.

**H-1. Where the service takes the name from.** N2 reads `/proc/sys/kernel/hostname`. The service runs with `ProtectHostname=yes`, so that file is a copy from the start of the service (observed on both cards); a restart would show the new name, but a restart signs everybody out ([`AUTH.md`](../AUTH.md#what-changes-for-a-device)). So: **after a successful operation of ADR 0014 A9 the service reads the static name from `/etc/hostname`**, which the system has just written, checks it with the name rule, and uses it in place of the name from its start, until its next start. Nothing is restarted and no unit file changes; sessions and the administration mode stay. A name changed outside Oarfish is seen at the next start of the service, as before.

**H-2. The change waits for its confirmation (N8, ORB-SEC-012).** A new kind `hostname` of the pending change:

1. The page sends the new name with the administration mode. The service refuses while another change waits, while an update runs, and when the broker does not name the operations (ORB-GEN-004: the page then shows the name without "Ändern").
2. The service writes the pending record (kind, time; **not the name**) and sends `system.hostname_set`. On success it takes the name as in H-1, makes the certificate anew (H-3) and starts **3 minutes**.
3. A confirmation is a request of a signed-in session with the administration mode over **any path that works now**: an address, or the new name. The service then sends `system.hostname_confirm` and drops the pending record.
4. Without one, the service sends `system.hostname_revert`, takes the name as in H-1, makes the certificate anew, and leaves the notice "taken back".
5. **A restart, crash or reboot while it waits:** at its start the service finds the pending record and sends `system.hostname_revert` before any LAN listener opens. When the broker cannot do it (it lost the operations by a rollback of the component set, or it fails), the pending record becomes the notice "could not be taken back" and the page says plainly that the new name stays.

`settings.json` carries the kind only while such a change or its notice exists, in a new schema number; otherwise the service writes the schema it wrote before, which an earlier release still reads (the rule of A6).

**H-3. The certificate (N3).** A new name is a change by the person, and its rollback follows within 3 minutes; the limit of one renewal per 10 minutes would leave a certificate with the wrong name. **A renewal for a name change of H-2 is made at once, outside that limit.** It is bounded by the operation's own limit (6 per hour) and by the one pending change at a time: at most two certificates per change, each two small files. The key stays, so the key fingerprint stays; the certificate fingerprint changes, the browser warns once more, and the notice of N3 appears. The certificate names the new name only; while the change waits, a browser that still uses the old name gets a certificate without it, which is right, because the name no longer points here.

**H-4. The Host check (N5).** It follows the name of H-1 at once. A request under the previous name gets the existing answer `host_rejected` with the addresses that work.

**H-5. The name in the network (N2).** Oarfish still answers no mDNS. Where the system's responder runs (`avahi-daemon` on Raspberry Pi OS), the root side restarts it so that it publishes the new name (ADR 0014 A9.3 item 5). Where none runs (the Ubuntu card), no `<name>.local` exists before or after, the dialog shows addresses only, and nothing is installed (`mdns.install` stays "later"). When another device has the name, the responder publishes another form that the service does not learn; the addresses work, and the 3 minutes protect the person.

**H-6. What the person sees.** Before, one dialog, in simple words: the new name; "Oarfish ist danach unter https://<neu>.local:8484 erreichbar" only where a name works today; the addresses that keep working; "Der Browser warnt einmal neu, der Fingerabdruck des Schlüssels bleibt gleich"; while a Tailscale daemon runs, "Das Gerät heißt dann auch in Ihrem Tailnet so"; and "Bestätigen Sie innerhalb von 3 Minuten, sonst stellt Oarfish den alten Namen wieder her". After: the countdown with one button and the link to the new address, which the page never follows by itself. A person who came by the old name confirms by opening an address or the new name and signing in there; the session by an address is untouched.

**H-7. Tailscale.** The daemon's fixed arguments carry no host name ([ADR 0016 A2](0016-tailscale-plugin.md#amendment-a2-g91-and-g92-as-implemented)), so the node takes the system's name: its name in the tailnet and the tailnet's DNS name follow, also for a daemon Oarfish only uses. Tailnet addresses, the tailnet listeners, the certificate names of A6 T-3 and the setting `tailnet_access` do not change, and a rename calls no Tailscale operation.

**H-8. Other places that show the name.** The Dashboard and the first-start assistant read the same name as H-1 (the metrics answer, member `hostname`), so they change at once. The router's list changes with the next DHCP lease; Oarfish changes no DHCP setting.

**Tests the code brings (class C).** The whole flow against a fake broker: confirm over an address and over the new name; no confirmation; a restart while it waits; a broker without the operations; a broker that fails the revert; the certificate names and the count of renewals in each phase, inside the 10 minutes; a session and its administration mode that survive; the Host check before and after; the settings file in both schemas; no name in any log line, audit entry or error text.

**What only a device can show (class D, both cards; not verified).** The time until the new `.local` name answers on Raspberry Pi OS and that the old one stops; that every address works throughout; the browser's behaviour under the old and the new name; the certificate in each phase; the rollback after 3 minutes, after a restart of the service and after a reboot; the name after a reboot (cloud-init); the node name in the tailnet; that no record holds a name.

**As implemented (class C, 2026-12-22).** H-1 to H-8 as written. `POST /api/v1/settings` takes `{"op":"set_hostname","hostname":"<name>"}`; the settings answer has the member `hostname` (`name`, `reason`, `local`, `tailscale`). `reason` is `broker_unavailable`, `needs_component_set` or `not_supported`, or empty. `local` and `tailscale` only look whether the sockets `/run/avahi-daemon/socket` and `/run/tailscale/tailscaled.sock` exist. The notice kinds are `hostname` (taken back) and `hostname_kept` (could not be taken back); settings schema 5 is written only while one of them, or the waiting change, is in the file. The audit target is `settings/hostname`. A service from before this step cannot read schema 5 and starts with LAN access off, as with every newer schema; this can only happen when an update is rolled back while a change of the name waits or its notice is still shown. A page opened under the old name cannot confirm; it links to the addresses that work.

**As observed (class D, `v0.1.0-alpha.28`, 2026-12-22, one Raspberry Pi with Raspberry Pi OS and one with Ubuntu 26.04).** Setting and confirming a name worked on both: the static and the running name, the line of `/etc/hosts` and the certificate followed within seconds, the service kept running, and no record of Oarfish held a name. **The rollback after 3 minutes failed on both** with `bad_request` and the notice `hostname_kept`: the service sent `system.hostname_revert` with the correlation ID of the change, and the broker takes an ID for one worker operation only (ADR 0014 A4). The service now sends an ID of its own and writes one log line that carries both; the broker and the worker do not change. The node name in the tailnet did not follow at once, as H-7 expected: minutes after the change it was still the previous one. After a reboot of both boards the static and the running name, `/etc/hosts` and the certificate still carried the new name, and the node name and the DNS name in the tailnet had followed. The dialog therefore says that the new name applies in the tailnet only after a restart. **The corrected rollback works (class D, `v0.1.0-alpha.30`, 2026-12-24, the same two boards):** 3 minutes after an unconfirmed change the previous name, the line of `/etc/hosts` and a certificate with that name were back, and the service was not restarted. The certificate changes with the rollback too, so the browser warns a second time and the open page cannot read the state before that; the page now says so and offers to reload.

## Amendment A8: cable and wireless in one network

**A8 (written 2026-12-23; proposed, accepted with D-C139 when its pull request is merged).** *Device observation:* on a Raspberry Pi 5 with Ubuntu, `eth0` and `wlan0` were both connected to the home network. Both held an address in the same /24, the page was not reachable in the home network, and the LAN access closed within 30 seconds of the second interface coming up and returned about 30 seconds after `wlan0` was switched off. One device, one moment; nothing is Verified.

**Cause.** Rule 5 of N1 took an IPv4 address only when the connected network of exactly one interface contained it. Two physical interfaces in one network both contain every address of it, so none was taken.

**What rule 5 was for.** The network page gives an address to the most specific connected network, which can put a tunnel's /32 on `wlan0` (N1, rule 5, **Fact** `collector.go:786-796`). The danger is a **non-physical** interface (tunnel, bridge, veth) whose route lies inside the network of a physical one, not a second physical interface.

**Change.** Rule 5 reads: an IPv4 address is a LAN address only when **every** interface whose connected network contains it is physical in the sense of rule 1. Rules 1 to 4 and the private ranges are unchanged. IPv6 is unchanged (it carries its interface).

**Security.** (a) A tunnel, bridge or veth route in the network still keeps the address out, so the case that rule 5 guarded against stays refused (tests). (b) Both addresses are private addresses of physical interfaces; the listener binds each address on its own and refuses sources that are not private (N1, N7 item 7), so the set of hosts that can connect does not grow: they are the hosts of the one network both interfaces share. (c) The certificate gets the names of both addresses (N3); the fingerprints do not change. (d) Wireless access in a different network from the cable is not affected; it is already two networks. (e) Adding a route to a physical interface's network needs root.

**What it does not do.** It does not choose a "better" interface and does not switch one off. If one of the two goes away, its listener closes within 30 seconds as before.

**Release.** The change is in the service only (`internal/lanaddr`). No unit, helper, broker or catalogue changes, so **no new component set** is needed. Tests (class C): two physical interfaces in one network give both addresses; a bridge and a physical interface give none; the case with a tunnel route is unchanged. Not checked yet on a device: the page over both addresses on the Raspberry Pi 5 and the Raspberry Pi Zero.

## Amendment A9: an own certificate authority for the person's computers and phones

- Status: **Accepted** (2026-12-26, owner decision; D-C161). Changes N3, whose first alternative was rejected for TR1 and "may be offered later as a deliberate download". Nothing is Verified.

**Change.** On the settings page the person can switch an **own certificate authority** on. It is off by default. While it is on, the certificate of N3 is signed by it instead of by itself. A person who installs the authority once on a computer or phone sees no warning on it, also by IP address and also after a renewal or an address change.

| Question | Decision |
|---|---|
| Who makes it | The service, with the standard library, as the leaf of N3. No root process, no new component set, no catalogue change. |
| Algorithm, life | ECDSA P-256; authority 10 years, the certificate it signs 397 days, renewed by the rules of N3 (and at once when the authority is switched). |
| Limits | `CA:TRUE`, path length 0, `serverAuth`, **critical name constraints**: DNS `local`; IP 10/8, 172.16/12, 192.168/16, 100.64/10 (tailnet), fc00::/7. |
| Name | `Oarfish CA <hostname>`, so that two devices can be told apart. A new device name keeps the authority. |
| Where | `tls/ca.pem` and `tls/ca-key.pem` (0600, user `oarfish`). The two files **are** the setting: `settings.json` keeps its form, and an older release goes on with the certificate it finds. |
| Download | `GET /ca.crt`, without sign-in: it is public data. 404 while off or while LAN access is off. The page shows its SHA-256 fingerprint and a QR code. |
| Switching | `POST /api/v1/settings` `{"op":"set_own_ca"}`, administration mode, audited as `settings/certificate`. Not commit-confirmed: a browser warning can be passed, so nobody is locked out. |
| Off | Deletes the key and the authority. On again makes a new one; the person removes the old one from their computers and phones. |

**The risk that remains.** The authority's key can be read by the process that faces the network. Who takes over that process can make certificates that the person's computers and phones accept, **within the constraints**: any `.local` name and any private or tailnet address, for example the address of the router at home. Public names are excluded. The constraints hold only where the client enforces them on an authority the person added: Chromium does; macOS 27.2 does (checked 2026-12-26 with `security verify-cert`: a home address and a `.local` name were accepted, a public address and a public name refused, and the same two were accepted under an authority without constraints); iOS is **assumed** to behave like macOS; some Android versions may not. Keeping the key with the root side would narrow this and needs a new component set; it is not part of this step.

**The first load.** The authority is downloaded over a connection the client does not yet trust. A machine in the middle could hand out another one, without constraints. The person compares the fingerprint of the installed certificate with the one on the page, best over a path they already trust.

**Not checked.** That iOS installs a profile after the warning was passed, and the steps on each system, are to be tried on real devices.

## Amendment A10: HTTPS for apps whose page needs it

- Status: **Proposed** (2026-12-26, D-C163; accepted by the merge). Nothing is Verified.

**Why.** The web vault of Vaultwarden uses the browser's cryptography, which a browser gives only to a secure context. Apps are served over plain HTTP on the home network, so its page would not work there.

**Change.** An entry of the app list may require `https`. The root side then publishes its port on **loopback only**. The service answers the same port number with HTTPS on each address where it has a listener of its own (N1, A6), with the certificate of N3 or A9, and passes each request on to loopback.

| Question | Decision |
|---|---|
| Who terminates TLS | The service. The certificate key stays with it; no app and no container gets a key. A person who trusts the own authority (A9) trusts these apps too. |
| Alternatives | TLS inside the container needs a second certificate and key in a folder of the app (a second warning, or Oarfish's key in a foreign image); a second proxy container needs more memory and its own certificate. |
| Which ports | Only ports of the range of apps (8080 to 8099) of containers that the root side marks `https`. The service keeps them in its state directory (`apps-https`) and takes them from each full list of containers. A port is given up before a new app takes it. |
| Sign-in | None by Oarfish: the app has its own. |
| Cookies | A browser sends the cookies of a host to every port. The service removes the cookies of Oarfish from each request and from each `Set-Cookie` of the answer. A page of the app is another origin than Oarfish, and the CSRF check of Oarfish asks for the same origin. |
| Names | The Host check of N5, with the app's port. |
| Limits | A gate of its own (96 connections, 32 per source), so that an app never takes Oarfish's connections. Header timeout and idle timeout; no time limit for a request, because of uploads and the open connection for notices. |
| Log | Nothing of a request is logged; an address can hold a token. |
| LAN off | The app is reachable from the hardware itself only (loopback, plain HTTP). |

**The risk that remains.** The process that faces the network now also carries the traffic of such an app. A fault in Go's reverse proxy would be reachable there. A request to the app's page passes through memory of the service; Vaultwarden encrypts the vault in the browser, so the service sees the encrypted vault and the sign-in hash, not the master password.

## Amendment A11: plain HTTP is redirected

- Status: **Accepted** (2026-12-27, owner request; D-C167). Changes the point of N1 about plain HTTP, and D-C70 item 6 as far as this answer. Nothing is Verified.

**Change.** Plain HTTP sent to an HTTPS port of a LAN or tailnet listener gets `307 Temporary Redirect` to the same host, port, path and query with `https://`.

| Question | Decision |
|---|---|
| Which requests | `GET` and `HEAD`. Every other method keeps the fixed `400` line, so that a client that sends data over `http://` is noticed and does not send it again by itself. |
| The one exception | While the own certificate authority of A9 is on, `GET` and `HEAD` for `/ca.crt` with such a `Host` get the certificate itself. A phone cannot load it over a connection it does not trust yet. It is public data; a machine in the middle can swap it, so the person compares the fingerprint (A9, "The first load"). Changes the acceptance of ORB-SEC-011 (specification 0.4.32). |
| Which addresses | The `Host` header must be one label with `.local`, or the literal address the connection arrived at, with the port of the listener. Anything else keeps the `400` line, so the answer never leads elsewhere. |
| What it carries | `Location`, `Cache-Control: no-store`, `Content-Length: 0`, `Connection: close`. No cookie, no device data except the certificate of the exception; no handler sees the request. |
| Permanent, HSTS | Neither. A browser must not remember it beyond the visit: LAN access can be switched off, and a certificate warning must stay passable. |
| Bounds | As N7: the gate, at most 8 KiB of the request, 2 s to read it and 2 s to answer. |
| Ports | Only the ports Oarfish listens on with TLS. Port 80 stays closed, so an address without a port is not redirected. Loopback stays plain HTTP. |

**The risk that remains.** The first request travels unencrypted, as it did before. A machine in the middle can answer it with anything. The session cookie has `Secure` and is not sent with it.

**N10 as built** (2026-12-27): the operation `network.wifi` (catalogue 33), a worker of the class `netread` with two nl80211 requests (GET_FAMILY, a dump of GET_INTERFACE), standard library only. It needs a session and no grant, at most 20 runs in the window of the rate limit; the service keeps an answer for 30 seconds. The name is in no log, record or audit entry, and no hardware address is in the answer. Route `GET /api/v1/network/wifi`. Not run on hardware.
