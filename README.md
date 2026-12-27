<div align="center">

<img src="docs/images/hero.svg" width="100%" alt="Oarfish. GUI first: run and manage your SBC server from the browser.">

[Screenshots](#screenshots) · [What you get](#what-you-get) · [Apps](#containerized-apps) · [Board profiles](#board-profiles) · [Install](#install) · [How it works](#how-it-works)

</div>

Oarfish is web-based management for self-hosting on ARM single-board computers. Once installed, all hosting & OS management tasks are done in the browser: add apps as containers, set up drives, manage your files, keep an eye on the hardware and keep the system and your apps up to date. Day to day, there's no need to open a terminal or an SSH connection.

## Screenshots

Click a picture to see it full size.

<table>
<tr>
<td width="50%" align="center"><a href="docs/images/dashboard.png"><img src="docs/images/dashboard.png" width="400" alt="Dashboard with CPU, memory, storage, network, apps and hardware"></a><br><sub><b>Dashboard</b>: how Oarfish is doing</sub></td>
<td width="50%" align="center"><a href="docs/images/apps.png"><img src="docs/images/apps.png" width="400" alt="Apps page with three running apps"></a><br><sub><b>Apps</b>: add, open, stop and remove</sub></td>
</tr>
<tr>
<td width="50%" align="center"><a href="docs/images/hardware.png"><img src="docs/images/hardware.png" width="400" alt="Hardware page with a drawing of a Raspberry Pi 5, load and processes"></a><br><sub><b>Hardware</b>: your board with all the details</sub></td>
<td width="50%" align="center"><a href="docs/images/storage.png"><img src="docs/images/storage.png" width="400" alt="Storage page with a RAID 1, a USB stick and the SD card"></a><br><sub><b>Storage</b>: drives and optional RAID arrays</sub></td>
</tr>
</table>

## What you get

Oarfish comes in two parts: the **Core**, which is always there, and **plugins** you switch on when you need the functionality.

### Core

- **Live overview.** CPU, memory, temperature, fan, storage and network.
- **Drives and RAID.** Mount and format drives, or mirror two of them as a RAID 1.
- **Updates in one place.** Oarfish updates itself. It checks the signature first and goes back if the new version doesn't start properly. Normal and security updates of the operating system are on the same page.
- **Network.** See your connections and give your hardware a name. Use HTTPS in your home network, with your own certificate if you want the browser to stop warning.
- **Activity.** Services, processes, the system log and recent changes, plus reboot and shut down.
- **Two-factor sign-in.** Add a one-time code from an authenticator app if you like.
- **Your way.** English or German, light or dark.

### Plugins

You find them under **Extensions**. They come with Oarfish and are signed like the rest of it.

| Plugin | What it does for you |
|---|---|
| **Apps** | Runs ready-made apps and your own containers. More under [Containerized apps](#containerized-apps). |
| **Files** | A file manager with two panes: upload, copy, move, trash, text editor, archives, and network shares (SMB and NFS). |
| **Backup** | Saves your account, settings and shares into one encrypted file: as a download, on a drive or in a network folder. App data and your own files are not included. |
| **Remote access** | Adds Tailscale, so you can reach your hardware from anywhere without opening a port on your router. |

### Containerized apps

Every app runs in its own container. The engine behind it is **Podman**: Oarfish installs it for you, after showing what will change, and runs your apps without root rights.

| For | Ready to add |
|---|---|
| Photos, films, music and audiobooks | PhotoPrism · Jellyfin · Navidrome · Audiobookshelf |
| Files and passwords | Syncthing · Safebucket · Vaultwarden |
| Your network | AdGuard Home · Pi-hole · Uptime Kuma |
| Sketching | Excalidraw |

- **One click to add.** Pick an app and open it from the same page.
- **Updates you control.** Each app is updated on its own, with a way back to the previous version.
- **Bring your own.** Run any image, also from a private registry.
- **Already using Docker?** Oarfish can show, start, stop and restart your containers if you allow it. It changes nothing else. Full Docker support is coming.

> [!NOTE]
> Apps need Raspberry Pi OS (Debian 13) or Ubuntu Server 26.04. The bigger ones are happier on a Raspberry Pi 5 than on a Pi Zero 2 W.

### Board profiles

A board profile is a short, signed description of one board. It tells Oarfish what it is running on, so the interface fits your hardware instead of guessing.

With a profile you get:

- **The right picture.** The board's name and installed memory on the Hardware page, with a drawing of the built-in boards.
- **The right sensors.** Temperature, and on the Raspberry Pi 5 also fan speed and undervoltage.
- **A clear status.** How well the board is supported, and what its limits are.

Profiles for the **Raspberry Pi 5** and the **Raspberry Pi Zero 2 W** are built in. New or improved ones can arrive without a new Oarfish release: choose **Check for new** on the Hardware page, or upload the files. Only signed profiles are accepted.

No profile for your board? Oarfish still runs, in a generic mode with the basics.

## On your phone

An installable dashboard for the phone is in the works.

<!-- Phone dashboard screenshot: add docs/images/pwa-dashboard.png here once the app exists. -->

## Hardware

Oarfish is developed on the **Raspberry Pi 5** and the **Raspberry Pi Zero 2 W**, with Raspberry Pi OS and Ubuntu Server. Support for Radxa boards with Rockchip chips is coming.

It is a single program. You don't need Node.js, Python, a database or Git on the hardware.

## Install

You need a 64-bit ARM Linux with systemd and OpenSSL 3, and root access. This fetches the installer of the newest release and runs it:

```bash
TAG=$(curl -fsSL https://api.github.com/repos/swingstate/oarfish/releases | awk -F'"' '/"tag_name"/ && !t {t=$4} END {print t}')
curl -fsSLO "https://github.com/swingstate/oarfish/releases/download/$TAG/install.sh"
sudo sh install.sh
```

The installer checks the release signatures before it changes anything. Then:

1. **Open** the address it shows you in your browser.
2. **Create your account** with the one-time link.
3. **Add your first app:** switch on Apps under **Extensions** and pick one.

More in [`docs/INSTALL.md`](docs/INSTALL.md), including how to uninstall.

## Good to know

> [!WARNING]
> Oarfish hasn't reached 1.0 yet. Things change quickly and can break, so keep a copy of anything you can't afford to lose.

Oarfish is **not**:

- an operating system. It runs on the Linux you already have.
- a web terminal. Nobody gets a shell through it, plugins included.
- a cloud service. There is no online account, and the installer sends no telemetry.
- made for teams. For now there is one admin account.
- built for 32-bit ARM or x86.

## How it works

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
