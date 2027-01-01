# Dashboard and metrics (Gate G5)

The Dashboard page shows live values of the device without a page reload: host name, board, SoC, operating system, uptime, CPU (usage, load, frequency, governor), memory and swap, temperatures, storage per file system, network interfaces, and prioritised alerts that name cause, impact and next step. The normative sources are specification 6.3 (ORB-DASH-001..007), 7.2, 8.7 and 11. The design decisions are recorded in [ADR 0008](adr/0008-dashboard-metrics.md) (Accepted, D-C31 to D-C41).

Scope: read-only collection from files, the two API endpoints, the alert rules, the Dashboard page, and the listen guard of decision D-C29. Since Gate G5.1 both endpoints need a session ([`AUTH.md`](AUTH.md)). Not in G5: authentication, accounts and audit (G5.1, D-C27, ADR 0009; from G5.1 on the dashboard API requires a session, D-C46), any state-changing endpoint, throttling and undervoltage warnings (ORB-DASH-004, needs a safe board adapter), the plugin and application summary (ORB-DASH-007), processes, journal and services (G7), the resource view of external daemons (ORB-NFR-017), persisted history, configurable thresholds, `/readyz`.

**Status: implemented and tested against synthetic fixtures. Measured and checked once on one Raspberry Pi Zero 2 W with `v0.1.0-alpha.4`** ([hardware result](INSTALL.md#gate-g5-dashboard)), and the redesigned Dashboard viewed once with `v0.1.0-alpha.5` ([result](INSTALL.md#ui-foundation-v010-alpha5)); support status stays Compatible, not Verified. What is still open is listed under [Verification status](#verification-status).

Until the UI shell of task U1 (D-C71) the page was called Home. The hardware results below that were taken before U1 keep the name they were measured under.

## Where the values come from

Everything is read from files through the read-only, size-limited file source of [ADR 0007](adr/0007-detection-and-profiles.md) (`internal/platform/source`). No program is executed, there is no cgo, and nothing uses netlink (the service sandbox has no `AF_NETLINK`). All text from the system is untrusted: reads are bounded, text is cleaned (invalid UTF-8 replaced, control characters removed, length capped), and file content is never used as a command. The only system call is `syscall.Statfs`.

| Metric | File | Parser | Read limit | Tier |
|---|---|---|---|---|
| Host name | `/proc/sys/kernel/hostname`; after a change in Oarfish `/etc/hostname`, until the next start (ADR 0012 A7 H-1) | `source.Clean`, 64 characters | 128 B | fast |
| Uptime | `/proc/uptime` | `parse.ParseUptime` | 128 B | fast |
| Load average | `/proc/loadavg` | `parse.ParseLoadavg` | 128 B | fast |
| CPU usage, logical cores | `/proc/stat` | `parse.ParseStat`; usage is the delta of two samples | 64 KiB | fast |
| CPU frequency, current | `/sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq` | kHz to MHz, 0 to 10 GHz | 128 B | fast |
| CPU frequency, maximum | `.../cpufreq/cpuinfo_max_freq`, else `scaling_max_freq` | same | 128 B | slow |
| Governor | `.../cpufreq/scaling_governor` | `source.Clean`, 32 characters | 128 B | slow |
| Memory, swap | `/proc/meminfo` | `parse.ParseMeminfo` (`MemTotal`, `MemAvailable`, `SwapTotal`, `SwapFree`; without `MemAvailable`: free + buffers + cached) | 16 KiB | fast |
| Temperature sources | `/sys/class/thermal/thermal_zone*/{type,temp}`, `/sys/class/hwmon/hwmon*/{name,temp1..8_input,temp1..8_label}` | millidegrees, -60 to 200 °C | 128 B | list: slow, value: fast |
| Storage | `/proc/self/mountinfo` plus `statfs` per mount | `parse.ParseMountinfo` | 1 MiB | slow |
| Interface list, kind, speed | `/sys/class/net/<if>/{type,speed,wireless,phy80211}` | strict interface names | 128 B | slow |
| Link state, counters | `/sys/class/net/<if>/{operstate,statistics/rx_bytes,statistics/tx_bytes}` | known operstate values, counters up to 2^56 | 128 B | fast |
| IPv4 addresses | `/proc/net/fib_trie` (LOCAL entries), `/proc/net/route` and the ioctl `SIOCGIFADDR` (to assign an address to an interface) | `parse.ParseFibTrieLocal`, `parse.ParseRoutes` | 256 KiB | slow |
| IPv6 addresses | `/proc/net/if_inet6` | `parse.ParseInet6` | 256 KiB | slow |
| Default route IPv4 (task N0) | `/proc/net/route` (the same read as above) | `parse.ParseDefaultRoute4` | 256 KiB | slow |
| Default route IPv6 (task N0) | `/proc/net/ipv6_route` | `parse.ParseDefaultRoute6` | 256 KiB | slow |
| DNS servers (task N0) | `/etc/resolv.conf`, `nameserver` lines only | `parse.ParseResolvConf`, at most 3 | 64 KiB | slow |
| DNS servers behind a resolver stub (task N1) | `/run/systemd/resolve/resolv.conf`, only when every server of `/etc/resolv.conf` is a loopback address | the same parser and rules | 64 KiB | slow |
| Address prefixes (task N1) | the connected route of `/proc/net/route` (IPv4) and `/proc/net/if_inet6` (IPv6), the reads above | none new | — | slow |
| Wi-Fi signal (task N1) | `/proc/net/wireless`, only when a Wi-Fi interface exists | `parse.ParseWireless` (level in dBm, link quality) | 16 KiB | fast |
| Device, disk, removable (task ST1) | the link `/sys/dev/block/<major>:<minor>` of a real file system, then `/sys/block/<disk>/removable` | kernel names only | link; 128 B | slow |
| Arrays (ST2) | `/sys/block/<md…>/md/` `array_state`, `degraded`, `sync_action`, `sync_completed` | the kernel's words from a closed list; at most 8 arrays | 128 B each | slow |
| Other mounts (task ST1) | `/proc/self/mountinfo` (the read above), `statfs` for memory and overlay mounts only | memory, overlay and network kinds, at most 8 | — | slow |

Fast values are read on every sample (about every 2 seconds while somebody watches), slow values every 30 seconds. A value that cannot be read is `null`, never an error. Cpufreq that the kernel does not provide is `null`, not a failure.

**Temperature sources.** A zone or sensor without a plausible reading when the list is built (every 30 s) is not listed; one that fails later shows as unavailable until the next rebuild. Thermal zones come first, named by their `type` (`cpu-thermal` on the Raspberry Pi Zero 2 W). A hwmon device whose name equals a thermal zone's name is not listed again (many drivers appear in both). Other hwmon sensors are listed with their label, or their name (with the input number if the device has several). The sensor that stands for the processor (`cpu: true`) is the one with a known processor name (`cpu-thermal`, `soc-thermal`, `x86_pkg_temp`, `coretemp`, `k10temp`, `cpu`); if none has such a name, the first sensor, the same fallback as device detection. The alerts and the sparkline use the hottest `cpu` sensor.

**Storage.** Only file systems of real storage types are listed in `storage`: `ext2`, `ext3`, `ext4`, `vfat`, `exfat`, `f2fs`, `xfs`, `btrfs`, `ntfs3`. Pseudo, memory (`tmpfs`) and network file systems are skipped. A bind mount (its root in `mountinfo` is not `/`) is never listed; a btrfs subvolume, whose root is the path of its `subvol=` option, is not a bind mount (task SF1). One entry per device: btrfs subvolumes show the same storage and are merged, keeping the mount whose root is `/` and then the shortest mount point. Used and size are computed like `df` does (used / (used + available); blocks reserved for root count as neither). A mount that cannot be read is skipped. The mount point from `mountinfo` is decoded (`\040` is a space), checked (absolute, printable, no `.` or `..`) and used only as the argument of `statfs`, never to open a file. To keep user names out of the page, `/home/<user>…` is shown as `/home/…`, and `/media/<user>/<label>` and `/run/media/<user>/<label>` as `/media/<label>`.

**Storage page (task ST1, [ADR 0008](adr/0008-dashboard-metrics.md#amendment-n1-and-st1-as-implemented)).** Each entry of `storage` also carries the kernel names of its block device and disk, from the sysfs link of its major:minor (never from the mount source), the disk's removable flag and whether it is on a USB bus. The member `mounts` lists memory (`tmpfs`, `ramfs`), `overlay` and network (`nfs`, `nfs4`, `cifs`, `smb3`, `smbfs`, `9p`) mounts whose root is `/` (a bind mount is never listed; task SF1, because the service reads its own mount namespace, where its sandbox adds bind mounts over `/home`, `/root`, `/usr/lib/modules` and `/tmp`), the first of a mount point, outside `/proc`, `/sys`, `/dev`, `/run`, `/var/lib` and `/snap` (a mount at `/` is listed), at most 8, sorted by mount point; a network share is never asked for its size. The Dashboard shows neither; the page Speicher shows both.

**Network.** The loopback interface is not listed, and neither are entries of `/sys/class/net` that are not interfaces (a file such as `bonding_masters`). Interfaces with a physical-looking name (`en*`, `eth*`, `wl*`, `ww*`, `usb*`) come first, so that container interfaces cannot push them out of the cap. The kind is `wifi` if the interface has `wireless` or `phy80211`, `ethernet` if its type is 1, else `other`. IPv4 addresses are listed in `fib_trie` without their interface. First the ioctl `SIOCGIFADDR` names the address of each interface (it needs no netlink). Any other address is assigned to the interface whose directly connected network in `/proc/net/route` contains it (most specific wins); an address without such a route, or whose network is on several interfaces (cable and Wi-Fi in one home network), is not shown. The route file prints addresses as native little-endian integers, which holds for ARM64 and x86-64. IPv6 addresses are listed per interface; link-local addresses, tentative or failed addresses and addresses built from the hardware address (EUI-64, `ff:fe` in the middle) are left out, because the first and last contain the MAC address. The global EUI-64 addresses of an interface are counted in `ipv6_hidden` (task SF1); the addresses are never sent.

**Default route and DNS (task N0, ORB-NET-001, [ADR 0008](adr/0008-dashboard-metrics.md#amendment-n0-as-implemented)).** The default route of a family is a row with destination and prefix length 0 (for IPv6 also a source prefix length 0) that is up and not a reject route, on an interface other than `lo`; a row with the gateway flag must name a gateway, a row without it must not. With several such rows the lowest metric wins, on equal metrics the first row of the file: the route the kernel uses for a new connection (equal-cost multipath aside). This skips the unreachable `::/0` the kernel keeps on `lo`. A route without a gateway (a point-to-point link, a tunnel) is shown with its interface only. An IPv6 link-local next hop is shown with its interface as the zone. A next hop built from a hardware address (EUI-64) contains the router's MAC address: its interface is shown, the address never (`gateway_hidden`). The DNS servers are the addresses of the `nameserver` lines of `/etc/resolv.conf`, in file order and at most three, because the C library asks only the first three (`MAXNS`). Every other line (comments, `search`, `domain`, `options`, `sortlist`) and everything after the address on a line is ignored; the page shows the parsed address, never text from the file. A line whose address does not parse, is unspecified or multicast, or has a zone that is not an interface name is skipped and does not count. A loopback server (the local stub of systemd-resolved, for example) is shown as it is and marked `local`; the servers it forwards to are not known (the fallback design of the S1 amendment is not built). An EUI-64 server is counted in `hidden`, not shown. Each of the three parts fails on its own: a missing or oversized file gives that part the status `unreadable` and leaves the rest of the snapshot as it is.

## Privacy rules

- The host name and the IP addresses appear in the live GUI and the live API only. They are not logged, not in test output, not in fixtures (except the synthetic ones below), not in documentation, not in commit messages or pull request descriptions.
- Never read, and never shown: MAC addresses (`/sys/class/net/*/address` is not on the allow-list), serial numbers, machine id, user names, environment variables, SSH data. Processes: see the next point.
- The busiest processes (D-C153) are not part of the snapshot. `GET /api/v1/processes` reads `/proc/stat` and `/proc/<pid>/stat` only (never a command line, environment or user), answers at most five entries with name, processor share and memory, and keeps nothing on disk.
- Since task N1, `/proc/net/wireless` and `/run/systemd/resolve/resolv.conf` are on the allow-list (the second with the rules of `resolv.conf`), and since task ST1 the link `/sys/dev/block/<major>:<minor>` and `/sys/block/<disk>/removable`. The identity files of a medium (serial, CID, CSD) and `uevent` are never read, and a mount source (a share, a path by UUID or label) never reaches the output (`TestStorageDeviceOnlyFromTheKernelName`, `TestStorageOtherMounts`).
- Since task N0, `/proc/net/ipv6_route` and `/etc/resolv.conf` are on the allow-list. Of `resolv.conf` only the address of a `nameserver` line reaches the output; comments, search domains and options never do (`TestParseResolvConfNeverEchoesOtherText`, `TestRoutingGenericARM64`). A gateway or name server whose IPv6 address is built from a hardware address is never shown (`TestRoutingLinkLocalAndDerivedAddresses`).
- Fixtures contain only the host name `oarfish-test` and IP addresses from the documentation ranges (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32`). `TestFixturesContainNoPrivateData` enforces that and nothing else is allowed.
- `TestMetricsOpenOnlyAllowListedFiles` lists every file the collector may open; `TestMetricsNeverReadsIdentifyingFiles` plants identifying files in a tree and shows that none is opened and none reaches the output.

## Sampling model and budgets

```text
no client                 first client                     last client leaves
no goroutine, no timer ─▶ baseline read, wait 0.5 s ─▶ sample every 2 s ─▶ loop stops, ring cleared
no file read              publish first sample        (slow tier every 30 s)
```

- **Only while watched** (ORB-DASH-006, ORB-NFR-003, ORB-NFR-009). The sampler is idle until `GET /api/v1/events` has a client. The browser closes the stream when its tab is hidden and opens it again when the tab is shown.
- **Nothing is written to disk.** History is a ring of 60 points per series (CPU usage, memory use, CPU temperature), two minutes at the default interval, about 3 KB, in memory, cleared when the last client leaves.
- **Bounds.**

| What | Limit |
|---|---|
| Concurrent stream clients | 4 (then `503 too_many_stream_clients`) |
| Time one write to a stream client may take | 10 s, then the client is dropped |
| Frames a client holds | 1 (the newest replaces an unread one) |
| Sensors | 16 |
| Mounts shown / devices asked for their size | 8 / 64 |
| Interfaces | 8 |
| Addresses per interface and family | 4 |
| Directory entries read | 512 per directory |
| Lines parsed per file | 8192 (mountinfo: 4096) |
| History points | 60 per series |

- **A one-shot request** (`GET /api/v1/metrics`) while nobody streams reads the device twice, 250 ms apart, so that CPU usage exists, and reuses the result for one second. It does not start a sampling session.
- **Server timeouts.** `http.Server.WriteTimeout` (30 s) bounds a whole response and would cut every stream. The stream handler sets a write deadline before each write instead, which replaces the server's. `ReadTimeout` needs no change; `TestEventStreamOutlivesTheServerTimeouts` runs a stream through a server with 200 ms timeouts. On shutdown the handler ends all streams, so `Shutdown` does not wait for browsers (`TestShutdownEndsStreams`).
- **Work per sample.** About 15 small file reads. `BenchmarkCollect` on the Pi Zero 2 W fixture (a developer Mac, so it shows work, not the time on the device) measured about 184 µs, 28 KB and 219 allocations per sample. Idle CPU and RSS on the Pi were measured once, see the [hardware result](INSTALL.md#gate-g5-dashboard) and [Verification status](#verification-status).

## API

All endpoints are under `/api/v1`, `GET` only, read-only, without request body, with `Cache-Control: no-store` and the security headers of every response. `GET /api/v1/device` is unchanged ([`DETECTION.md`](DETECTION.md)). Since Gate G5.1 every one of them needs a valid session (`401 unauthenticated`, or `401 setup_required` while no account exists); the event stream does not extend the session and ends with it, sending a last `session` event ([`AUTH.md`](AUTH.md)). `GET /healthz` stays public and exposes no device data. Errors are typed: `{"error":{"code","message","recovery","correlation_id"}}` (spec 8.7).

| Status | `code` | When |
|---|---|---|
| 401 | `unauthenticated`, `setup_required` | no valid session, or no account yet (G5.1) |
| 403 | `host_rejected` | the Host header is not a loopback name or address (G5.1) |
| 404 | `not_found` | unknown path under `/api/` |
| 405 | `method_not_allowed` | any method except `GET` (`Allow: GET`) |
| 400 | `request_body_not_allowed` | a `GET` with a body |
| 503 | `metrics_unavailable` | no sampler in this build, or the device could not be read |
| 503 | `too_many_stream_clients` | the fifth stream client (`Retry-After: 3`) |
| 503 | `shutting_down` | a stream requested during shutdown (`Retry-After: 3`) |

### `GET /api/v1/metrics`

One snapshot. `schema_version` changes only when a field is changed or removed, not when one is added. Unknown values are `null`, lists are never `null`.

| Field | Meaning |
|---|---|
| `schema_version` | `1` |
| `collected_at` | RFC 3339, UTC, milliseconds |
| `hostname` | text or `null` |
| `uptime_seconds` | number or `null` |
| `cpu.usage_percent` | 0 to 100, since the previous sample; `null` for the first |
| `cpu.cores` | logical cores or `null` |
| `cpu.core_usage[]` | 0 to 100 per logical core since the previous sample; empty for the first |
| `cpu.load` | `{one, five, fifteen}` or `null` |
| `cpu.frequency` | `{current_mhz, max_mhz}`, each a number or `null` |
| `cpu.governor` | text or `null` |
| `memory` | `total_bytes`, `available_bytes`, `used_bytes` (total minus available), `cached_bytes` (page cache), `swap_total_bytes`, `swap_used_bytes`; each a number or `null`; swap is `null` when the kernel gives no swap data |
| `temperatures[]` | `id` (`thermal_zone0`, `hwmon0_temp1`), `name`, `source` (`thermal_zone`, `hwmon`), `cpu` (bool), `celsius` (0.1 °C or `null`) |
| `storage[]` | `mount_point`, `fs_type`, `total_bytes`, `used_bytes`, `available_bytes`, `used_percent` (0.1); since ST1 `device` and `disk` (kernel names or `""`), `removable` (bool or `null`), `usb` (bool) |
| `arrays[]` | since ST2: `name` (kernel name), `volume` (the last part of its mount point or `""`), `state`, `degraded`, `sync` (`""` when idle), `sync_percent` (or `null`) |
| `disk_io` | sum of the whole drives from `/proc/diskstats` and `/sys/block`: `read_bytes_per_second`, `write_bytes_per_second`, `busy_percent` (busiest drive), `requests` (since start), `latency_ms`; `drives[]` (one entry per drive with at least one request since the start, so not an empty card reader: `name`, `read_bytes_per_second`, `write_bytes_per_second`, `busy_percent`); rates, load and latency `null` for the first sample; `null` as a whole when unreadable |
| `mounts[]` (task ST1) | `mount_point`, `fs_type`, `kind` (`memory`, `overlay`, `network`), `total_bytes`, `used_bytes`, `available_bytes`, `used_percent`, each `null` for a network share or when unreadable |
| `network[]` | `name`, `kind` (`ethernet`, `wifi`, `other`), `state` (operstate), `link_up`, `speed_mbps` or `null`, `rx_bytes` and `tx_bytes` (counters) or `null`, `ipv4[]`, `ipv6[]`; since N1 `ipv4_cidr[]` and `ipv6_cidr[]` (the same addresses with prefix length, same order) and `signal` (`{level_dbm, link_quality}`, each a number or `null`; `null` unless the interface is Wi-Fi and listed in `/proc/net/wireless`); since SF1 `ipv6_hidden` (the number of global IPv6 addresses left out because they contain the hardware address; `0` when none) |
| `routing` (task N0) | `ipv4` and `ipv6`: `{status, interface, gateway, gateway_hidden}`; `dns`: `{status, servers[{address, local}], hidden, via_local_resolver}` (`via_local_resolver` since N1: the servers are those behind a resolver stub on the device). `status` is `found`, `none` (the file was read and holds no value) or `unreadable`; `interface` and `gateway` are `null` unless found, `gateway` also for a route without gateway and when `gateway_hidden` is true. An added field: `schema_version` stays `1`; a page that finds no `routing` shows no routing part |
| `device` | static summary for Dashboard: `model`, `soc_family`, `arch`, `os_pretty_name`, `kernel_release`, `support_tier`, `support_reason`, `support_explanation_key`, `generic_mode` (from device detection) |
| `alerts[]` | see [Alerts](#alerts) |
| `history` | `{schema_version, interval_seconds, cpu_percent[], memory_used_percent[], temperature_celsius[]}`, oldest first, `null` for an unreadable point; empty while nobody streams |

### `GET /api/v1/events` (Server-Sent Events)

`Content-Type: text/event-stream`. Every message is one line of JSON.

| Message | When |
|---|---|
| `retry: 3000` | first line: the browser reconnects after 3 s |
| `event: history` | once, right after the start: the ring |
| `event: alerts` | after `history`, and whenever the alert list (or a value in it) changes: `{"schema_version":1,"alerts":[…]}` |
| `event: metrics` | about every 2 s: the snapshot above without `device`, `alerts` and `history` |
| `: heartbeat` | a comment every 15 s, so that the line is seen to be alive |

A client that joins a running session receives the latest sample at once; the first client gets its first sample 0.5 s after connecting. A refused connection (`503`) is not retried by the browser's `EventSource`; the page reconnects by hand with a growing delay (3 s, 6 s, 12 s, up to 30 s).

## Alerts

A small rule engine (ORB-DASH-005) with three levels: `critical`, `relevant`, `informational`. An alert has a stable `id` (the same rule gives the same id; for storage the id ends with the mount point), a `level`, and `cause`, `impact` and `next_step` as `{key, params}`: a translation key with parameters. Go builds no user text; German and English texts are in `frontend/src/lib/locales/`. Alerts are sorted by level, then in the order of this table. The thresholds are named constants in `internal/metrics/alerts.go` and are not configurable in G5.

| Rule (`id`) | Level | Condition | Parameters |
|---|---|---|---|
| `cpu_temperature` | relevant | hottest CPU sensor ≥ **70 °C** | `celsius`, `threshold` |
| `cpu_temperature` | critical | hottest CPU sensor ≥ **80 °C** | `celsius`, `threshold` |
| `memory_available` | relevant | available memory < **15 %** of the total | `percent`, `threshold` |
| `memory_available` | critical | available memory < **8 %** | `percent`, `threshold` |
| `swap_in_use` | relevant | swap total known and > 0, and swap occupied ≥ **25 %** of the swap total | `percent`, `used_mib` |
| `storage_usage:<mount>` | relevant | a real file system used > **85 %** | `mount`, `percent`, `threshold` |
| `storage_usage:<mount>` | critical | used > **95 %** | `mount`, `percent`, `threshold` |
| `raid_degraded:<array>` | critical | an array of the kernel misses at least one member | `name`, `missing` |
| `raid_failed:<array>` | critical | the kernel calls the array `broken`: its last drive failed too; takes the place of `raid_degraded` | `name` |
| `drive_health:<drive>` | relevant | the last health reading of the drive warns; read by the page Speicher, and on a schedule while the plugin Überwachung is active (ADR 0031), never waking a sleeping disk | `drive`, `read_at` |
| `network_no_link` | relevant | interfaces exist, but none has `operstate` `up` | none |
| `cpu_load` | relevant | one-minute load > number of logical cores | `load`, `cores` |
| `write_load` | relevant | an SD card or eMMC (`mmcblk*`) was written more than **10 GiB a day** on average since the start; judged from **24 hours** of running time on (ORB-STO-004) | `drive`, `gib`, `threshold` |
| `support_generic` | informational | support tier is Generic (Generic Mode) | none |
| `undervoltage` | critical | the voltage monitor of the board (`rpi_volt`) raises its alarm (step HW1) | none |
| `update_available` | informational | the scheduled release check of the plugin Überwachung found a newer eligible release of the chosen channel; installing stays a click | `version`, `read_at` |
| `monitor_check_failed:<job>` | informational | the quiet hint of a check of the plugin Überwachung that failed three times in a row; it goes with the next good run | `read_at` |

Translation keys: `alert.<rule>.<level>.<cause|impact|next>` for the three rules with two wordings (temperature, memory, storage), `alert.<rule>.<cause|impact|next>` for the others. A value that is unknown (a sensor that cannot be read, no memory data) raises no alert. A system that lists no network interface at all is not alerted either: that is far more often an unreadable sysfs than a missing network. Swap that is occupied is not swap that is active: pages the kernel parks there stay without any swap activity (1.5 MiB of 415 MiB were found on the real device). The swap rule therefore looks at the share of the swap total, a swap total that is unknown or 0 raises no alert, and the texts say "belegt" / "occupied", not that the system is swapping. The support tier "Compatible" raises no alert (D-C44); it is shown in the Dashboard header and on the Device page. Only Generic Mode has an informational alert.

**Scheduled findings (ADR 0031 M4, ORB-MON-007, stage MON1, corrected 2027-01-01).** While the plugin Überwachung is active, its scheduled checks keep their last findings, and `Evaluate` merges them into the alerts. **The live reading wins:** a stored finding of a rule the live sampler measures itself (temperature, undervoltage, memory, swap, disk space, RAID, write load, network, load, Generic Mode) never replaces or adds to the live list. The stored findings that reach the dashboard are only those the sampler cannot know: a newer Oarfish release (`update_available`), the drive health (`drive_health:<drive>`, stored by the health job with its reading time so that it survives a restart; the cache reading of the same drive is not alerted a second time — shown once), and the quiet hint of a job that failed three times (`monitor_check_failed:<job>`, informational), never "all fine". A stored release finding whose version is not newer than the running one is dropped. Every finding carries the time of its reading in `params.read_at`, and the alert list shows it as a line "Gemessen …" / "Measured …", so an old reading says how old it is (UI.md text rule 8). A finding goes with the next good reading. While the plugin is off there are no scheduled findings and the alerts are as before.

## Dashboard page

Top to bottom (layout of VR1a, structure of mockup V3.1): the card "Hinweise" with the number of alerts (one running paragraph per alert with its level word, ordered by level, in groups whose headings with a count are read by screen readers; in the only `aria-live` region of the page; the first section of the page; without an alert the card is not shown and is there for a screen reader only); the tiles CPU (usage large; load, frequency and the processor temperature as rows), memory, storage (the system file system large) and network (the kind of the active interface large; its name, its address and, when a mesh VPN plugin provides remote access and it is set up and readable, the row "Mesh-VPN" with "Aktiv" while connected, else the word of its state, and the row "IP im Mesh" while connected; the active interface is the one of the IPv4 default route, else the first with a link, else "Kein Link"; link to the page Netzwerk, which holds every interface, the rates, the default route and the DNS servers); then the cards of plugins and, last, the card "Hardware" (host name, board and SoC, OS, uptime, support status, link to the Hardware page). The mesh VPN state is read from `GET /api/v1/plugins/connectivity` when the page opens and every 30 s while the tab is shown. Each alert shows a level icon, a short title, the cause, the impact and the next step. Plugin cards stand before the Hardware card. CPU and memory have an inline-SVG sparkline from the ring on their tile, above the bar (not on a phone); storage has none, because no history of it exists. No tile folds open (D-C193): each ends with the link to its page (CPU and memory to Hardware, storage to Speicher, network to Netzwerk). The storage tile shows one file system, never a sum over the drives: the system drive, or the one chosen behind the gear at its top right (kept in this browser; start partitions are not offered, and while the chosen one is not mounted the system drive is shown). The temperature of the processor stands on the CPU tile; further sensors, longer load averages, swap and the governor are on the page Hardware, further file systems on the page Speicher. The connection state is a small indicator ("Live") at the top right. The page sits in an app shell (sidebar, or top bar on a narrow screen); the look, the components and the states are described in [`UI.md`](UI.md).

- **Connection (ORB-NFR-014).** `EventSource` with the server's retry hint. A dropped connection is shown by the indicator ("Verbindet neu …") and a notice, every card (the alerts card too) is marked "Veraltet" and dimmed, and the old values stay visible until fresh data arrives. An open but silent stream (7 s without a value) is marked stale as well. A refused connection is retried by hand. A malformed event is ignored and counted, never shown, and does not clear the last good values. A reading older than the one on screen never replaces it.
- **Only while visible.** The stream is closed when the tab is hidden and opened again when it is shown, and when the page is left. From the moment the tab is shown again until the first new value arrives, the old values are marked "Veraltet"; hiding the tab starts no request and no timer.
- **Texts** are in `frontend/src/lib/locales/de.ts` (German, default) and `en.ts` (prepared, same keys and placeholders); no text is in a component. The state and label texts are one named group (`deUi`), the sentences chosen by an API key another (`deApi`). Unit symbols (`MiB`, `Mbit/s`) are in `lib/format.ts`.
- **Accessibility (ORB-NFR-011).** Native elements only (`a`, `details`, `summary`, `button`, `progress`), so the page works from the keyboard; landmarks, a skip link and logical headings; sparklines are images with a description and icons are hidden from assistive technology; only the alert list is `aria-live`, not every metric update; nothing animates when a value updates and `prefers-reduced-motion` switches all transitions off. Colour is never the only signal: levels, link states and the stale state have text or a shape. Contrast is computed and tested for both themes ([`UI.md`](UI.md#accessibility)).
- **Size.** The initial frontend is 41,045 bytes (gzip -9: `index.html` 265, CSS 4,522, JS 36,258) against the budget of 750,000 (ORB-NFR-006); it was 29,191 before the UI foundation task. No dependency was added.
- **Interface honesty.** An interface without a link is neutral grey "Kein Link" and an unknown link state is neutral grey "Unbekannt", not a warning. The only network alert stays "no interface has a link".

## Listen guard (D-C29)

The binary starts only if `-listen` is a literal loopback IP address with a port: `127.0.0.0/8` or `[::1]`. It refuses an empty host (`:8484`), the unspecified addresses, every other IP address, every host name including `localhost` (the message says to use `127.0.0.1`), a zone, an IPv4-mapped IPv6 address, and port `0`. There is no override flag and no environment variable. The error is logged and the exit status is 1. The default and the systemd unit stay `127.0.0.1:8484`. G5.1 does not change this: a non-loopback address stays refused until LAN access and HTTPS are designed (D-C48, open item D-D10). (Changes with TR1: D-C105, [ADR 0012](adr/0012-lan-access-https.md), accepted, D-C106.)

## Requirement to test

Each MUST requirement in scope maps to at least one test (spec 12.4). `TestDashboardTraceabilityTableIsComplete` parses this table: every in-scope requirement must be listed, and every named Go test or frontend test must exist.

| Requirement | Tests |
|---|---|
| ORB-DASH-001 Dashboard shows host name, board, SoC, OS, uptime, CPU, RAM, storage, network; real values, no page reload | `TestCollectPiZero2W`, `TestCPUUsageIsComputedFromDeltas`, `TestFastTierFollowsEverySample`, `TestMetricsEndpointPiZero2W`, `TestMetricsSchemaUsesNullsAndEmptyLists`, `TestEventStreamProtocol`, `TestCollectOnTheRealHost`, `Dashboard.test.ts "shows host name, board, SoC, OS, uptime, CPU, memory, storage and network, and updates them live"`, `Dashboard.network.test.ts "shows the interface of the default route, its kind and address, and no mesh VPN without a plugin"` |
| ORB-DASH-002 available temperature sources, sensibly named; the SoC temperature on the Pi | `TestCollectPiZero2W`, `TestCollectGenericARM64`, `TestCollectMinimalSystem`, `TestCollectHostileFixture`, `Dashboard.test.ts "shows the processor sensor, and one that cannot be read as unavailable"`, `Dashboard.test.ts "shows empty states for missing sensors, storage and interfaces"` |
| ORB-DASH-005 prioritised alerts with cause, impact and next step | `TestHealthySystemRaisesNoAlert`, `TestAlertThresholds`, `TestInformationalAlertsFollowTheSupportTier`, `TestCPUTemperatureRuleUsesTheCPUSensors`, `TestAlertOrderIsByLevelThenRule`, `TestEveryAlertHasCauseImpactAndNextStepAsKeys`, `TestAlertKeysAreUniqueAndComplete`, `TestThresholdConstants`, `TestAlertsVersionChangesOnlyWhenAlertsChange`, `TestEventStreamSendsAlertsWhenTheyChange`, `Dashboard.test.ts "shows alerts first, grouped by level, each with cause, impact and next step"`, `Dashboard.test.ts "words the swap alert as occupied swap, in German and in English"`, `Dashboard.test.ts "does not alert for the Compatible tier; the status stays in the header"` |
| ORB-DASH-006 adaptive intervals, no permanent high-frequency collection | `TestNoSamplingWithoutClients`, `TestSamplerStartsAndStopsWithClients`, `TestNoReadsAfterTheLastClientLeaves`, `TestSlowTierIsReadOnlyWhenDue`, `TestClientCap`, `TestSlowClientDoesNotBlockAndKeepsTheNewestFrame`, `TestNoGoroutineLeakAfterDisconnect`, `TestConcurrentSubscribeAndClose`, `TestOnceWithoutClients`, `TestEventStreamClientCap`, `TestEventStreamDisconnectStopsSampling`, `TestStuckStreamClientIsDroppedByTheWriteDeadline`, `TestEventStreamOutlivesTheServerTimeouts`, `TestShutdownEndsStreams`, `TestCollectBoundsOversizedAndNumerousInputs`, `Dashboard.test.ts "closes the stream when the tab is hidden and opens it when the tab is shown"` |
| ORB-NFR-009 minimal write load on the microSD | `TestHistoryRingIsBounded`, `TestDefaultHistorySize`, `TestNoSamplingWithoutClients`, `TestArchitectureMetricsSystemCallIsConfinedToStatfs`, `TestArchitectureMetricsParsersTouchNothing` |
| ORB-NFR-014 copes with an unstable WLAN connection | `TestStreamIsRefusedWhileShuttingDown`, `TestEventStreamClientCap`, `stream.test.ts "lets the browser retry a dropped connection and shows it as reconnecting"`, `stream.test.ts "reconnects by hand when the connection is refused, with a growing delay that resets after a success"`, `stream.test.ts "marks the values stale when an open stream delivers nothing, and recovers on the next value"`, `stream.test.ts "ignores a malformed event, reports it, and keeps working"`, `Dashboard.test.ts "shows a lost connection, marks the values stale, and recovers when fresh data arrives"`, `Dashboard.test.ts "ignores malformed events without crashing and keeps the last good values"`, `Dashboard.test.ts "never lets an older reading replace a newer one"` |
| ORB-NFR-015 Generic Mode: core dashboard available, no board-specific claim | `TestCollectMinimalSystem`, `TestCollectGenericARM64`, `Dashboard.test.ts "shows Generic Mode, unknown values, and no board-specific claims"` |
| ORB-NFR-010 core works without Internet | `TestMetricsEndpointHeaders`, `TestArchitectureMetricsDoesNotImportTheServerOrDetection`, `Dashboard.test.ts "uses only native interactive elements, so everything works from the keyboard (ORB-NFR-011)"` |
| ORB-GEN-003 advanced options behind progressive disclosure | `Dashboard.test.ts "folds nothing open and links every tile to its page"` |
| ORB-GEN-006 texts from translation resources | `TestEveryAPIValueHasATranslation`, `i18n.test.ts "English has exactly the keys of German"`, `i18n.test.ts "has the same placeholders in German and English"`, `i18n.test.ts "fills in parameters, formats numbers the German way, and keeps a missing parameter visible"` |
| ORB-ONB-003 loopback by default | `TestValidateListen`, `TestMainRefusesANonLoopbackListenAddress` |
| D-C29 the binary refuses a non-loopback listen address | `TestValidateListen`, `TestValidateListenErrorIsBounded`, `TestMainRefusesANonLoopbackListenAddress`, `TestListenGuardIgnoresTheEnvironment` |
| Parsers survive hostile input | `TestParseStat`, `TestParseStatCapsTheCoreCount`, `TestParseLoadavgAndUptime`, `TestParseMeminfo`, `TestParseMountinfo`, `TestParseMountinfoBoundsHostileInput`, `TestParseFibTrieLocal`, `TestParseFibTrieLocalIsBounded`, `TestParseRoutes`, `TestParseInet6`, `TestParsersSurviveHostileInput`, `FuzzParseStat`, `FuzzParseMeminfo`, `FuzzParseFibTrie`, `FuzzParseInet6`, `FuzzParseMountinfo`, `FuzzParseRoutes` |
| Privacy rules | `TestFixturesContainNoPrivateData`, `TestMetricsOpenOnlyAllowListedFiles`, `TestMetricsNeverReadsIdentifyingFiles`, `TestMetricsOutputContainsNoPrivateData`, `TestLinkLocalAndDerivedIPv6AreNeverShown`, `TestDisplayMountPointHidesUserNames`, `TestArchitectureMetricsNamesNoIdentifyingFile`, `TestDashboardDocsContainNoPrivateValues` |
| API is read-only | `TestMetricsEndpointsAreReadOnly`, `TestMetricsEndpointsWithoutASamplerAre503`, `TestMetricsEndpointHeaders` |
| Architecture: no program, no HTTP in metrics, hardware and OS stay separate | `TestArchitectureMetricsDoesNotImportTheServerOrDetection`, `TestArchitectureNoProductCodeRunsAProgram`, `TestArchitectureTestHelpersAreOnlyImportedByTests`, `TestArchitectureHardwareAndOperatingSystemAreSeparate` |
| ORB-NET-001 default route and DNS servers visible (task N0) | `TestParseDefaultRoute4`, `TestParseDefaultRoute6`, `TestParseResolvConf`, `TestParseResolvConfNeverEchoesOtherText`, `TestParseResolvConfLineBound`, `TestRoutingPiZero2W`, `TestRoutingGenericARM64`, `TestRoutingFailsSoftPerSource`, `TestRoutingHostileFixture`, `TestRoutingOversizedFiles`, `TestRoutingLocalStub`, `TestRoutingLinkLocalAndDerivedAddresses`, `TestRoutingIsSlowTierAndCopied`, `TestMetricsEndpointPiZero2W`, `TestMetricsSchemaUsesNullsAndEmptyLists`, `TestMetricsOpenOnlyAllowListedFiles`, `FuzzParseDefaultRoute4`, `FuzzParseDefaultRoute6`, `FuzzParseResolvConf`,, `Network.test.ts "a device without IPv4 shows its IPv6 address and route in front"`, `Network.test.ts "the servers behind a local resolver stand alone, without a sentence about the resolver"` (since mockup V3.1 the Dashboard shows no route or DNS, the page Netzwerk does) |
| ORB-NFR-011 keyboard and WCAG (SOLL) | `Dashboard.test.ts "announces only the alert list, not the metric updates"`, `Dashboard.test.ts "uses only native interactive elements, so everything works from the keyboard (ORB-NFR-011)"` |

Acceptance tests: AT-008 (real metrics), AT-021 (resource budget), AT-022 (microSD write load) and AT-025 (accessibility) need the device or a browser; see below.

## Verification status

**Task N0 (default route and DNS):** class C by tests and CI against synthetic fixtures and inline inputs (default rows, no default route, several default rows, a link-local and an EUI-64 next hop, a route without gateway, malformed lines, oversized files, `resolv.conf` with comments, `search`, `options`, IPv6 servers, a local stub only, more than three servers). Class D, once, on the reference device with `v0.1.0-alpha.15` (2026-11-27, [ADR 0008, N0.9](adr/0008-dashboard-metrics.md#amendment-n0-as-implemented)): the network card showed both default routes, the IPv6 one with a hidden EUI-64 next hop, and the two DNS servers, as the device files give them. So the service reads `/proc/net/ipv6_route` and `/etc/resolv.conf` under the unchanged unit. Not observed: a local resolver stub, another image.

**Verified by tests (no hardware, no network, no root):** everything in the table above, against synthetic fixtures (`backend/internal/metrics/testdata/`, see its README): a Raspberry Pi Zero 2 W style tree, a generic ARM64 tree, a tree without cpufreq, sensors, mounts or network, and hostile content (NUL bytes, escape sequences, invalid UTF-8, absurd and negative numbers; huge files, thousands of mounts, sensors and interfaces are generated in memory). The six parsers are fuzzed (5 seconds each in CI, `make fuzz`). `TestCollectOnTheRealHost` runs the collector on the real `/proc` and `/sys` of a Linux CI runner and asserts completeness and cleanliness only; it is skipped on macOS. The frontend is tested in jsdom with a fake `EventSource`.

**Verified on hardware (one device, once):** user-run on 2026-10-27 on a Raspberry Pi Zero 2 W Rev 1.0 (revision code 902120), Raspberry Pi OS (Debian 13 trixie, arm64), kernel `6.18.50+rpt-rpi-v8`, release `v0.1.0-alpha.4`, commit `5a9644edc551c0dc964ed9ab96e6fea1e51d80dc`, in-place upgrade from `v0.1.0-alpha.3` with the stamped installer, service unit unchanged. Method and numbers: [`INSTALL.md`](INSTALL.md#gate-g5-dashboard). This is one device, one image and one moment.

- **The service sandbox.** The unchanged unit allowed every file the dashboard reads (cpufreq, thermal, `/proc/net/*`, `statfs` on both mounts). No blocked read was seen.
- **AT-008.** Memory and swap (`free -b`), uptime, storage (`df -B1`), CPU temperature and current frequency matched the device's own tools (details in INSTALL.md).
- **ORB-NFR-001, ORB-NFR-003.** Idle with no browser, five minutes: 0 of 30000 CPU ticks, `VmRSS` 8480 kB.
- **ORB-NFR-002, one client only.** One Safari tab on Home, 60 s: 17 of 6000 ticks (0.28 percent of one core), `VmRSS` 12680 kB, `VmHWM` 12924 kB. With the tab hidden, 60 s: 0 of 6000 ticks; Safari closed the stream and the sampler was idle.
- **AT-022.** `write_bytes` in `/proc/<pid>/io` was 0 for the process, including the browser session.
- **ORB-NFR-007.** `vmstat 2 6` with the tab open: `si`, `so`, `bi`, `bo` 0, CPU idle 100 percent; 1.5 MiB parked in swap, no swap activity.
- **ORB-NFR-014, in part.** The service was restarted while the tab was open; the owner reported that the page behaved as expected. The lost-connection banner was not recorded separately.
- **Browser.** Home was viewed in Safari through an SSH tunnel, with live values in all cards and a transfer rate in the network card.

**Verified on hardware with the redesigned UI (one device, once):** user-run on 2026-10-28 on the same device model and revision code, same OS and kernel, release `v0.1.0-alpha.5`, commit `c86d15929ce0431b43a19dffe1c447844cac5451`, in-place upgrade from `v0.1.0-alpha.4` (dry run, installation, signature OK, SHA-256 OK, service healthy). Details: [`INSTALL.md`](INSTALL.md#ui-foundation-v010-alpha5) and [`UI.md`](UI.md#verification-status). As reported by the owner:

- **Browsers.** Home and Gerät were viewed in Safari (light and dark), Chrome and Firefox through an SSH tunnel; the layout looked as intended and the connection indicator read "Live".
- **Alerts (D-C44).** On the idle device the alert list was empty: 1.5 MiB of 415 MiB in swap raised no alert, and there was no alert for the Compatible tier.
- **Network card.** The tunnel interface with operstate `unknown` was shown in neutral grey, not red.
- **Keyboard-only use** worked in Chrome or Firefox (not named).

**Not verified:**

- **Screen-reader use.** AT-025 was checked by structure tests (native elements, one live region, named progress bars and images) and, for keyboard-only use, once by hand in Chrome or Firefox (see above); not with a screen reader, and not by keyboard in Safari.
- **The lost-connection display** (banner, "Veraltet" marking) was not recorded on the device, neither with the old nor with the new UI; for the old UI only the owner's statement above exists.
- **Idle CPU and `VmRSS` of `v0.1.0-alpha.5`.** Not re-measured; the readings above are from `v0.1.0-alpha.4`.
- **Simultaneous clients.** The ORB-NFR-002 reading was taken with one client. The cap is 8 device-wide and 3 per session since TR1c-1 (ADR 0012 N7 item 11); the peak memory and CPU with 8 clients have not been measured on the device (TR1d).
- **CPU usage percent and network counters** were not compared with a second tool.
- **Real kernels and real files.** The `fib_trie` and `route` formats were written from the kernel sources. One kernel (`6.18.50+rpt-rpi-v8`) was read under the unchanged unit with live values in all cards; other kernels or drivers that print something else give `null` or a missing address, not a crash.
- **Ubuntu, other boards, other Raspberry Pi models.** Fixtures only.
- **Long running.** No test or measurement runs for hours; the leak tests run many connect/disconnect cycles. The device readings above span minutes.
- **Deferred by specification or scope:** ORB-DASH-004 (throttling and undervoltage; needs a safe board adapter), ORB-DASH-007, ORB-NFR-017. Authentication is Gate G5.1 ([`AUTH.md`](AUTH.md)).

### Checking a device (acceptance, by hand)

On the device, with the service running. Since Gate G5.1 the API needs a session: sign in once with `curl` (replace `ADMIN` with your Oarfish user name) and keep the cookie in a file that only you can read (the password is read without echo and passed through a shell built-in, so it is not in the process list or the history; a password with `"` or `\` needs JSON escaping). The output of the metrics commands contains the host name and IP addresses by design; look through it before sharing it, and do not paste it into a public issue.

```bash
umask 077; read -rs -p 'Oarfish password: ' OARFISH_PW; echo
printf '{"username":"%s","password":"%s"}' "ADMIN" "$OARFISH_PW" | curl -s -o /dev/null -w '%{http_code}\n' -c ~/.oarfish-cookie -H 'Origin: http://127.0.0.1:8484' -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:8484/api/v1/session; unset OARFISH_PW
curl -s -b ~/.oarfish-cookie http://127.0.0.1:8484/api/v1/metrics
curl -s -N -m 10 -b ~/.oarfish-cookie http://127.0.0.1:8484/api/v1/events | head -c 3000
rm ~/.oarfish-cookie

# AT-008: compare with the device's own tools
free -b; uptime; df -B1 /; cat /sys/class/thermal/thermal_zone0/temp; cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq

# ORB-NFR-003, ORB-NFR-001: idle with no browser open. Ticks of CPU time over five minutes:
pid=$(systemctl show -p MainPID --value oarfish)
a=$(awk '{print $14+$15}' /proc/$pid/stat); sleep 300; b=$(awk '{print $14+$15}' /proc/$pid/stat)
echo "ticks: $((b-a)) of $((300*$(getconf CLK_TCK)))"       # expect almost 0
grep VmRSS /proc/$pid/status
# the same with one browser tab open on the Dashboard, then with the tab hidden
```

Expected with no browser: no CPU time beyond the process's baseline and the same RSS as without G5 (about 9 MB in the G4 reading). With a visible tab: a small, steady share of one core. Record device, revision, OS, kernel, commit and method with the numbers (spec 12.4).

## Fans and power (step HW1)

The snapshot also carries `fans` and `power`, read from files only, and each value is `null` where the hardware reports nothing: fan speed and drive signal from `hwmon` (`fan1_input`, `pwm1`), the lowest `active` trip point of the thermal zones, the undervoltage alarm of the `rpi_volt` monitor, the current the power supply offered (`/proc/device-tree/chosen/power/max_current`) and the voltage of the clock's battery (`rtc0/battery_voltage`). Temperature sensors of an NVMe drive carry the drive's name (`nvme0`). The page Hardware shows "no undervoltage" only where the board profile binds the sensor `undervoltage`. Oarfish only reads: the fan stays under the control of the system.
