# Evidence: AdGuard Home

| | |
|---|---|
| App version | `docker.io/adguard/adguardhome@sha256:3b4649c9b1488ba0f4aca57c9a054bf70af1d712d34accd061c7d6fb7e450eb5` |
| Hardware | Raspberry Pi Zero 2 W (`raspberry-pi-zero-2-w`) |
| System | Raspberry Pi OS Lite 64-bit, 13 (`raspberry_pi_os 13`) |
| Oarfish | v0.1.0-alpha.33, published release with its signed component set 12, app list 2 as carried by that set |
| Date | 2026-12-26 |

Checks of [ADR 0023](../../adr/0023-app-list-and-own-containers.md) C. Changes were made on the page Apps of the published release; memory, network and isolation were read on the hardware.

| # | Result | What was seen |
|---|---|---|
| V1 | passed | Added on the page, set up by the owner, answers DNS questions and blocks a known advertising name |
| V2 | passed | Stop, start, restart on the page in under 4 s each; after a reboot of the hardware the app came back by itself |
| V3 | passed | Removed and added again, the settings file was unchanged and the settings applied |
| V4 | not applicable | First listed version |
| V5 | passed | 61 minutes, 1,491 requests to both apps, to the DNS service and to Oarfish, none failed. Memory at most 50 MB of 268 MB. At least 174 MB of memory stayed available, no process was ended for lack of memory, Oarfish answered within about 0.01 s |
| V6 | passed | Firewall rules and Tailscale settings unchanged. The differences are the ports of the two apps, the lower limit for ports of ordinary users (53 while AdGuard Home is installed, 1024 again after its removal), and values that change with every start (temporary UDP ports, link-local address, MTU of a learned route) |
| V7 | passed | Oarfish on loopback refuses the connection. The app reaches the HTTPS address in the home network like any other device there, and the API refuses it without sign-in. Only its two own folders are visible |

V5 and V6 were measured with Excalidraw and AdGuard Home installed at the same time. This is no statement about the security of the app's code.
