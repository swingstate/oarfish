# Evidence: Jellyfin

| | |
|---|---|
| App version | `docker.io/jellyfin/jellyfin@sha256:fea863d0cd9ec445985d9c75fc6ed64e38a1d2766cf0c250a33d553f4fc1b771` |
| Hardware | Raspberry Pi 5 Model B, 4 GB (`raspberry-pi-5`), apps on the microSD card |
| System | Ubuntu Server 26.04 (`ubuntu 26.04`) |
| Oarfish | v0.1.0-alpha.33, published release with its signed component set 12, app list 2 as carried by that set |
| Date | 2026-12-26 |

Checks of [ADR 0023](../../adr/0023-app-list-and-own-containers.md) C. Changes were made on the page Apps of the published release; memory, network and isolation were read on the hardware.

| # | Result | What was seen |
|---|---|---|
| V1 | passed | Added on the page, account and library set up by the owner, a test recording was found and played |
| V2 | passed | Stop, start, restart on the page in at most 12 s each; after a reboot of the hardware the app came back by itself |
| V3 | passed | Removed and added again: account, library and play count still there |
| V4 | not applicable | First listed version |
| V5 | passed | 61 minutes, 216 requests, none failed. Memory at most 337 MB of 1611 MB. At least 2,723 MB of memory stayed available, no process was ended for lack of memory, Oarfish answered within about 0.02 s |
| V6 | passed | Firewall rules, routes and Tailscale settings unchanged. The differences are the ports of the apps, the lower limit for ports of ordinary users (53 while Pi-hole is installed), and values that change with every start |
| V7 | passed | Oarfish on loopback refuses the connection. The app reaches the HTTPS address in the home network like any other device there, and the API refuses it without sign-in. Only its three own folders are visible |

V5 and V6 were measured with seven apps installed at the same time: Audiobookshelf, Jellyfin, Navidrome, Pi-hole, Safebucket, Syncthing and Uptime Kuma. This is no statement about the security of the app's code.
