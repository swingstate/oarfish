# Oarfish

Run your own small server from the browser.

Oarfish is web-based management for self-hosting on ARM single-board computers. You install it once, and from then on you do everything in the web interface: add apps, set up drives, manage files, keep an eye on the hardware, update. No terminal needed for daily use.

![Dashboard with CPU, memory, storage, network, apps and hardware](docs/images/dashboard.png)

## Key features

- **Apps with a click.** AdGuard Home, Audiobookshelf, Excalidraw, Jellyfin, Navidrome, PhotoPrism, Pi-hole, Safebucket, Syncthing, Uptime Kuma and Vaultwarden are ready to add. Each app is updated on its own, with a way back to the previous version, and a mark shows where it has been tested. You can also run your own containers, including images from a private registry.
- **Drives and RAID.** Mount and format drives, or mirror two of them as a RAID 1. The system drive is never offered for formatting.
- **A real file manager.** Two panes, upload, copy, move, a trash, a text editor, archives, and network shares (SMB and NFS). Switch it on under Extensions.
- **Updates in one place.** Oarfish updates itself, checks the signature first and goes back if the new version does not start properly. Normal and security updates of the operating system are installed from the same page.
- **Backup and restore.** Save your account, settings and shares into one encrypted file, as a download, on a drive or in a network folder. App data and your own files are not part of it.
- **Remote access.** Add Tailscale and reach your hardware from anywhere, without opening a port on your router.

![The Apps page with three running apps](docs/images/apps.png)

![The Hardware page with a drawing of the board, load, processes and temperatures](docs/images/hardware.png)

## Also in the box

- Live view of CPU, memory, temperature, fan, storage and network, with a warning on undervoltage.
- Services, processes, the system log and recent changes on one page. Reboot or shut down.
- See your network connections and give the hardware a new name.
- One administrator account, with an optional one-time code from an authenticator app. Changes ask for the password again and are written to a log.
- HTTPS in your home network, with an optional certificate of your own so the browser stops warning.
- English and German, light and dark.

![The Storage page with a RAID 1, a USB stick and the SD card](docs/images/storage.png)

## On your phone

An installable dashboard for the phone is being built.

<!-- Phone dashboard screenshot: add docs/images/pwa-dashboard.png here once the app exists. -->

## Hardware

Oarfish is developed on the Raspberry Pi Zero 2 W and the Raspberry Pi 5, with Raspberry Pi OS and Ubuntu Server. Support for Radxa boards with Rockchip chips is coming.

It is a single program. You do not need Node.js, Python, a database or Git on the hardware.

## Install

You need a 64-bit ARM Linux with systemd and OpenSSL 3, and root access. This fetches the installer of the newest release and runs it:

```bash
TAG=$(curl -fsSL https://api.github.com/repos/swingstate/oarfish/releases | awk -F'"' '/"tag_name"/ && !t {t=$4} END {print t}')
curl -fsSLO "https://github.com/swingstate/oarfish/releases/download/$TAG/install.sh"
sudo sh install.sh
```

The installer checks the release signatures before it changes anything. At the end it shows the address and a one-time link to create your account. More in [`docs/INSTALL.md`](docs/INSTALL.md), including how to uninstall.

## Good to know

Oarfish has not reached 1.0 yet. Things change quickly and can break, so keep a copy of anything you cannot afford to lose.

It is **not**:

- an operating system. It runs on the Linux you already have.
- a web terminal. Nobody gets a shell through it, plugins included.
- a cloud service. There is no online account and no telemetry from the installer.
- made for teams. There is one administrator.
- built for 32-bit ARM or x86.

## How it works

![Architecture: a browser talks to the unprivileged oarfish service on the hardware; the service uses plugins, a root update helper and a root privilege broker, and pulls signed releases from GitHub](docs/images/architecture.svg)

The part that talks to your browser runs without root. Whatever needs root goes through a small broker that only knows a fixed list of operations. Updates are pulled by your hardware; nothing reaches in from outside. Details are in [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) and [`docs/adr/`](docs/adr/).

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
