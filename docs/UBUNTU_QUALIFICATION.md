# Qualification of Ubuntu 26.04

Ubuntu Server 26.04 LTS ARM64 is qualified from `v0.1.0-alpha.35` (D-C168). Qualified means that the functions below ran on a real device and that the page no longer says "Operating system not qualified yet". It does **not** mean Verified: the support status stays Compatible, and the rules of [`VERIFIED.md`](VERIFIED.md) are unchanged. Other Ubuntu releases stay "not yet qualified"; the results for 24.04 are in [`UBUNTU_PROBE.md`](https://github.com/swingstate/oarfish/blob/a4a2ef01d448ccee7e041fcaeed16fe61dfeab9b/docs/UBUNTU_PROBE.md).

## Device

One Raspberry Pi 5 Model B Rev 1.1, Ubuntu 26.04.1 LTS, kernel `7.0.0-1024-raspi`, systemd 259. All results are class D (production key, production binaries; [`UPDATE.md`](UPDATE.md#evidence-classes)), read on 2026-12-27 with `v0.1.0-alpha.34` installed, from the audit file, the update state, the journal and `systemd-analyze`. The restart of a service and of the device were done by the owner from the page on the same day and then read the same way.

## Results

| Check | Result |
|---|---|
| Installation with the official installer and first-start setup | works (setup on 2026-12-21) |
| GUI updates | 7 committed from `alpha.26` to `alpha.34`, the last one with a replacement of the components |
| Units | no failed unit; `systemd-analyze verify` without a message about Oarfish; exposure 1.7 (service), 1.7 (helper), 0.9 (broker) |
| AppArmor | no denial for an Oarfish process |
| Unit-file read (finding U1 of the probe, 24.04) | `systemctl list-unit-files` takes 0.6 s |
| Memory | service VmHWM 42.5 MiB (MemoryPeak 45.9 MiB) with plugins active; broker 26.3 MiB peak |
| LAN access over HTTPS, sign-in, second factor | works |
| Settings with confirmation, and the automatic rollback after 3 minutes without one (device name) | works (rolled back on 2026-12-24; a failed rollback of an earlier version on 2026-12-22 was fixed before `alpha.29`) |
| Services list and restart of one service from the page | works (`cron.service`, audit `service_restart success`) |
| Restart of the device from the page | works (audit `system_reboot success`); afterwards the service runs, no failed unit, the RAID 1 is complete |
| Plugins: containers, Tailscale, files, storage with RAID 1, accounts and SSH keys | used through the page |

## Rollback of a failed update

Checked on 2026-12-28 (local time) at the update from `v0.1.0-alpha.35` to `v0.1.0-beta.1` on the same Raspberry Pi 5, after `alpha.35` had been published. Production key and binaries, with an injected fault: a temporary systemd drop-in refused to start the new version. It was removed right after the test.

| Check | Result |
|---|---|
| Component set of `beta.1` | committed and kept (`components_updated`) |
| New release does not start | `rolled_back`, reason `restart_failed`; `current` is `alpha.35` again, the service runs, the page says so |
| Afterwards | audit `update_finished rolled_back`, no failed unit, the RAID 1 is complete |

Not checked: shutdown from the page, Ubuntu on other boards, the update helper's peak memory.
