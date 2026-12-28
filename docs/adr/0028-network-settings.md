# ADR 0028: Network settings with rollback, and SSH access

- Status: **Proposed** (2026-12-27). The scope is decided (D-C171); the mechanism below is a proposal until the spike NET0 has run on both boards. Nothing is built and nothing is Verified.

## Context

The page Netzwerk only shows values. D-C171 adds settings in `v0.1.0-beta.1`. The hardware is often reachable over the network only, so a wrong setting can lock the person out.

The two reference systems manage the network differently (facts of the probe of 2026-12-22, [ADR 0014 A9.1](0014-privileged-system-service.md#amendment-a9-the-device-name-as-a-typed-operation-onb2)): Raspberry Pi OS uses NetworkManager, Ubuntu Server uses netplan with systemd-networkd. **Not checked:** whether the Raspberry Pi OS card also has netplan above NetworkManager, as newer images do.

## Decisions proposed

### W1. One interface, two adapters

The page offers the same settings on both systems. The root side picks the adapter from the detected network backend (`network_backend`, [`DETECTION.md`](../DETECTION.md)), not from the distribution name. With no supported backend, or more than one active, the page shows the values without settings and says why (ORB-GEN-004).

### W2. Typed operations only

New rows of the catalogue ([ADR 0014](0014-privileged-system-service.md) S2), worker class `network`, proof: the grant of the administration mode. Names are proposals.

| Operation | Arguments | Risk |
|---|---|---|
| `network.dns_set` | interface, `automatic` or one to three IP addresses | M |
| `network.wifi_add` | network name, password | M |
| `network.wifi_forget` | the id of a network Oarfish added | M |
| `network.ipv4_set` | interface, `automatic` or address, prefix, router | H |
| `network.radio_set` | `on` or `off` (Wi-Fi only) | H |
| `network.confirm`, `network.revert` | none | L, M |

Every argument is checked in the service and again at the root side. No request names a file, a program or a line of configuration. `confirm` and `revert` follow the pattern of `system.hostname_confirm` and `.hostname_revert`: they take nothing from the request.

### W3. Rollback on the hardware

One change at a time. It applies to DNS, the fixed address and the moment the person switches the option of W5 on; later automatic switching asks for no confirmation.

1. **Nothing permanent before the confirmation.** The new state is written to a place that does not survive a reboot (netplan: `/run/netplan/`; NetworkManager: a change that is not saved to disk, or its checkpoint function). Pulling the power therefore restores the old state.
2. **The timer is at the root side.** The root side arms it before it applies the change and does not depend on the service, the browser or the network. After 3 minutes without `network.confirm` the old state comes back.
3. **Confirmation over the new state.** A signed-in session with the administration mode, over a connection that works after the change. After a new address the person opens it and signs in again; the dialog shows the address before the change.
4. **Then permanent.** Only the confirmation writes the state where it survives a reboot.
5. `netplan try` alone is not used: its documentation names known faults in the rollback.

A further Wi-Fi network needs no confirmation: it is added below the priority of the active one, and the active connection is not touched.

### W4. Secrets

The Wi-Fi password travels in the request file of the worker, never as a program argument, and ends in the file of the system that only root reads. It is never in an answer, the audit, a log or a setting of Oarfish. No network name is written to the audit or a log.

### W5. Wi-Fi off while the cable is connected

Off by default. The service already watches the links; it asks for `network.radio_set` `off` when the cable has had a link and a private address for some time, and `on` as soon as that ends. No new root daemon. Wi-Fi comes back on when the service stops and after every reboot; NET0 checks how to hold that, because the systems may keep the radio state.

### W6. What Oarfish does not do

It does not change or remove the active Wi-Fi connection, scan for networks, open an access point, or set firewall rules or routes. It removes only what it added.

### W7. SSH access

This is the setup of SSH, not the web terminal. The keys of the linked user exist already ([ADR 0021](0021-hardware-user.md), ORB-AUTH-006); their card moves from the page Konto to the page Netzwerk, with the same operations.

| Operation | Arguments | Risk | Proof |
|---|---|---|---|
| `ssh.state` | none | L | the grant of the administration mode |
| `ssh.install` | password sign-in: `on` or `off` | H | grant and the password again |
| `ssh.enable` | none | H | grant and the password again |
| `ssh.disable` | none | M | grant |
| `ssh.password_set` | `on` or `off` | H | grant; `on` also the password again |

- **On and off.** Raspberry Pi OS runs `ssh.service`. Ubuntu Server can start SSH through `ssh.socket`, so both units are handled; SSH1 checks this on both cards. The page Aktivität still offers no stop for these units.
- **No server installed.** Switching on installs it: `ssh.install` installs the one fixed package `openssh-server` from the sources of the operating system, never a package or source named by the request. The package starts the server at once and allows passwords by default, so the file of the next item is written **before** the installation. Password sign-in is off unless the person switches it on in the same dialog; with no key of the linked user and passwords off, the dialog says that nobody can sign in yet and offers to add a key. Keys can be added before the server is there. Oarfish does not remove the package.
- **Password sign-in.** Oarfish writes one file of its own with fixed content, `/etc/ssh/sshd_config.d/00-oarfish.conf` (`PasswordAuthentication` and `KbdInteractiveAuthentication`; both, or a password still works through PAM). `sshd` takes the first value it reads, so the file sorts before others such as the one of cloud-init. The worker tests the configuration (`sshd -t`), reloads, and reads the effective value (`sshd -T`); if the test fails or the value differs, the old file comes back. No other line of the system is edited.
- **Risks.** Switching SSH or passwords on opens a door into the system: a user with `sudo` and a weak password is then root for anyone in the network who guesses it. The dialog says so. Switching off or passwords off can lock other people and scripts out of SSH, also users Oarfish does not know; the dialog says that too. Open sessions stay.
- **Lock-out.** Oarfish itself does not depend on SSH, so the web interface stays the way back and no timer is needed. `off` for passwords is refused while the linked user has no key, except at the installation, where no SSH access exists to lose.
- **Not offered:** removing the SSH server, the port, root sign-in, host keys, firewall rules.

**As built (SSH1, catalogue 36).** The classes are `ssh` and `ssh-install` ([ADR 0014](0014-privileged-system-service.md)). The installation is started and not waited for; `ssh.state` says how it ended. Besides `openssh-server` it may upgrade `openssh-client` and `openssh-sftp-server`, which have to match it. Switching on enables `ssh.service`; switching off stops and disables `ssh.socket` and `ssh.service`. None of this has run on a board yet: NET0 items 6 and AT-037 stay open.

**As built (NET2, catalogue 37).** The classes are `network` and `network-revert` ([ADR 0014](0014-privileged-system-service.md)). One change waits at a time. The broker writes the request of the way back and sets a systemd timer for 180 seconds before the worker applies anything. With NetworkManager the trial is `nmcli device modify`, which changes only the running device, and confirming changes the profile; with networkd the trial is a drop-in under `/run`, and confirming writes one under `/etc`. A reboot therefore drops an unconfirmed change. Chosen servers that do not appear are taken back at once. A change is only reported as taken back when a way back has succeeded: after the time and a grace of 15 seconds the broker takes the result of the timer's worker, or runs the way back itself; until then the change keeps waiting. Where NetworkManager cannot set the running device anew, the saved connection is activated again. None of this has run on a board: NET0 items 2, 3 and AT-036 stay open, and NET2 is not released before them.

**As built (NET3 to NET5, catalogue 37).**

- **Address.** A private IPv4 address with prefix, router and at least one DNS server, on trial like DNS. Under networkd an address that a file of the system itself fixes is shown and not changed, because a drop-in cannot take it away safely. Under networkd the drop-ins of Oarfish under `/etc` are set aside for the trial, also on the way back to DHCP, because a drop-in under `/run` cannot take them away. After a restart before the confirmation the hardware is therefore on DHCP until the service has started and the broker has brought them back.
- **Further Wi-Fi.** WPA passphrase networks, at most eight, one file each. NetworkManager loads its file at once, below the priority of the active connection. Under netplan the file is checked and not applied, so the active connection is not interrupted: the network counts from the next restart, and netplan knows no priority.
- **Wi-Fi off with cable.** This differs from W2 and W5: the operation is `network.cable_only_set`, the Wi-Fi interface is disconnected and the radio is not switched off, because both systems keep the radio state over a restart. A timer of systemd runs the class `network-radio` every 15 seconds; it connects Wi-Fi when the cable has no link, address or route, or when the service of Oarfish does not run. The service does not watch the links itself. After a restart the service asks for the state once, and the broker sets the timer again.

None of this has run on a board; AT-036 stays open.

## Steps

NET0 to NET5 in [`ROADMAP.md`](../ROADMAP.md#network-settings-in-v010-beta1-d-c171). SSH1 and NET2 to NET5 need a new component set. SSH1 needs no rollback frame.

## Spike NET0 (before any code)

On both cards, with a way back that does not depend on the network:

1. Which programs own the configuration, and in which files.
2. A DNS change applied and reverted through each backend.
3. An unconfirmed change followed by pulled power: the old state is back.
4. Whether the worker sandbox can reach what it needs without a new capability.
5. Switching the Wi-Fi radio off and on, and its state after a reboot.
6. SSH: which units start it, what configuration is effective, whether the file of W7 wins, and an installation where the file is written first.

If 3 or 4 fails on a system, that setting is not offered there and the owner decides how to go on.

## Tests

Against a fake broker: confirm, timeout, restart while a change waits, a second change while one waits, invalid arguments, no secret in any output. On both boards: AT-036.

## Not decided here

The exact times of W3 and W5, and whether Raspberry Pi OS needs a third adapter for netplan above NetworkManager.

## Note: testing a change (2026-12-28)

While a change waits, the page tests it and shows the result: each DNS server is
asked for one name, the hardware resolves that name, and a connection to it is
opened. The name is the host that updates come from. The service does this
without privileges; the servers are read from the hardware, never taken from the
request, and no address is logged. The result only informs. Keeping a change and
the automatic way back are unchanged. With two connections, the last two stages
may go over the other one.
