# Evidence: PhotoPrism

| | |
|---|---|
| App version | `docker.io/photoprism/photoprism@sha256:36c7e41be3a4acb6270e69c47613520cb3a6fd3938c118291d3c3203404bfb46` |
| Hardware | Raspberry Pi 5 Model B, 4 GB (`raspberry-pi-5`), apps on the microSD card |
| System | Ubuntu Server 26.04 (`ubuntu 26.04`) |
| Oarfish | v0.1.0-alpha.34, published release with its signed component set 13, app list 5 as carried by that set |
| Date | 2026-12-27 |

Checks of [ADR 0023](../../adr/0023-app-list-and-own-containers.md) C. The owner made the changes on the page Apps of the published release; the results, memory, network and isolation were read on the hardware.

| # | Result | What was seen |
|---|---|---|
| V1 | passed | Added on the page by the owner; one picture uploaded, imported and shown in the search |
| V2 | passed | Stop, start, restart on the page; after a reboot of the hardware the app came back by itself and showed the picture |
| V3 | passed | Removed and added again with the data kept: library and picture still there |
| V4 | not applicable | First listed version |
| V5 | passed | 61 minutes, 432 requests to the app, none failed. Memory at most 143 MB of 3221 MB, with one picture in the library and no import running. At least 3,012 MB of memory stayed available, no process was ended for lack of memory, Oarfish answered in under 0.01 s |
| V6 | passed | Firewall rules, routes and Tailscale settings unchanged. The differences are the ports of apps that were installed at the time, the addresses the file sharing service took after the reboot, and values that change with every start |
| V7 | passed | Oarfish on loopback refuses the connection. The app reaches the HTTPS address in the home network like any other device there. Only its three own folders are visible |

V5 was measured with Navidrome, Pi-hole, Safebucket and Uptime Kuma installed at the same time. **Not measured:** the memory during the import of a large library. This is no statement about the security of the app's code.
