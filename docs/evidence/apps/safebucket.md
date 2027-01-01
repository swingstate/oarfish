# Evidence: Safebucket

| | |
|---|---|
| App version | `ghcr.io/safebucket/safebucket@sha256:d6687abe2eb32dcabccc4a4612995d03113b4cbd813ea6a845078fed87df7dc4` |
| Hardware | Raspberry Pi 5 Model B, 4 GB (`raspberry-pi-5`), apps on the microSD card |
| System | Ubuntu Server 26.04 (`ubuntu 26.04`) |
| Oarfish | v0.1.0-alpha.33, published release with its signed component set 12, app list 2 as carried by that set |
| Date | 2026-12-26 |

Checks of [ADR 0023](../../adr/0023-app-list-and-own-containers.md) C. Changes were made on the page Apps of the published release; memory, network and isolation were read on the hardware.

| # | Result | What was seen |
|---|---|---|
| V1 | passed | Added on the page by the owner, who signed in and uploaded a file |
| V2 | passed | Stop, start, restart on the page in at most 3 s each; after a reboot of the hardware the app came back by itself |
| V3 | passed | Removed and added again: account, bucket and file still there |
| V4 | not applicable | First listed version |
| V5 | passed | 61 minutes after it was added again, requests every 17 s, none failed. Memory at most 239 MB of 403 MB for the app, 168 MB of 403 MB for its store. At least 2,723 MB of memory stayed available, no process was ended for lack of memory, Oarfish answered within about 0.02 s |
| V6 | passed | Firewall rules, routes and Tailscale settings unchanged. The differences are the ports of the apps, the lower limit for ports of ordinary users (53 while Pi-hole is installed), and values that change with every start |
| V7 | passed | Oarfish on loopback refuses the connection. The app reaches the HTTPS address in the home network like any other device there, and the API refuses it without sign-in. App and store see only their own folder each, and the store one read-only file with its keys |

V5 and V6 were measured with seven apps installed at the same time: Audiobookshelf, Jellyfin, Navidrome, Pi-hole, Safebucket, Syncthing and Uptime Kuma. This is no statement about the security of the app's code.

## Known limit: large uploads in Safari

Seen on 2027-01-01 on the same hardware and image, with a file of 127 MB sent from Safari on a Mac. Safebucket sends a file over 64 MiB in parts, up to four at a time, straight to its store. In two attempts both parts lay complete in the store and the browser never asked to finish the upload, so the progress stayed at 100 %. In the second attempt a capture on the hardware showed a `200` answer for both parts, and the network view of Safari showed one of the two requests still waiting. The same file went through in Chrome. Why Safari leaves the request open is not known. Oarfish names this in the details of the app.
