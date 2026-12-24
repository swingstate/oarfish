# Oarfish

Oarfish is a web interface for managing a small ARM Linux computer, such as a Raspberry Pi: watch it, manage its services, drives and network access, and update it, without opening a shell for everyday administration. It is written for people who run a home server or a small appliance and do not want to administer it on the command line.

It is one Go program with the web interface built in. The hardware needs no Node.js, Python, database, Git or container runtime to run it.

**Status: alpha.** The newest release is [v0.1.0-alpha.30](https://github.com/swingstate/oarfish/releases/tag/v0.1.0-alpha.30) (prerelease). It has been tried on a Raspberry Pi Zero 2 W with Raspberry Pi OS Lite 64-bit, and partly on a Raspberry Pi 5 with Ubuntu Server. No combination of hardware and operating system counts as **Verified** yet ([rules](docs/VERIFIED.md)). Expect defects and changes, and do not rely on it for data you cannot lose.

![Dashboard with CPU, memory, storage, network and hardware](docs/images/dashboard.png)

![Storage page with a RAID 1 array, a USB stick and the boot medium](docs/images/storage.png)

![Files page with two panes](docs/images/files.png)

*Screenshots of the alpha.30 interface with made-up demo data.*

## What it can do (released in alpha.30)

- **Dashboard:** live CPU, memory, temperature, storage and network values, with alerts.
- **Hardware:** detected board, operating system and capabilities. The name of the hardware can be changed.
- **Services and power:** list systemd services; start, stop and restart them; reboot and shut down.
- **Storage:** show, mount and format drives, and build a RAID 1 from two drives. The system drive is never offered for formatting.
- **Files:** browse, view text files and download, in two panes. Read-only.
- **Network:** interfaces, addresses, Wi-Fi signal, gateway and DNS servers.
- **Updates:** update Oarfish from the interface. The signature is checked, the new version is health-checked, and a failed update is rolled back.
- **Access:** one local administrator account, a second password prompt for changes (administration mode), an audit log, and HTTPS in the home network.
- **Optional plugins:** Tailscale (install, sign in, reach Oarfish through your tailnet) and Containers (install Podman; list, start, stop and restart containers).
- German and English, light and dark.

## On `main`, not released yet

- Changing files: create, rename, move, copy, delete with a trash, upload, edit text, archives, permissions.
- Network shares (SMB, NFS).
- Installing apps as containers: Excalidraw, Uptime Kuma, Syncthing.
- A larger account page and live CPU and memory per service.

## Planned

More apps, backup and restore, two-factor login, operating system updates from the interface, Docker support, and later an optional read-only assistant. The order is in [`docs/ROADMAP.md`](docs/ROADMAP.md).

## What it is not

- Not an operating system or a distribution. It is installed on an existing Linux.
- Not a web terminal. There is no shell or generic command execution, neither for the user nor for plugins.
- Not a cloud service. There is no Oarfish account online and the installer sends no telemetry. Releases are downloaded from GitHub.
- Not a multi-user system. There is one administrator.
- Not for 32-bit ARM or x86. Releases are built for Linux ARM64 only.
- Not finished. See the status above.

## Architecture

```mermaid
flowchart TB
    browser["Browser"]
    github["GitHub Releases<br>(signed)"]

    subgraph hw["Hardware: Linux ARM64 with systemd"]
        service["<b>oarfish</b> service, unprivileged<br>web UI, API, login, audit"]
        plugins["Plugins, separate processes<br>Tailscale, Containers"]
        broker["<b>Privilege broker</b>, root<br>fixed list of typed operations"]
        worker["Short-lived workers<br>one per task"]
        helper["<b>Update helper</b>, root<br>verify, switch, roll back"]
        linux["Linux: procfs, sysfs, systemd,<br>drives, network"]
    end

    browser -- "HTTPS in the LAN, HTTP on loopback<br>port 8484" --> service
    service -- "reads" --> linux
    service <--> plugins
    service -- "Unix socket" --> broker
    service -- "Unix socket" --> helper
    broker -- "starts" --> worker
    broker -- "starts and stops" --> plugins
    broker -- "systemctl" --> linux
    worker --> linux
    service -- "HTTPS pull" --> github
```

The service that answers the browser runs without root. Anything that needs root goes through a broker that accepts only a fixed set of operations with checked arguments. Updates are pulled by the hardware itself; nothing connects to it from GitHub. Details: [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) and the decision records in [`docs/adr/`](docs/adr/).

## Install

You need 64-bit ARM Linux with systemd, OpenSSL 3 or newer and root access.

```bash
curl -fsSLO https://github.com/swingstate/oarfish/releases/download/v0.1.0-alpha.30/install.sh
less install.sh                  # read it first
sudo sh install.sh --dry-run     # changes nothing
sudo sh install.sh
```

The installer verifies the release signatures before it installs anything. It prints the addresses, the certificate fingerprint and a one-time setup link. A first installation serves HTTPS on port 8484 in the local network with a self-signed certificate; `--loopback-only` limits it to `127.0.0.1`. Full instructions, uninstall and troubleshooting: [`docs/INSTALL.md`](docs/INSTALL.md).

## Development

You need Go (version in [`backend/go.mod`](backend/go.mod)), Node.js 22 or 24, npm and make.

```bash
make deps    # npm ci
make build   # frontend and host binary -> bin/oarfish
mkdir -m 0700 -p .dev-state
bin/oarfish -state-dir .dev-state   # http://127.0.0.1:8484, setup token in .dev-state/setup-token
```

Other targets: `make dev`, `make test`, `make lint`, `make build-arm64`, `make release-bundle`. See [`docs/DEVELOPMENT.md`](docs/DEVELOPMENT.md).

| Path | Content |
|---|---|
| `backend/` | Go: the service, the update helper, the privilege broker, the worker and the plugins |
| `frontend/` | Svelte 5 and TypeScript, built with Vite and embedded into the binary |
| `install/` | Installer and systemd units |
| `scripts/` | Release packaging, signing, verification and tests |
| `docs/` | Specification, decision records, roadmap and guides |

The authoritative specification is [`docs/PFLICHTENHEFT.md`](docs/PFLICHTENHEFT.md) (German). The rules for the implementation agent are in [`docs/AGENT_RULES.md`](docs/AGENT_RULES.md).

## License

Apache License 2.0, see [`LICENSE`](LICENSE). Third-party notices: [`THIRD_PARTY_NOTICES.txt`](THIRD_PARTY_NOTICES.txt).
