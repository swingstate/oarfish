// Package audit writes the administrative audit trail of ADR 0009, E7: an own
// append-only JSON-lines file below the state directory, with fixed, typed
// fields only. No field takes free text from a request, so a password or token
// cannot end up in an entry by accident (ORB-SEC-006, ORB-SEC-007).
//
// Writes are buffered. The buffer is written 30 seconds after its first entry,
// before a rotation and at Close; there is no fsync per entry (ORB-NFR-009).
// The accepted cost is that the last seconds can be lost on a power failure.
// The one exception is RecordDurable, for an accepted reboot or shutdown
// (ADR 0011 B5): it writes the buffer and fsyncs the file before it returns,
// because the stop of the service follows within seconds.
// A failed write never stops the service and never blocks a request: it is
// counted and reported to the journal as a plain message without data.
package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/securefile"
	"github.com/swingstate/oarfish/backend/internal/unitname"
)

// File layout and budgets.
const (
	DirName         = "audit"
	FileName        = "audit.jsonl"
	MaxFileSize     = 1 << 20 // rotate before a file would grow past 1 MiB
	Files           = 4       // audit.jsonl and audit.jsonl.1 to .3: at most 4 MiB
	FlushDelay      = 30 * time.Second
	AggregateWindow = time.Minute
	maxBuffered     = 64 << 10
)

// The second ring (ADR 0012 N7 "Audit flood", ADR 0009 A4 as amended): what a
// client without a session can cause (login_failed, request_rejected) goes to
// rejected.jsonl, 2 files of 256 KiB, so a flood never rotates an
// administrative action out of the main ring. The window of a kind grows from
// one minute to 15 minutes after five windows in a row.
const (
	RejectedFileName    = "rejected.jsonl"
	RejectedMaxFileSize = 256 << 10
	RejectedFiles       = 2
	GrownWindow         = 15 * time.Minute
	WindowsBeforeGrowth = 5
)

// rejectedActions are the actions of the second ring.
var rejectedActions = map[Action]bool{LoginFailed: true, MFAFailed: true, RequestRejected: true}

// Action is what happened. The set is closed.
type Action string

// The actions of G5.1.
const (
	SetupCompleted       Action = "setup_completed"
	LoginSucceeded       Action = "login_succeeded"
	LoginFailed          Action = "login_failed" // aggregated
	Logout               Action = "logout"
	PasswordChanged      Action = "password_changed"
	PasswordChangeFailed Action = "password_change_failed"
	ProfileChanged       Action = "profile_changed"
	SessionEnded         Action = "session_ended"
	RequestRejected      Action = "request_rejected" // aggregated
	// The second factor (ADR 0024 T10). No entry carries a code or a secret.
	MFAEnabled               Action = "mfa_enabled"
	MFADisabled              Action = "mfa_disabled"
	MFARecoveryCodesReplaced Action = "mfa_recovery_codes_replaced"
	MFARecoveryCodeUsed      Action = "mfa_recovery_code_used"
	MFAFailed                Action = "mfa_failed" // aggregated
	MFABrowserTrusted        Action = "mfa_browser_trusted"
	MFABrowserUntrusted      Action = "mfa_browser_untrusted"
	// The actions of the update (ADR 0009 amendment A6). Neither is aggregated.
	UpdateStarted  Action = "update_started"
	UpdateFinished Action = "update_finished"
	// The service actions of the privilege broker (ADR 0009 amendment A7, the
	// part of step G7.4). None is aggregated.
	ServiceStart   Action = "service_start"
	ServiceStop    Action = "service_stop"
	ServiceRestart Action = "service_restart"
	// The power actions (ADR 0009 amendment A7, the part of step G7.5). Neither
	// is aggregated.
	SystemReboot   Action = "system_reboot"
	SystemPoweroff Action = "system_poweroff"
	// The administration mode (ADR 0014 S10, TR1b-1). AdminOpened and
	// AdminClosed are not aggregated; AdminFailed (a password that was not
	// accepted, a refusal of the broker) is.
	AdminOpened Action = "admin_opened"
	AdminClosed Action = "admin_closed"
	AdminFailed Action = "admin_failed" // aggregated

	// The commit-confirmed settings (ADR 0012 N8), target settings.
	SettingChanged    Action = "setting_changed"
	SettingConfirmed  Action = "setting_confirmed"
	SettingRolledBack Action = "setting_rolled_back"

	// The plugin system (ADR 0015 P6, A4; G8.2). The target of the plugin
	// actions is plugin/<id>, that of HostUseConfirmed host/<kind>/<ref>.
	// G8.2 added the vocabulary; G8.3 records them (the plugin host and the
	// routes of /api/v1/plugins). plugin_failed is aggregated.
	PluginInstalled   Action = "plugin_installed"
	PluginApproved    Action = "plugin_approved"
	PluginRevoked     Action = "plugin_revoked"
	PluginActivated   Action = "plugin_activated"
	PluginDeactivated Action = "plugin_deactivated"
	PluginRemoved     Action = "plugin_removed"
	PluginDataDeleted Action = "plugin_data_deleted"
	PluginFailed      Action = "plugin_failed"
	HostUseConfirmed  Action = "host_use_confirmed"
	// The package of Tailscale (ADR 0016; G9.2), target plugin/tailscale.
	// tailscale_failed is aggregated.
	TailscaleInstalled Action = "tailscale_installed"
	TailscaleRemoved   Action = "tailscale_removed"
	TailscaleFailed    Action = "tailscale_failed"
	// The package of a container engine (ADR 0019; G10.1), target
	// plugin/containers. engine_failed is aggregated.
	EngineInstalled Action = "engine_installed"
	EngineRemoved   Action = "engine_removed"
	EngineMemory    Action = "engine_memory_on"
	// The steps on a container (ADR 0019 C4).
	ContainerStarted   Action = "container_started"
	ContainerStopped   Action = "container_stopped"
	ContainerRestarted Action = "container_restarted"
	ContainerFailed    Action = "container_failed"
	// An app set up from a template, and removed again (ADR 0019 A8).
	ContainerDeployed     Action = "container_deployed"
	ContainerRemoved      Action = "container_removed"
	ContainerImageRemoved Action = "container_image_removed"
	// The settings and the log of an app were looked at (ADR 0019 A21).
	ContainerInspected Action = "container_inspected"
	ContainerLogRead   Action = "container_log_read"
	ContainerUpdated   Action = "container_updated"
	// Back to the version before the update, and that version deleted.
	ContainerUpdateUndone    Action = "container_update_undone"
	ContainerPreviousDeleted Action = "container_previous_deleted"
	ContainerDataRemoved     Action = "container_data_removed"
	ContainerPlaceSet        Action = "container_place_set"
	ContainerLimitsSet       Action = "container_limits_set"
	// The sign-ins at registries (ADR 0023 E), without registry or user.
	RegistryAdded   Action = "registry_added"
	RegistryRemoved Action = "registry_removed"
	EngineFailed    Action = "engine_failed"
	// Sign-in and control of Tailscale. tailscale_connected is written when
	// the state first says connected after a sign-in or a connect. Nothing of
	// an address or a name is in a record.
	TailscaleLoginStarted Action = "tailscale_login_started"
	TailscaleConnected    Action = "tailscale_connected"
	TailscaleDisconnected Action = "tailscale_disconnected"
	TailscaleLoggedOut    Action = "tailscale_logged_out"
	// Files (ADR 0017 F-9; F2), target files/<root id>, never a name or a path.
	// A listing and a view are aggregated; a download that was started has an
	// entry of its own, one that was refused is aggregated.
	FilesListed     Action = "files_listed"
	FilesViewed     Action = "files_viewed"
	FilesDownloaded Action = "files_downloaded"
	// The writing side (ADR 0017 A3.8; F3): what was done and how it ended, with
	// the root only. A refusal before the start is recorded by the same action.
	FilesCreated     Action = "files_created"
	FilesRenamed     Action = "files_renamed"
	FilesMoved       Action = "files_moved"
	FilesCopied      Action = "files_copied"
	FilesDeleted     Action = "files_deleted"
	FilesRestored    Action = "files_restored"
	FilesUploaded    Action = "files_uploaded"
	FilesSaved       Action = "files_saved"
	FilesModeChanged Action = "files_mode_changed"
	FilesCancelled   Action = "files_cancelled"
	// Storage (ADR 0018; ST2), target storage: what was done and how it ended,
	// never a name, a model or an id. storage_failed is aggregated.
	StorageMounted       Action = "storage_mounted"
	StorageUnmounted     Action = "storage_unmounted"
	StorageFormatted     Action = "storage_formatted"
	StorageArrayCreated  Action = "storage_array_created"
	StorageArrayExtended Action = "storage_array_extended"
	StorageArrayRemoved  Action = "storage_array_removed"
	StorageToolInstalled Action = "storage_tool_installed"
	StorageFailed        Action = "storage_failed"
	// The updates of the operating system (OSU1).
	OSChecked  Action = "os_checked"
	OSUpdated  Action = "os_updated"
	OSRepaired Action = "os_repaired"
	OSFailed   Action = "os_failed"
	// ADR 0018 A3.
	StorageArrayFormatted    Action = "storage_array_formatted"
	StorageArrayCheckStarted Action = "storage_array_check_started"
	StorageArrayCheckStopped Action = "storage_array_check_stopped"
	// Network shares (ADR 0020).
	ShareAdded     Action = "share_added"
	ShareRemoved   Action = "share_removed"
	ShareMounted   Action = "share_mounted"
	ShareUnmounted Action = "share_unmounted"
	ShareFailed    Action = "share_failed"
	// Publishing apps (ADR 0030 V7, V11; PUB2), target plugin/publish: every
	// operation is audited with its code, a refusal by the same action. Never
	// a name, a password or a one-time code is in a record. publish_failed is
	// aggregated.
	PublishSetUp       Action = "publish_setup"
	PublishAdded       Action = "publish_app_added"
	PublishChanged     Action = "publish_app_changed"
	PublishRemoved     Action = "publish_app_removed"
	PublishSwitchedOff Action = "publish_off"
	PublishSwitchedOn  Action = "publish_on"
	PublishUnlocked    Action = "publish_unlocked"
	PublishUpdated     Action = "publish_updated"
	PublishSecondSet   Action = "publish_second_set"
	PublishFailed      Action = "publish_failed"
	// The user of the hardware (ADR 0021), target account: never a name, a key
	// or its comment. account_user_failed is aggregated.
	AccountUserLinked   Action = "account_user_linked"
	AccountUserCreated  Action = "account_user_created"
	AccountUserUnlinked Action = "account_user_unlinked"
	SSHKeyAdded         Action = "ssh_key_added"
	SSHKeyRemoved       Action = "ssh_key_removed"
	AccountUserFailed   Action = "account_user_failed"
	// SSH access (ADR 0028 W7), target device. ssh_failed is aggregated.
	SSHInstallStarted Action = "ssh_install_started"
	SSHEnabled        Action = "ssh_enabled"
	SSHDisabled       Action = "ssh_disabled"
	SSHPasswordOn     Action = "ssh_password_on"
	SSHPasswordOff    Action = "ssh_password_off"
	SSHFailed         Action = "ssh_failed"
	// Network settings (ADR 0028 W3), target device: never an address.
	// network_failed is aggregated.
	NetworkDNSChanged Action = "network_dns_changed"
	NetworkConfirmed  Action = "network_confirmed"
	NetworkReverted   Action = "network_reverted"
	NetworkFailed     Action = "network_failed"
	// ORB-NET-007 to -009: never a network name or a password.
	NetworkIPv4Changed  Action = "network_ipv4_changed"
	NetworkCableOnlyOn  Action = "network_cable_only_on"
	NetworkCableOnlyOff Action = "network_cable_only_off"
	NetworkWifiAdded    Action = "network_wifi_added"
	NetworkWifiRemoved  Action = "network_wifi_removed"
	// Backup (ADR 0022), target plugins: never a password, a name or a value.
	// backup_failed is aggregated.
	BackupCreated Action = "backup_created"
	BackupFailed  Action = "backup_failed"

	// The journal view (ADR 0027): that it was read, never what was searched or
	// found. Aggregated.
	JournalRead Action = "journal_read"

	// A restore of the settings from a backup file (ADR 0022 A2).
	BackupRestored      Action = "backup_restored"
	BackupRestoreFailed Action = "backup_restore_failed"

	// A board profile list was installed (ADR 0026), target device.
	BoardListInstalled Action = "board_list_installed"
)

// Target is what the action was about. The set is closed.
type Target string

// The targets of G5.1.
const (
	TargetNone     Target = "-"
	TargetSetup    Target = "setup"
	TargetSession  Target = "session"
	TargetPassword Target = "account/password"
	TargetAccount  Target = "account"
	TargetDevice   Target = "device"
	TargetMetrics  Target = "metrics"
	TargetEvents   Target = "events"
	// The fixed targets of the routes that had none (ADR 0012 N7 item 10, ADR
	// 0009 E7 as amended): a refused request is recorded with the target of its
	// route, never with a host name or an address. TargetSettings is for the
	// settings route of TR1c-3.
	TargetUpdate   Target = "update"
	TargetServices Target = "services"
	TargetPower    Target = "power"
	TargetSettings Target = "settings"
	// The setting a settings entry is about (SET1-FIX1). TargetSettings stays
	// for a refusal or request that is not tied to one of them.
	TargetSettingsLAN          Target = "settings/lan"
	TargetSettingsCertificate  Target = "settings/certificate"
	TargetSettingsUpdateNotice Target = "settings/update_notice"
	// TargetSettingsUpdateChannel is the choice of the update channel (D-C175).
	TargetSettingsUpdateChannel Target = "settings/update_channel"
	// TargetSettingsTailnet is the switch of the access through the tailnet
	// (ADR 0012 A6 T-5).
	TargetSettingsTailnet Target = "settings/tailnet"
	// TargetSettingsHostname is the change of the device name (ADR 0012 A7,
	// ONB2). The name itself is never part of an entry.
	TargetSettingsHostname Target = "settings/hostname"
	// TargetSystem is the target of a power action (A7, step G7.5).
	TargetSystem Target = "system"
	// TargetAdmin is the target of the administration mode (ADR 0014 S10).
	TargetAdmin Target = "admin"
	// TargetAbout is the target of GET /api/v1/about (SET1).
	TargetAbout Target = "about"
	// TargetHost is the target of GET /api/v1/host (G8.2).
	TargetHost Target = "host"
	// TargetPlugins is the target of a refused request on the routes of
	// /api/v1/plugins (G8.3); an entry about one plugin has plugin/<id>.
	TargetPlugins Target = "plugins"
	// TargetFiles is the target of a request on the routes of /api/v1/files
	// that names no root; an access to a root has files/<root id> (F2).
	TargetFiles Target = "files"
	// TargetStorage is the target of /api/v1/storage and of its actions (ST2).
	TargetStorage Target = "storage"
	// TargetOS is the target of /api/v1/os and of its actions (OSU1).
	TargetOS Target = "os"
)

// Result is the outcome. The set is closed.
type Result string

// The results of G5.1.
const (
	Success            Result = "success"
	InvalidCredentials Result = "invalid_credentials"
	InvalidSetupToken  Result = "invalid_setup_token"
	RateLimited        Result = "rate_limited"
	WrongPassword      Result = "wrong_password"
	PolicyRejected     Result = "policy_rejected"
	Failed             Result = "error"
	HostRejected       Result = "host_rejected"
	OriginRejected     Result = "origin_rejected"
	CSRFFailed         Result = "csrf_failed"
)

// The results of the update (ADR 0009 amendment A6): the error codes and
// outcomes of the update helper, and Unavailable (the helper could not be
// reached). The helper codes bad_request, not_found and internal are recorded
// as Failed.
const (
	Busy                 Result = "busy"
	SignatureInvalid     Result = "signature_invalid"
	ChecksumMismatch     Result = "checksum_mismatch"
	ManifestInvalid      Result = "manifest_invalid"
	DowngradeRefused     Result = "downgrade_refused"
	AlreadyInstalled     Result = "already_installed"
	RequirementsNotMet   Result = "requirements_not_met"
	HelperTooOld         Result = "helper_too_old"
	InstallerRequired    Result = "installer_required"
	ConfirmationRequired Result = "confirmation_required"
	KeyChanged           Result = "key_changed"
	UnitRejected         Result = "unit_rejected"
	ComponentsDamaged    Result = "components_damaged"
	StageExpired         Result = "stage_expired"
	NoSpace              Result = "no_space"
	CurrentUnhealthy     Result = "current_unhealthy"
	Cooldown             Result = "cooldown"
	IOError              Result = "io_error"
	RolledBack           Result = "rolled_back"
	ComponentsRolledBack Result = "components_rolled_back"
	RollbackFailed       Result = "rollback_failed"
	Aborted              Result = "aborted"
	Unavailable          Result = "unavailable"
)

// The results of a service action (ADR 0009 amendment A7, the part of step
// G7.4): the broker codes of ADR 0011 B2 that a service operation can produce.
// Success, Failed, Busy, RateLimited and Unavailable exist already. The broker
// codes bad_request and internal are recorded as Failed. The power part of A7
// follows below.
const (
	UnitInvalid         Result = "unit_invalid"
	UnitUnknown         Result = "unit_unknown"
	UnitNotCanonical    Result = "unit_not_canonical"
	UnitDenied          Result = "unit_denied"
	UnitMasked          Result = "unit_masked"
	UnitTransient       Result = "unit_transient"
	UnitOneshot         Result = "unit_oneshot"
	UnitTemplate        Result = "unit_template"
	RefusedByUnit       Result = "refused_by_unit"
	OperationNotOffered Result = "operation_not_offered"
	AlreadyInState      Result = "already_in_state"
	JobFailed           Result = "job_failed"
	Timeout             Result = "timeout"
	StateUnexpected     Result = "state_unexpected"
)

// The results of a power action (ADR 0009 amendment A7, the part of step
// G7.5): the broker codes of ADR 0011 B2 that only a power operation produces.
// The other results of a power action exist already: Success (the broker
// answered accepted), WrongPassword and RateLimited (the password check),
// Busy, Unavailable, JobFailed, Timeout and Failed.
const (
	UpdateRunning    Result = "update_running"
	AlreadyRequested Result = "already_requested"
	// The results of the administration mode and of the power rule (ADR 0014
	// S3, S8): a changing action without the mode, a power action in the first
	// 180 s after boot, the ninth grant.
	AdminRequired Result = "admin_required"
	TooEarly      Result = "too_early"
	TooManyGrants Result = "too_many_grants"
	// OpenRateLimited: the broker's window of hash computations was full
	// (TR1-FIX2).
	OpenRateLimited Result = "open_rate_limited"
	// PathRequired: a settings change that needs another way in (LAN off from a
	// LAN session, ADR 0012 N8). Pending: another change is waiting for its
	// confirmation.
	PathRequired Result = "path_required"
	Pending      Result = "change_pending"
	// The refusals of the root side's check of a plugin operation (ADR 0015
	// P4, G8.2), recorded by the plugin routes since G8.3.
	PluginsDisabled      Result = "plugins_disabled"
	PluginUnknown        Result = "plugin_unknown"
	PluginInactive       Result = "plugin_inactive"
	CapabilityNotGranted Result = "capability_not_granted"
	PlatformNotAllowed   Result = "platform_not_allowed"
	// The refusals and ends of an access to files (ADR 0017 F-5, F2).
	FilesRootUnknown       Result = "files_root_unknown"
	FilesRootMissing       Result = "files_root_missing"
	FilesPathInvalid       Result = "files_path_invalid"
	FilesBlocked           Result = "files_blocked"
	FilesNotFound          Result = "files_not_found"
	FilesNotADirectory     Result = "files_not_a_directory"
	FilesNotAFile          Result = "files_not_a_file"
	FilesNotText           Result = "files_not_text"
	FilesTooLarge          Result = "files_too_large"
	FilesDirectoryTooLarge Result = "files_directory_too_large"
	FilesReadFailed        Result = "files_read_failed"
	FilesClientGone        Result = "files_client_gone"
	// The ends of a write (F3).
	FilesWriteNotAllowed Result = "files_write_not_allowed"
	FilesExists          Result = "files_exists"
	FilesIsDirectory     Result = "files_is_directory"
	FilesOwnerDiffers    Result = "files_owner_differs"
	FilesIsMount         Result = "files_is_mount"
	FilesInvalidTarget   Result = "files_invalid_target"
	FilesTooMany         Result = "files_too_many"
	FilesChanged         Result = "files_changed"
	FilesNoSpace         Result = "files_no_space"
	FilesNeedsPermanent  Result = "files_needs_permanent"
	FilesWouldLose       Result = "files_would_lose"
	FilesArchiveBomb     Result = "files_archive_bomb"
	FilesArchiveInvalid  Result = "files_archive_invalid"
	FilesCancelledResult Result = "files_cancelled"
	FilesWriteFailed     Result = "files_write_failed"
	FilesInUse           Result = "files_in_use"
)

// storageResults are the results that only storage has: the broker's codes of
// ADR 0018 ST-4 and those of an installation of one of its programs.
var storageResults = map[Result]bool{"drive_unknown": true, "drive_changed": true, "drive_system": true, "drive_busy": true, "drive_not_empty": true, "drive_too_small": true, "name_invalid": true, "name_taken": true, "filesystem_unsupported": true, "volume_in_use": true, "array_unsupported": true, "array_too_small": true, "storage_failed": true,
	"os_busy": true, "source_unreachable": true, "package_source_unknown": true, "package_install_failed": true, "not_enough_space": true,
	"partial": true, "ended_without_result": true, "result_invalid": true}

// StorageResult maps the code a change of storage ended with to a result.
func StorageResult(code string) Result {
	r := Result(code)
	switch {
	case storageResults[r], r == Success, r == Busy, r == RateLimited, r == Timeout, r == Unavailable, r == AdminRequired, r == AlreadyInState, r == JobFailed:
		return r
	}
	return Failed
}

// shareResults are the results that only network shares have.
var shareResults = map[Result]bool{"share_host_not_allowed": true, "share_unreachable": true, "share_mount_failed": true,
	"share_tool_missing": true, "share_unknown": true}

// ShareResult maps the code a change of a share ended with to a result.
func ShareResult(code string) Result {
	if r := Result(code); shareResults[r] {
		return r
	}
	return StorageResult(code)
}

// accountResults are the results that only the user of the hardware has.
var accountResults = map[Result]bool{"password_required": true, "account_name_invalid": true, "account_name_taken": true, "account_user_unknown": true,
	"account_linked": true, "account_not_linked": true, "account_create_failed": true, "account_home_unsafe": true, "account_key_invalid": true,
	"account_key_weak": true, "account_keys_changed": true, "account_keys_full": true, "account_key_unknown": true, "account_ssh_unsupported": true,
	"account_failed":    true,
	"ssh_not_installed": true, "ssh_config_invalid": true, "ssh_config_overridden": true, "ssh_no_key": true,
	"network_unsupported": true, "network_interface_unknown": true, "network_address_unusable": true, "network_dns_overridden": true, "network_failed": true, "network_change_pending": true, "network_change_expired": true,
	"network_config_foreign": true, "network_dns_needed": true, "network_no_wifi": true, "network_no_cable": true, "network_wifi_exists": true, "network_wifi_full": true, "network_wifi_unknown": true, "network_wifi_active": true}

// AccountResult maps the code an operation on the user ended with to a result.
func AccountResult(code string) Result {
	switch r := Result(code); {
	case accountResults[r], r == WrongPassword, r == OpenRateLimited:
		return r
	}
	return StorageResult(code)
}

// filesResults are the results that only files has.
var filesResults = map[Result]bool{FilesRootUnknown: true, FilesRootMissing: true, FilesPathInvalid: true, FilesBlocked: true,
	FilesNotFound: true, FilesNotADirectory: true, FilesNotAFile: true, FilesNotText: true, FilesTooLarge: true,
	FilesDirectoryTooLarge: true, FilesReadFailed: true, FilesClientGone: true,
	FilesArchiveBomb: true, FilesArchiveInvalid: true,
	FilesWriteNotAllowed: true, FilesExists: true, FilesIsDirectory: true, FilesOwnerDiffers: true, FilesIsMount: true,
	FilesInvalidTarget: true, FilesTooMany: true, FilesChanged: true, FilesNoSpace: true, FilesNeedsPermanent: true, FilesWouldLose: true,
	FilesCancelledResult: true, FilesWriteFailed: true, FilesInUse: true}

// FilesResult maps the code an access to files ended with to a result.
func FilesResult(code string) Result {
	r := Result(code)
	switch {
	case filesResults[r], r == Success, r == Busy, r == RateLimited, r == Timeout, r == Unavailable:
		return r
	}
	return Failed
}

// FilesRoots are the ids of the roots of ADR 0017 F-1. internal/files has a
// test that keeps its table equal to this list.
var FilesRoots = []string{"home", "media", "mnt", "srv"}

// FilesTarget is files/<root id>, or files for a root that is not in the table:
// what a request named is never recorded.
func FilesTarget(root string) Target {
	if !slices.Contains(FilesRoots, root) {
		return TargetFiles
	}
	return Target(filesPrefix + root)
}

const filesPrefix = "files/"

// PluginResult maps the code a plugin operation ended with (a broker code of
// G8.2, or the service's own unavailable) to a result. bad_request, internal
// and anything else become Failed.
func PluginResult(code string) Result {
	r := Result(code)
	switch r {
	case Success, AlreadyInState, PluginsDisabled, PluginUnknown, PluginInactive, CapabilityNotGranted, PlatformNotAllowed,
		AdminRequired, RateLimited, JobFailed, Timeout, StateUnexpected, Unavailable:
		return r
	}
	return Failed
}

// PackageResult maps the code a package operation was refused or ended with
// (G9.2) to a result: os_busy is busy, not_enough_space is no_space, what the
// plugin operations know keeps its word, anything else is failed.
func PackageResult(code string) Result {
	switch code {
	case "os_busy":
		return Busy
	case "not_enough_space":
		return NoSpace
	}
	return PluginResult(code)
}

// PowerResult maps the code a power request ended with (a broker code of ADR
// 0011 B2 for a power operation, or the service's own busy, unavailable and
// update_running) to a result of A7. accepted is Success; the broker codes
// bad_request and internal, and anything else, become Failed. The password
// results come from the account error path, not from here.
func PowerResult(code string) Result {
	if code == "accepted" {
		return Success
	}
	r := Result(code)
	switch r {
	case Busy, Unavailable, UpdateRunning, AlreadyRequested, JobFailed, Timeout, AdminRequired, TooEarly:
		return r
	}
	return Failed
}

// ServiceResult maps the code a service action ended with (a broker code of
// ADR 0011 B2, or the service's own busy and unavailable) to a result of A7.
// The broker codes bad_request and internal, and anything else, become Failed.
func ServiceResult(code string) Result {
	r := Result(code)
	switch r {
	case Success, Busy, RateLimited, Unavailable, UnitInvalid, UnitUnknown, UnitNotCanonical, UnitDenied,
		UnitMasked, UnitTransient, UnitOneshot, UnitTemplate, RefusedByUnit, OperationNotOffered,
		AlreadyInState, JobFailed, Timeout, StateUnexpected, AdminRequired:
		return r
	}
	return Failed
}

// ServiceTarget is the target of a service action, service/<unit> (A7). A unit
// that does not pass rule 1 of ADR 0011 B3 makes the event invalid, so it is
// dropped and counted like any value outside the sets.
func ServiceTarget(unit string) Target { return Target(servicePrefix + unit) }

const servicePrefix = "service/"

// PluginTarget is the target of a plugin action, plugin/<id> (ADR 0015 A4).
// The id has the form of the manifest (P3); another one makes the event
// invalid.
func PluginTarget(id string) Target { return Target(pluginPrefix + id) }

// HostTarget is the target of host_use_confirmed, host/<kind>/<ref>: a kind of
// the host inventory and a ref of a compiled-in table, never a host name, a
// user name or an address.
func HostTarget(kind, ref string) Target { return Target(hostPrefix + kind + "/" + ref) }

const (
	pluginPrefix = "plugin/"
	hostPrefix   = "host/"
)

// HostKinds are the kinds of host objects (ADR 0015 P10 H1; the fact kinds of
// internal/host and the diagnostic object of the ledger). internal/host has a
// test that keeps its kinds in this list.
var HostKinds = []string{"unit", "package", "interface", "kernel_feature", "network_backend", "resolver",
	"listener", "route", "firewall_backend", "container_engine", "manager", "diagnostic"}

// UpdateResult maps an error code or outcome of the update (the helper's, or
// "unavailable") to a result of A6. Success stays Success; the helper codes
// bad_request, not_found and internal, and anything unknown, become Failed.
func UpdateResult(code string) Result {
	r := Result(code)
	switch r {
	case Success, Busy, SignatureInvalid, ChecksumMismatch, ManifestInvalid, DowngradeRefused, AlreadyInstalled,
		RequirementsNotMet, HelperTooOld, InstallerRequired, ConfirmationRequired, KeyChanged, UnitRejected,
		ComponentsDamaged, StageExpired, NoSpace, CurrentUnhealthy, Cooldown, IOError, RolledBack,
		ComponentsRolledBack, RollbackFailed, Aborted, Unavailable, RateLimited, WrongPassword, AdminRequired:
		return r
	}
	return Failed
}

// UpdateTarget is the target of an update entry, update/<version> (A6). A
// version that does not match the pattern makes the event invalid, so it is
// dropped and counted like any value outside the sets.
func UpdateTarget(version string) Target { return Target("update/" + version) }

var (
	actions = map[Action]bool{SetupCompleted: true, LoginSucceeded: true, LoginFailed: true, Logout: true,
		PasswordChanged: true, PasswordChangeFailed: true, MFAEnabled: true, MFADisabled: true, MFARecoveryCodesReplaced: true, MFARecoveryCodeUsed: true, MFAFailed: true, MFABrowserTrusted: true, MFABrowserUntrusted: true, ProfileChanged: true, SessionEnded: true, RequestRejected: true,
		UpdateStarted: true, UpdateFinished: true,
		ServiceStart: true, ServiceStop: true, ServiceRestart: true,
		SystemReboot: true, SystemPoweroff: true, AdminOpened: true, AdminClosed: true, AdminFailed: true,
		SettingChanged: true, SettingConfirmed: true, SettingRolledBack: true,
		PluginInstalled: true, PluginApproved: true, PluginRevoked: true, PluginActivated: true,
		PluginDeactivated: true, PluginRemoved: true, PluginDataDeleted: true, PluginFailed: true,
		HostUseConfirmed: true, TailscaleInstalled: true, TailscaleRemoved: true, TailscaleFailed: true,
		EngineInstalled: true, EngineRemoved: true, EngineMemory: true, EngineFailed: true,
		ContainerStarted: true, ContainerStopped: true, ContainerRestarted: true, ContainerFailed: true, ContainerDeployed: true, ContainerRemoved: true, ContainerImageRemoved: true, ContainerInspected: true, ContainerLogRead: true, ContainerUpdated: true, ContainerUpdateUndone: true, ContainerPreviousDeleted: true, ContainerDataRemoved: true, ContainerPlaceSet: true, ContainerLimitsSet: true, RegistryAdded: true, RegistryRemoved: true,
		TailscaleLoginStarted: true, TailscaleConnected: true, TailscaleDisconnected: true, TailscaleLoggedOut: true,
		FilesListed: true, FilesViewed: true, FilesDownloaded: true,
		FilesCreated: true, FilesRenamed: true, FilesMoved: true, FilesCopied: true, FilesDeleted: true, FilesRestored: true, FilesUploaded: true, FilesSaved: true, FilesModeChanged: true, FilesCancelled: true,
		StorageMounted: true, StorageUnmounted: true, StorageFormatted: true, StorageArrayCreated: true, StorageArrayExtended: true,
		StorageArrayRemoved: true, StorageToolInstalled: true, StorageFailed: true,
		OSChecked: true, OSUpdated: true, OSRepaired: true, OSFailed: true,
		StorageArrayFormatted: true, StorageArrayCheckStarted: true, StorageArrayCheckStopped: true,
		ShareAdded: true, ShareRemoved: true, ShareMounted: true, ShareUnmounted: true, ShareFailed: true,
		AccountUserLinked: true, AccountUserCreated: true, AccountUserUnlinked: true, SSHKeyAdded: true, SSHKeyRemoved: true, AccountUserFailed: true,
		SSHInstallStarted: true, SSHEnabled: true, SSHDisabled: true, SSHPasswordOn: true, SSHPasswordOff: true, SSHFailed: true,
		NetworkDNSChanged: true, NetworkConfirmed: true, NetworkReverted: true, NetworkFailed: true,
		NetworkIPv4Changed: true, NetworkCableOnlyOn: true, NetworkCableOnlyOff: true, NetworkWifiAdded: true, NetworkWifiRemoved: true,
		BackupCreated: true, BackupFailed: true,
		BackupRestored: true, BackupRestoreFailed: true, BoardListInstalled: true, JournalRead: true,
		PublishSetUp: true, PublishAdded: true, PublishChanged: true, PublishRemoved: true, PublishSwitchedOff: true,
		PublishSwitchedOn: true, PublishUnlocked: true, PublishUpdated: true, PublishSecondSet: true, PublishFailed: true}
	aggregated = map[Action]bool{LoginFailed: true, MFAFailed: true, RequestRejected: true, AdminFailed: true, PluginFailed: true, TailscaleFailed: true, EngineFailed: true, ContainerFailed: true, FilesListed: true, FilesViewed: true, StorageFailed: true, OSFailed: true, ShareFailed: true, AccountUserFailed: true, SSHFailed: true, NetworkFailed: true, BackupFailed: true, BackupRestoreFailed: true, JournalRead: true, PublishFailed: true}
	targets    = map[Target]bool{TargetNone: true, TargetSetup: true, TargetSession: true, TargetPassword: true, TargetAccount: true,
		TargetDevice: true, TargetMetrics: true, TargetEvents: true, TargetSystem: true, TargetAdmin: true,
		TargetUpdate: true, TargetServices: true, TargetPower: true, TargetSettings: true, TargetAbout: true, TargetHost: true, TargetPlugins: true, TargetFiles: true, TargetStorage: true, TargetOS: true,
		TargetSettingsLAN: true, TargetSettingsCertificate: true, TargetSettingsUpdateNotice: true, TargetSettingsTailnet: true, TargetSettingsHostname: true,
		TargetSettingsUpdateChannel: true}
	results = map[Result]bool{Success: true, InvalidCredentials: true, InvalidSetupToken: true, RateLimited: true,
		WrongPassword: true, PolicyRejected: true, Failed: true, HostRejected: true, OriginRejected: true, CSRFFailed: true,
		Busy: true, SignatureInvalid: true, ChecksumMismatch: true, ManifestInvalid: true, DowngradeRefused: true,
		AlreadyInstalled: true, RequirementsNotMet: true, HelperTooOld: true, InstallerRequired: true,
		ConfirmationRequired: true, KeyChanged: true, UnitRejected: true, ComponentsDamaged: true, StageExpired: true,
		NoSpace: true, CurrentUnhealthy: true, Cooldown: true, IOError: true, RolledBack: true,
		ComponentsRolledBack: true, RollbackFailed: true, Aborted: true, Unavailable: true,
		UnitInvalid: true, UnitUnknown: true, UnitNotCanonical: true, UnitDenied: true, UnitMasked: true,
		UnitTransient: true, UnitOneshot: true, UnitTemplate: true, RefusedByUnit: true, OperationNotOffered: true,
		AlreadyInState: true, JobFailed: true, Timeout: true, StateUnexpected: true,
		UpdateRunning: true, AlreadyRequested: true, AdminRequired: true, TooEarly: true, TooManyGrants: true, OpenRateLimited: true,
		PathRequired: true, Pending: true,
		PluginsDisabled: true, PluginUnknown: true, PluginInactive: true, CapabilityNotGranted: true, PlatformNotAllowed: true}
	// A user is the account name (the rule of auth.ValidateUsername) or "-".
	// An update target is update/<version>, the version regex of ADR 0010 U2 and
	// at most 64 characters (A6).
	updateTargetPattern = regexp.MustCompile(`^update/(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$`)
	userPattern         = regexp.MustCompile(`^(-|[a-z0-9._-]{1,32})$`)
	// A correlation ID is the server's own 64-bit value in hex.
	correlationPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)
	// A plugin id (ADR 0015 P3) and a ref of a compiled-in table (P4, P10).
	pluginIDPattern = regexp.MustCompile(`^[a-z][a-z0-9]{1,23}$`)
	hostRefPattern  = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
)

// NoUser is the user of an entry that has no authenticated account behind it.
// A failed login never records the name that was typed: people type their
// password into the user name field.
const NoUser = "-"

// Event is one thing to audit. Every field is checked against its closed set
// or pattern; an event that does not pass is dropped and counted.
type Event struct {
	User          string
	Action        Action
	Target        Target
	Result        Result
	CorrelationID string
	// Plugin is the plugin a change was made for (an id of ADR 0015 P3), or
	// "" for the core's own (E7, A11; set since G8.3).
	Plugin string
}

// entry is the JSON line. Count is 1 for a single event and the number of
// events for an aggregated one.
type entry struct {
	Time          string `json:"time"`
	User          string `json:"user"`
	Plugin        string `json:"plugin"`
	Action        Action `json:"action"`
	Target        Target `json:"target"`
	Result        Result `json:"result"`
	CorrelationID string `json:"correlation_id"`
	Count         int    `json:"count"`
}

// ErrInvalidEvent means an event field is outside its set.
var ErrInvalidEvent = errors.New("audit event outside the allowed values")

// validUpdateTarget checks the pattern of A6: update/<version>, the version at
// most 64 characters and without "..".
func validUpdateTarget(t Target) bool {
	s := string(t)
	return len(s) <= len("update/")+64 && !strings.Contains(s, "..") && updateTargetPattern.MatchString(s)
}

// validServiceTarget checks the pattern of A7: service/<unit>, where the unit
// passes rule 1 of ADR 0011 B3 and so has at most 255 bytes after the prefix.
func validServiceTarget(t Target) bool {
	unit, ok := strings.CutPrefix(string(t), servicePrefix)
	return ok && unitname.Valid(unit)
}

// validPluginTarget checks plugin/<id>.
func validPluginTarget(t Target) bool {
	id, ok := strings.CutPrefix(string(t), pluginPrefix)
	return ok && pluginIDPattern.MatchString(id)
}

// validHostTarget checks host/<kind>/<ref>.
func validHostTarget(t Target) bool {
	rest, ok := strings.CutPrefix(string(t), hostPrefix)
	if !ok {
		return false
	}
	kind, ref, ok := strings.Cut(rest, "/")
	return ok && slices.Contains(HostKinds, kind) && hostRefPattern.MatchString(ref)
}

// validTarget: a fixed target or one of the patterns. A plugin action takes a
// plugin target only, host_use_confirmed a host target only, and no other
// action takes either.
func (e Event) validTarget() bool {
	switch {
	case e.Action == HostUseConfirmed:
		return validHostTarget(e.Target)
	case pluginActions[e.Action]:
		return validPluginTarget(e.Target)
	case filesActions[e.Action]:
		root, ok := strings.CutPrefix(string(e.Target), filesPrefix)
		return e.Target == TargetFiles || ok && slices.Contains(FilesRoots, root)
	}
	return targets[e.Target] || validUpdateTarget(e.Target) || validServiceTarget(e.Target)
}

var pluginActions = map[Action]bool{PluginInstalled: true, PluginApproved: true, PluginRevoked: true,
	PluginActivated: true, PluginDeactivated: true, PluginRemoved: true, PluginDataDeleted: true, PluginFailed: true,
	TailscaleInstalled: true, TailscaleRemoved: true, TailscaleFailed: true,
	EngineInstalled: true, EngineRemoved: true, EngineMemory: true, EngineFailed: true,
	ContainerStarted: true, ContainerStopped: true, ContainerRestarted: true, ContainerFailed: true, ContainerDeployed: true, ContainerRemoved: true, ContainerImageRemoved: true, ContainerInspected: true, ContainerLogRead: true, ContainerUpdated: true, ContainerUpdateUndone: true, ContainerPreviousDeleted: true, ContainerDataRemoved: true, ContainerPlaceSet: true, ContainerLimitsSet: true, RegistryAdded: true, RegistryRemoved: true,
	TailscaleLoginStarted: true, TailscaleConnected: true, TailscaleDisconnected: true, TailscaleLoggedOut: true,
	PublishSetUp: true, PublishAdded: true, PublishChanged: true, PublishRemoved: true, PublishSwitchedOff: true,
	PublishSwitchedOn: true, PublishUnlocked: true, PublishUpdated: true, PublishSecondSet: true, PublishFailed: true}

var filesActions = map[Action]bool{FilesListed: true, FilesViewed: true, FilesDownloaded: true, FilesCreated: true, FilesRenamed: true,
	FilesMoved: true, FilesCopied: true, FilesDeleted: true, FilesRestored: true, FilesUploaded: true, FilesSaved: true, FilesModeChanged: true, FilesCancelled: true}

// aggregated says whether the event is counted per minute. A download is
// counted only when it was refused: its end keeps an entry of its own.
func (e Event) aggregated() bool {
	if e.Action == FilesDownloaded {
		return e.Result != Success && e.Result != FilesReadFailed && e.Result != FilesClientGone
	}
	return aggregated[e.Action]
}

func (e Event) validate() error {
	if !actions[e.Action] || !e.validTarget() || !results[e.Result] && !filesResults[e.Result] && !storageResults[e.Result] ||
		!userPattern.MatchString(e.User) || !correlationPattern.MatchString(e.CorrelationID) ||
		(e.Plugin != "" && !pluginIDPattern.MatchString(e.Plugin)) {
		return ErrInvalidEvent
	}
	return nil
}

type aggKey struct {
	action Action
	target Target
	result Result
}

type aggregate struct {
	first entry
	count int
	timer clock.Timer // the second ring: the window of this kind
}

// kindState is what the second ring remembers of a kind between its windows:
// how many windows in a row had events, how long the next window is, and when
// the last one closed.
type kindState struct {
	runs     int
	window   time.Duration
	closedAt time.Time
}

// auditFile is what write needs of the open audit file. *os.File is one; the
// tests replace openFile to record the order of write, sync and close and to
// make a sync fail.
type auditFile interface {
	io.Writer
	Sync() error
	Close() error
}

func openAuditFile(path string) (auditFile, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, securefile.FileMode)
}

// errSync marks a failed fsync, so that the journal says which step failed.
var errSync = errors.New("audit: sync failed")

// Log is the audit file writer.
type Log struct {
	dir      string
	clock    clock.Clock
	warn     func(msg string)
	openFile func(path string) (auditFile, error)

	base    string // file name of this ring
	maxSize int64
	files   int
	grow    bool // windows per kind that grow (the second ring)
	rej     *Log // the second ring; nil in the second ring itself
	kinds   map[aggKey]*kindState

	mu         sync.Mutex
	buf        bytes.Buffer
	flushTimer clock.Timer
	aggs       map[aggKey]*aggregate
	aggOrder   []aggKey
	aggTimer   clock.Timer
	closed     bool
	failures   int
	dropped    int

	writeMu sync.Mutex // serialises file I/O; never held together with mu
}

// Open prepares the audit directory (0700) and checks the existing files
// (0600, owned by the service user). warn receives plain messages for the
// journal; it is never given entry data.
func Open(stateDir string, c clock.Clock, warn func(msg string)) (*Log, error) {
	dir := filepath.Join(stateDir, DirName)
	if err := securefile.EnsureDir(dir); err != nil {
		return nil, err
	}
	if c == nil {
		c = clock.System()
	}
	if warn == nil {
		warn = func(string) {}
	}
	newRing := func(base string, maxSize int64, files int, grow bool) (*Log, error) {
		l := &Log{dir: dir, clock: c, warn: warn, openFile: openAuditFile, aggs: map[aggKey]*aggregate{},
			base: base, maxSize: maxSize, files: files, grow: grow, kinds: map[aggKey]*kindState{}}
		for i := 0; i < files; i++ {
			if _, err := securefile.CheckFile(l.file(i)); err != nil {
				return nil, err
			}
		}
		return l, nil
	}
	l, err := newRing(FileName, MaxFileSize, Files, false)
	if err != nil {
		return nil, err
	}
	if l.rej, err = newRing(RejectedFileName, RejectedMaxFileSize, RejectedFiles, true); err != nil {
		return nil, err
	}
	return l, nil
}

// file is audit.jsonl for 0 and audit.jsonl.<i> for the rotated files.
func (l *Log) file(i int) string {
	if i == 0 {
		return filepath.Join(l.dir, l.base)
	}
	return filepath.Join(l.dir, l.base+"."+strconv.Itoa(i))
}

// Record adds an event. It only appends to memory and never waits for disk.
func (l *Log) Record(e Event) { l.record(e) }

// record adds an event to memory and reports whether it was taken.
func (l *Log) record(e Event) bool {
	if l.rej != nil && rejectedActions[e.Action] {
		return l.rej.record(e)
	}
	if e.validate() != nil {
		l.mu.Lock()
		l.dropped++
		l.mu.Unlock()
		l.warn("audit: an event with invalid fields was dropped")
		return false
	}
	now := l.clock.Now().UTC()
	en := entry{Time: now.Format(time.RFC3339), User: e.User, Plugin: e.Plugin, Action: e.Action, Target: e.Target,
		Result: e.Result, CorrelationID: e.CorrelationID, Count: 1}

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false
	}
	if e.aggregated() {
		l.aggregateLocked(en)
		return true
	}
	return l.appendLocked(en)
}

// RecordDurable adds an event, writes the buffer to the file and fsyncs the
// file before it returns (ADR 0011 B5, ADR 0009 A7): the entry of an accepted
// reboot or shutdown must be on the disk before the stop of the service, which
// follows within seconds. It waits for the disk. It reports whether the entry
// was taken, written and synced; a failed write or sync is counted in Stats
// (Failures) and reported to the journal without data, like any failed write.
// An aggregated action is refused (it would not be written now).
func (l *Log) RecordDurable(e Event) bool {
	if e.aggregated() {
		l.mu.Lock()
		l.dropped++
		l.mu.Unlock()
		l.warn("audit: an event with invalid fields was dropped")
		return false
	}
	if !l.record(e) {
		return false
	}
	return l.flush(true)
}

// aggregateLocked folds an event into the open window of its kind. The first
// event of a window opens it; the window is written as one entry with a count
// when it closes, AggregateWindow later. So each kind gets at most one entry
// per minute, however many attempts there are.
func (l *Log) aggregateLocked(en entry) {
	k := aggKey{en.Action, en.Target, en.Result}
	if a, ok := l.aggs[k]; ok {
		a.count++
		return
	}
	a := &aggregate{first: en, count: 1}
	l.aggs[k] = a
	l.aggOrder = append(l.aggOrder, k)
	if l.grow {
		now := l.clock.Now()
		st := l.kinds[k]
		if st == nil {
			st = &kindState{window: AggregateWindow}
			l.kinds[k] = st
		} else if now.Sub(st.closedAt) > st.window {
			*st = kindState{window: AggregateWindow} // a quiet window passed: start again
		}
		a.timer = l.clock.AfterFunc(st.window, func() { l.closeKind(k, a) })
		return
	}
	if l.aggTimer == nil {
		l.aggTimer = l.clock.AfterFunc(AggregateWindow, l.closeWindow)
	}
}

// closeKind ends the window of one kind in the second ring. After
// WindowsBeforeGrowth windows in a row the next ones are GrownWindow long.
func (l *Log) closeKind(k aggKey, a *aggregate) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.aggs[k] != a {
		return // already written by Close
	}
	a.first.Count = a.count
	l.appendLocked(a.first)
	delete(l.aggs, k)
	for i, o := range l.aggOrder {
		if o == k {
			l.aggOrder = append(l.aggOrder[:i], l.aggOrder[i+1:]...)
			break
		}
	}
	st := l.kinds[k]
	st.runs++
	if st.runs >= WindowsBeforeGrowth {
		st.window = GrownWindow
	}
	st.closedAt = l.clock.Now()
}

func (l *Log) closeWindow() {
	l.mu.Lock()
	l.aggTimer = nil
	l.emitAggregatesLocked()
	l.mu.Unlock()
}

func (l *Log) emitAggregatesLocked() {
	for _, k := range l.aggOrder {
		a := l.aggs[k]
		if a.timer != nil {
			a.timer.Stop()
		}
		a.first.Count = a.count
		l.appendLocked(a.first)
	}
	l.aggs = map[aggKey]*aggregate{}
	l.aggOrder = nil
}

func (l *Log) appendLocked(en entry) bool {
	line, err := json.Marshal(en)
	if err != nil {
		l.dropped++
		return false
	}
	if l.buf.Len()+len(line)+1 > maxBuffered {
		// Only reachable when the disk has failed for a long time; memory stays bounded.
		l.dropped++
		return false
	}
	l.buf.Write(line)
	l.buf.WriteByte('\n')
	if l.flushTimer == nil && !l.closed {
		l.flushTimer = l.clock.AfterFunc(FlushDelay, func() { l.Flush() })
	}
	return true
}

// Flush writes the buffer to the file, rotating first when the file would
// pass MaxFileSize. Aggregation windows that are still open stay open.
func (l *Log) Flush() {
	l.flush(false)
	if l.rej != nil {
		l.rej.flush(false)
	}
}

// flush is Flush; with sync it also fsyncs audit.jsonl after the write, even
// when the buffer is empty (a concurrent flush may have taken the entry; the
// sync then makes that write durable). It reports whether everything worked.
func (l *Log) flush(sync bool) bool {
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	l.mu.Lock()
	if l.flushTimer != nil {
		l.flushTimer.Stop()
		l.flushTimer = nil
	}
	data := bytes.Clone(l.buf.Bytes())
	l.buf.Reset()
	l.mu.Unlock()
	if len(data) == 0 && !sync {
		return true
	}
	if err := l.write(data, sync); err != nil {
		l.mu.Lock()
		l.failures++
		n := l.failures
		l.mu.Unlock()
		step := "writing"
		if errors.Is(err, errSync) {
			step = "syncing"
		}
		l.warn(fmt.Sprintf("audit: %s the audit file failed (%d failed writes since start)", step, n))
		return false
	}
	return true
}

// write appends whole lines, rotating before a line that would not fit. With
// sync, the last file written (audit.jsonl) is fsynced before it is closed.
func (l *Log) write(data []byte, sync bool) error {
	size, err := fileSize(l.file(0))
	if err != nil {
		return err
	}
	var f auditFile
	defer func() {
		if f != nil {
			_ = f.Close()
		}
	}()
	for len(data) > 0 {
		n := bytes.IndexByte(data, '\n') + 1
		line := data[:n]
		data = data[n:]
		if size > 0 && size+int64(len(line)) > l.maxSize {
			if f != nil {
				if err := f.Close(); err != nil {
					return err
				}
				f = nil
			}
			if err := l.rotate(); err != nil {
				return err
			}
			size = 0
		}
		if f == nil {
			if f, err = l.openFile(l.file(0)); err != nil {
				return err
			}
		}
		if _, err := f.Write(line); err != nil {
			return err
		}
		size += int64(len(line))
	}
	if f == nil && sync {
		if f, err = l.openFile(l.file(0)); err != nil {
			return err
		}
	}
	if f == nil {
		return nil
	}
	if sync {
		if err := f.Sync(); err != nil {
			return errors.Join(errSync, err)
		}
	}
	err = f.Close()
	f = nil
	return err
}

// rotate shifts audit.jsonl to .1, .1 to .2 and .2 to .3; the old .3 is gone.
func (l *Log) rotate() error {
	for i := l.files - 1; i > 0; i-- {
		if err := os.Rename(l.file(i-1), l.file(i)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return securefile.SyncDir(l.dir)
}

func fileSize(path string) (int64, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// Close ends the open aggregation windows, writes everything and stops all
// timers. Events recorded afterwards are ignored.
func (l *Log) Close() {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	if l.aggTimer != nil {
		l.aggTimer.Stop()
		l.aggTimer = nil
	}
	l.emitAggregatesLocked()
	l.closed = true
	l.mu.Unlock()
	l.Flush()
	if l.rej != nil {
		l.rej.Close()
	}
}

// Stats are the counters of dropped events and failed writes.
type Stats struct{ Failures, Dropped int }

// Stats returns the counters.
func (l *Log) Stats() Stats {
	l.mu.Lock()
	st := Stats{Failures: l.failures, Dropped: l.dropped}
	l.mu.Unlock()
	if l.rej != nil {
		r := l.rej.Stats()
		st.Failures += r.Failures
		st.Dropped += r.Dropped
	}
	return st
}
