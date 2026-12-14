# VR0: API fields used by VR1

Routes are those of `apiRoutes` in `backend/internal/server/api.go`, plus `/healthz` of `server.go`. Names are the JSON names of the backend. VR1 reads nothing that is not read today, except where a line says so.

## Per page

| Page or part | Routes | Line |
|---|---|---|
| Shell, header | `GET session`, `GET`/`POST`/`DELETE admin`, `GET update/notice`, `GET plugins`, `/healthz` | no new route, no new field |
| Anmelden, Einrichten, power status | `GET`/`POST session`, `POST setup`, `/healthz` | no new route, no new field |
| Theme choice | none | no new route, no new field |
| Dashboard | `GET metrics`, `GET events`, `GET plugins/view` | no new route, no new field |
| Gerät | `GET device`, `GET host`, `GET metrics`, `GET events`, `GET plugins/view` | no new field; **new on this page:** `metrics` and `events` for usage, load, memory and uptime |
| Speicher | `GET metrics`, `GET events`, `GET device`, `GET plugins/view` | no new route, no new field |
| Netzwerk | `GET metrics`, `GET events`, `GET plugins/view` | no new route, no new field |
| Aktivität | `GET services`, `GET`/`POST services/action`, `GET`/`POST power` | no new route, no new field |
| Update | `GET update`, `POST update/check`, `update/apply`, `update/discard` | no new route, no new field |
| Einstellungen | `GET`/`POST settings`, `POST settings/confirm`, `DELETE settings/notice`, `GET about`, `GET update/notice` | no new route, no new field |
| Konto | `POST account/password` | no new route, no new field |
| Erweiterungen, plugin pages | `GET plugins`, `GET plugins/detail`, `POST plugins/manage`, `GET plugins/view`, `POST plugins/action` | no new route, no new field |

No element of VR1a or VR1b needs a new route, a new field or a backend change.

## Answer fields

Every answer under `/api/v1` listed here has `schema_version`.

| Route | Fields |
|---|---|
| `metrics` | `collected_at`, `hostname`, `uptime_seconds`; `cpu`: `usage_percent`, `cores`, `load` (`one`, `five`, `fifteen`), `frequency` (`current_mhz`, `max_mhz`), `governor`; `memory`: `total_bytes`, `available_bytes`, `used_bytes`, `swap_total_bytes`, `swap_used_bytes`; `temperatures[]`: `id`, `name`, `source`, `cpu`, `celsius`; `storage[]`: `mount_point`, `fs_type`, `total_bytes`, `used_bytes`, `available_bytes`, `used_percent`, `device`, `disk`, `removable`, `usb`; `mounts[]`: `mount_point`, `fs_type`, `kind`, `total_bytes`, `used_bytes`, `available_bytes`, `used_percent`; `network[]`: `name`, `kind`, `state`, `link_up`, `speed_mbps`, `rx_bytes`, `tx_bytes`, `ipv4`, `ipv6`, `ipv4_cidr`, `ipv6_cidr`, `signal` (`level_dbm`, `link_quality`), `ipv6_hidden`; `routing`: `ipv4`, `ipv6` (`status`, `interface`, `gateway`, `gateway_hidden`), `dns` (`status`, `servers[]` (`address`, `local`), `hidden`, `via_local_resolver`); `device`: `model`, `soc_family`, `arch`, `os_pretty_name`, `kernel_release`, `support_tier`, `support_reason`, `support_explanation_key`, `generic_mode`; `alerts[]`: `id`, `level`, `cause` (`key`, `params`), `impact`, `next_step`; `history`: `interval_seconds`, `cpu_percent`, `memory_used_percent`, `temperature_celsius` |
| `events` | the `metrics` snapshot as a stream |
| `device` | `hardware`: `vendor`, `model`, `soc_family`, `arch`, `revision_code`, `memory_total_bytes`, `memory_installed_bytes`; `os`: `id`, `id_like`, `version_id`, `pretty_name`, `adapter`, `adapter_status`; `kernel.release`; `profile`: `id`, `version`, `matched_by`; `support`: `tier`, `reason`, `explanation_key`, `limitations`, `board_actions_allowed`; `capabilities[]`: `id`, `available`, `source`, `reason`; `sensors.cpu_temperature_celsius`; `boot_medium.type` |
| `host` | `kinds[]`: `kind`, `status`, `truncated`, `facts[]`: `ref`, `state`, `active`, `start_mode`, `install`, `version`, `config`, `family`, `port`, `scope`, `owner`, `interface` |
| `services` | `read_at`, `broker_available`, `start_modes`, `start_modes_read_at`, `counts` (`total`, `active`, `failed`, `inactive`), `services[]`: `name`, `description`, `load_state`, `active_state`, `sub_state`, `start_mode`, `denied`, `restart_only`, `critical`, `actions` |
| `services/action` | `action`: `unit`, `action`, `step`, `started_at`, `finished_at`, `code`, `state`, `retry_after_s` |
| `power` | `broker_available`, `waiting[]`: `kind`, `count` |
| `update` | `installed_version`; `helper`: `present`, `error`, `phase`, `staged_version`, `needs_attention`, `cooldown_version`, `cooldown_remaining_s`, `socket_restart_pending`, `handing_over`; `check`: `state`, `checked_at`, `error`, `throttled`, `next_check_at`; `available`: `version`, `channel`, `notes`, `download_size`, `verified`, `verify_error`; `job`: `kind`, `step`, `version`, `running`, `started_at`, `finished_at`, `error`, `differs`, `set_changes[]` (`name`, `change`, `mode`); `last_result`: `to`, `from`, `outcome`, `reason_code`, `finished_at`, `components_updated`; `installer`: `required`, `version`, `code`, `instruction`, `differs` |
| `update/notice` | `available.version` |
| `settings` | `lan`, `from_lan`, `lan_off_available`, `pending` (`kind`, `remaining_seconds`, `window_seconds`), `notice` (`kind`, `at`), `addresses`, `cert_sha256`, `key_sha256`, `update_notice` |
| `about` | `version`, `commit`, `build_date`, `architecture`, `board_profile`, `release_keys` |
| `session` | `state`, `username`, `csrf_token`, `expires_at`, `idle_expires_at`, `idle_timeout_seconds`, `admin` |
| `plugins` | `system`, `any_available`, `plugins[]`: `id`, `version`, `name_key`, `summary_key`, `state`, `reason`, `failures`, `contributions[]` (`point`, `group`, `page`, `view`, `object`, `label_key`, `action`, `needs_admin`), `texts` |
| `plugins/detail` | `plugin`, `publisher`, `sandbox`, `state_max_bytes`, `platforms` (`arch`, `os_adapters`, `boards`, `requires`), `keeps_packages`, `capabilities[]` (`id`, `reason_key`, `granted`), `packages`, `host_software`, `host_touches`, `effects`, `host_facts[]` (`kind`, `ref`, `state`, `preflight`), `host_read`, `diagnostic` (`state`, `version`), `diagnostic_provided` |
| `plugins/view` | `read_at`, `stale`, `elements[]` as defined in contract table C-4 |
| `/healthz` | `status`, `version`, and on loopback `lan` (`addresses`, `cert_sha256`) |

## Wanted, not in VR1

The mockup shows these. Each needs a new source. None is planned by this record.

| Wanted | Needs |
|---|---|
| WLAN network name, frequency, connected since | New fields of `metrics` (ORB-NET-002 recommends the name) |
| CPU core name, usage per core | New fields |
| Memory cache | New field |
| Disk input and output | New measurement |
| Audit list "Änderungen" | New read route over the audit log |
| Process list, journal | New routes (ORB-PRC, ORB-LOG reserve) |
| Number of apps affected by a restart | G10 |
| Ending other sessions | New route |
