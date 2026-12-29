<div align="center">

<img src="docs/images/hero.svg" width="100%" alt="Oarfish. GUI first management for ARM based SBCs">

[Apps](#apps) · [Phone](#on-your-phone) · [Features](#everything-in-the-browser) · [Install](#install) · [Hardware](#hardware) · [How it works](#how-it-works)

</div>

<p align="center"><b>Self-host your apps on an ARM board, from a modern web interface that is easy to use.</b><br>
Set it up once, then do everything in the browser. No terminal, no SSH.</p>

<p align="center"><a href="docs/images/dashboard.png"><img src="docs/images/dashboard.png" width="100%" alt="Dashboard on a Raspberry Pi 5 with running apps"></a></p>

## Apps

Your apps run in separate **Podman** containers, without root. Oarfish sets everything up and shows you the changes before it makes them.

These are the first verified apps, and more will be added from time to time. Vaultwarden, Immich, Paperless-ngx, LibreChat and Home Assistant are new and still waiting for their check.

| For | Ready to add <img src="docs/images/spacer.svg" width="1200" height="1" alt=""> |
|---|---|
| Photos, films, music and audiobooks | PhotoPrism · Immich · Jellyfin · Navidrome · Audiobookshelf |
| Files, documents and passwords | Syncthing · Safebucket · Paperless-ngx · Vaultwarden |
| AI chat with your own API key | LibreChat |
| Your network | AdGuard Home · Pi-hole · Uptime Kuma |
| Smart home | Home Assistant |
| Sketching | Excalidraw |

- **One click** to add an app and open it.
- **Updates you control**, app by app, with a way back.
- **Your own images**, also from a private registry.
- **Docker already there?** Oarfish can show, start, stop and restart those containers if you allow it. Full Docker support is coming.

> [!NOTE]
> Apps need Raspberry Pi OS (Debian 13) or Ubuntu Server 26.04. Switch them on under **Extensions**.

## On your phone

Oarfish is a **PWA** (Progressive Web App): a website you can install like an app. Open it in your phone's browser and add it to the home screen. It gets its own icon and a layout made for small screens, with no app store involved. It works while your phone can reach your hardware; there is no offline mode.

<table>
  <tr>
    <td width="25%" align="center"><a href="docs/images/phone-dashboard.png"><img src="docs/images/phone-dashboard.png" width="400" alt="Phone view: Dashboard"></a><br><sub><b>Dashboard</b></sub></td>
    <td width="25%" align="center"><a href="docs/images/phone-apps.png"><img src="docs/images/phone-apps.png" width="400" alt="Phone view: Apps"></a><br><sub><b>Apps</b></sub></td>
    <td width="25%" align="center"><a href="docs/images/phone-hardware.png"><img src="docs/images/phone-hardware.png" width="400" alt="Phone view: Hardware"></a><br><sub><b>Hardware</b></sub></td>
    <td width="25%" align="center"><a href="docs/images/phone-storage.png"><img src="docs/images/phone-storage.png" width="400" alt="Phone view: Storage"></a><br><sub><b>Storage</b></sub></td>
  </tr>
</table>

## Everything in the browser

<table>
  <tr>
    <td width="33%" align="center"><a href="docs/images/apps.png"><img src="docs/images/apps.png" width="400" alt="Desktop view: Apps"></a><br><sub><b>Apps</b></sub></td>
    <td width="33%" align="center"><a href="docs/images/hardware.png"><img src="docs/images/hardware.png" width="400" alt="Desktop view: Hardware"></a><br><sub><b>Hardware</b></sub></td>
    <td width="33%" align="center"><a href="docs/images/storage.png"><img src="docs/images/storage.png" width="400" alt="Desktop view: Storage"></a><br><sub><b>Storage</b></sub></td>
  </tr>
</table>

| Area | What you can do <img src="docs/images/spacer.svg" width="1200" height="1" alt=""> |
|---|---|
| **Overview** | See CPU, memory, temperature, fan, storage and network live |
| **Storage** | Mount and format drives, or mirror two as a RAID 1 |
| **Files** | Manage files in two panes and set up network shares (SMB, NFS) |
| **Backup** | Save account, settings and shares into one encrypted file. App data and your own files are not included |
| **Updates** | Update Oarfish (signed, with rollback), the operating system, kernel and firmware |
| **Network** | Use HTTPS at home, manage SSH access, reach it from anywhere with Tailscale |
| **Activity** | Check services, processes and logs, reboot and shut down |
| **Security** | Sign in with a second factor |

Files, Backup and Tailscale are plugins, like Apps. The interface speaks English and German, light or dark.

## Install

You need a 64-bit ARM Linux with systemd and OpenSSL 3, and root access.

```bash
TAG=$(curl -fsSL https://api.github.com/repos/swingstate/oarfish/releases | awk -F'"' '/"tag_name"/ && $4 ~ /^v/ && !t {t=$4} END {print t}')
curl -fsSLO "https://github.com/swingstate/oarfish/releases/download/$TAG/install.sh"
sudo sh install.sh
```

The installer checks the release signatures before it changes anything. Then:

1. **Open** the address it shows you.
2. **Create your account** with the one-time link.
3. **Add your first app:** switch on Apps under **Extensions** and pick one.

More in [`docs/INSTALL.md`](docs/INSTALL.md), including how to uninstall.

## Hardware

Developed on the **Raspberry Pi 5** and the **Raspberry Pi Zero 2 W**, with Raspberry Pi OS and Ubuntu Server. Radxa boards with Rockchip chips are coming. The bigger apps are happier on a Pi 5.

Each supported board has a signed **board profile**, so the interface shows the right board, the right sensors and how well it is supported. New profiles come with Oarfish updates. Boards without one still run, with the basics.

> [!WARNING]
> Oarfish hasn't reached 1.0 yet. Things can change and break, so keep a copy of anything you can't afford to lose.

Oarfish is **not** an operating system, a web terminal or a cloud service. It runs on the Linux you already have, needs no online account and sends no telemetry. For now there is one admin account, and there is no 32-bit ARM or x86 build.

## How it works

It is a single program: no Node.js, Python, database or Git on the hardware.

![Architecture: a browser talks to the unprivileged oarfish service on the hardware; the service uses plugins, a root update helper and a root privilege broker, and pulls signed releases from GitHub](docs/images/architecture.svg)

The part that talks to your browser runs without root. Whatever needs root goes through a small broker that only knows a fixed list of operations. Updates are pulled by your hardware; nothing reaches in from outside. Details are in [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) and [`docs/adr/`](docs/adr/).

## Development

<details>
<summary>Build it yourself</summary>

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

</details>

## License

Apache License 2.0, see [`LICENSE`](LICENSE). Third-party notices: [`THIRD_PARTY_NOTICES.txt`](THIRD_PARTY_NOTICES.txt).
