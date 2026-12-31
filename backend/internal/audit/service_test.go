package audit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func keys[K ~string, V any](m map[K]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, string(k))
	}
	slices.Sort(out)
	return out
}

func sorted(s ...string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

// The closed sets, written out in full: adding or removing a value without
// changing this test (and ADR 0009) fails here. A7 adds the three service
// actions and the service results (G7.4) and, on purpose in G7.5, the two
// power actions, the target system and the results update_running and
// already_requested. Nothing else is new.
func TestClosedSetsAfterA7(t *testing.T) {
	wantActions := sorted("setup_completed", "login_succeeded", "login_failed", "logout", "password_changed",
		"password_change_failed", "request_rejected", "update_started", "update_finished",
		"service_start", "service_stop", "service_restart",
		// A7, power part
		"system_reboot", "system_poweroff",
		// ADR 0014 S10, TR1b-1
		"admin_opened", "admin_closed", "admin_failed",
		// ADR 0012 N8, TR1c-3
		"setting_changed", "setting_confirmed", "setting_rolled_back",
		// ADR 0015 A4, G8.2: the vocabulary of the plugin system, no caller yet
		"plugin_installed", "plugin_approved", "plugin_revoked", "plugin_activated", "plugin_deactivated",
		"plugin_removed", "plugin_data_deleted", "plugin_failed", "host_use_confirmed",
		// ADR 0009 A13, G9.2: the package of Tailscale
		"tailscale_installed", "tailscale_removed", "tailscale_failed",
		"tailscale_login_started", "tailscale_connected", "tailscale_disconnected", "tailscale_logged_out",
		// ADR 0019 A1, G10.1: the package of a container engine
		"engine_installed", "engine_memory_on", "engine_removed", "engine_failed",
		// ADR 0009 A16, G10.2: the steps on a container
		"container_started", "container_stopped", "container_restarted", "container_failed", "container_deployed", "container_removed", "container_image_removed", "container_inspected", "container_log_read", "container_updated", "container_update_undone", "container_previous_deleted", "container_data_removed", "container_place_set", "container_limits_set", "registry_added", "registry_removed",
		// ADR 0017 F-9, F2
		"files_listed", "files_viewed", "files_downloaded",
		// ADR 0017 A3.8, F3
		"files_created", "files_renamed", "files_moved", "files_copied", "files_deleted", "files_restored", "files_uploaded", "files_saved", "files_mode_changed", "files_cancelled",
		// ADR 0018, ST2
		"os_checked", "os_updated", "os_repaired", "os_failed", "storage_mounted", "storage_unmounted", "storage_formatted", "storage_array_created", "storage_array_extended", "storage_array_removed",
		"storage_tool_installed", "storage_failed", "storage_array_formatted", "storage_array_check_started", "storage_array_check_stopped",
		"share_added", "share_removed", "share_mounted", "share_unmounted", "share_failed",
		// ADR 0021, ACC1
		"account_user_linked", "account_user_created", "account_user_unlinked", "ssh_key_added", "ssh_key_removed", "account_user_failed",
		// ADR 0028 W7, SSH1
		"ssh_install_started", "ssh_enabled", "ssh_disabled", "ssh_password_on", "ssh_password_off", "ssh_failed",
		// ADR 0028 W3, NET2
		"network_dns_changed", "network_confirmed", "network_reverted", "network_failed",
		"network_ipv4_changed", "network_cable_only_on", "network_cable_only_off", "network_wifi_added", "network_wifi_removed",
		// the account page
		"profile_changed", "session_ended",
		// ADR 0022, backup
		"backup_created", "backup_failed", "backup_restored", "backup_restore_failed", "board_list_installed",
		// ADR 0024, the second factor
		"mfa_enabled", "mfa_disabled", "mfa_recovery_codes_replaced", "mfa_recovery_code_used", "mfa_failed",
		"mfa_browser_trusted", "mfa_browser_untrusted",
		// ADR 0027, the journal view
		"journal_read",
		// ADR 0030 V7, V11, PUB2: publishing apps
		"publish_setup", "publish_app_added", "publish_app_changed", "publish_app_removed", "publish_off",
		"publish_on", "publish_unlocked", "publish_updated", "publish_second_set", "publish_failed")
	if got := keys(actions); !slices.Equal(got, wantActions) {
		t.Errorf("actions %v\nwant %v", got, wantActions)
	}
	if got := keys(aggregated); !slices.Equal(got, sorted("login_failed", "request_rejected", "admin_failed", "plugin_failed", "tailscale_failed", "engine_failed", "container_failed", "files_listed", "files_viewed", "storage_failed", "share_failed", "account_user_failed", "backup_failed", "backup_restore_failed", "mfa_failed", "os_failed", "journal_read", "ssh_failed", "network_failed", "publish_failed")) {
		t.Errorf("aggregated %v", got)
	}
	wantTargets := sorted("-", "setup", "session", "account/password", "account", "device", "metrics", "events", "system", "admin",
		"update", "services", "power", "settings", // ADR 0012 N7 item 10, TR1c-2
		"about",                                                          // SET1
		"host",                                                           // G8.2
		"plugins",                                                        // G8.3
		"settings/lan", "settings/certificate", "settings/update_notice", // SET1-FIX1
		"settings/update_channel", // D-C175
		"files",                   // F2
		"storage",                 // ST2
		"os",                      // OSU1
		"settings/tailnet",        // G9.4, ADR 0012 A6 T-5
		"settings/hostname")       // ONB2, ADR 0012 A7
	if got := keys(targets); !slices.Equal(got, wantTargets) {
		t.Errorf("targets %v\nwant %v", got, wantTargets)
	}
	wantResults := sorted("success", "invalid_credentials", "invalid_setup_token", "rate_limited", "wrong_password",
		"policy_rejected", "error", "host_rejected", "origin_rejected", "csrf_failed",
		// A6
		"busy", "signature_invalid", "checksum_mismatch", "manifest_invalid", "downgrade_refused", "already_installed",
		"requirements_not_met", "helper_too_old", "installer_required", "confirmation_required", "key_changed",
		"unit_rejected", "components_damaged", "stage_expired", "no_space", "current_unhealthy", "cooldown", "io_error",
		"rolled_back", "components_rolled_back", "rollback_failed", "aborted", "unavailable",
		// A7, service part
		"unit_invalid", "unit_unknown", "unit_not_canonical", "unit_denied", "unit_masked", "unit_transient",
		"unit_oneshot", "unit_template", "refused_by_unit", "operation_not_offered", "already_in_state",
		"job_failed", "timeout", "state_unexpected",
		// A7, power part
		"update_running", "already_requested",
		// ADR 0014 S3, S8, TR1b-1
		"admin_required", "too_early", "too_many_grants",
		// TR1-FIX2
		"open_rate_limited",
		// ADR 0012 N8, TR1c-3
		"path_required", "change_pending",
		// ADR 0015 P4, G8.3: the refusals of the root side's check
		"plugins_disabled", "plugin_unknown", "plugin_inactive", "capability_not_granted", "platform_not_allowed")
	if got := keys(results); !slices.Equal(got, wantResults) {
		t.Errorf("results %v\nwant %v", got, wantResults)
	}
	// accepted is recorded as success; it is not a result of its own.
	if results["accepted"] {
		t.Error("accepted is a result")
	}
}

// Every code a service action can end with maps as A7 says: the broker codes
// of B2 that are results, and the service's own busy and unavailable, map to
// themselves; bad_request and internal become error; the power-only codes and
// anything unknown become error too.
func TestServiceResultMapping(t *testing.T) {
	same := []string{"success", "busy", "rate_limited", "unavailable", "unit_invalid", "unit_unknown",
		"unit_not_canonical", "unit_denied", "unit_masked", "unit_transient", "unit_oneshot", "unit_template",
		"refused_by_unit", "operation_not_offered", "already_in_state", "job_failed", "timeout", "state_unexpected", "admin_required"}
	for _, c := range same {
		if got := ServiceResult(c); got != Result(c) || !results[got] {
			t.Errorf("%s -> %s", c, got)
		}
	}
	for _, c := range []string{"bad_request", "internal", "accepted", "update_running", "already_requested", "too_early", "", "x", "SUCCESS", "wrong_password"} {
		if got := ServiceResult(c); got != Failed {
			t.Errorf("%s -> %s, want error", c, got)
		}
	}
}

// The target pattern service/<unit>: the unit passes rule 1 of ADR 0011 B3.
func TestServiceTargetPattern(t *testing.T) {
	long := strings.Repeat("a", 247) + ".service" // 255 bytes
	for _, u := range []string{"ssh.service", "getty@tty1.service", "NetworkManager.service", "a@b\\x2dc.service", long} {
		if !validServiceTarget(ServiceTarget(u)) {
			t.Errorf("refused %q", u)
		}
	}
	for _, u := range []string{"", "a" + long, "a/b.service", "-a.service", "a.socket", "../a.service", "a b.service",
		"ä.service", "a\\x2D.service", "a.service\n", "service/a.service"} {
		if validServiceTarget(ServiceTarget(u)) {
			t.Errorf("accepted %q", u)
		}
	}
	// Uppercase letters are allowed by rule 1 (NetworkManager.service), but the prefix is exact.
	for _, tg := range []Target{"Service/a.service", "service/", "services/a.service", "service//a.service", "service"} {
		if validServiceTarget(tg) {
			t.Errorf("accepted target %q", tg)
		}
	}
	if len(long) != 255 || len("a"+long) != 256 {
		t.Fatal("vector lengths")
	}
}

// One entry per service action, with the fixed fields; a bad target is
// dropped and counted.
func TestServiceEventsAreWrittenOrDropped(t *testing.T) {
	f := newFixture(t)
	f.log.Record(Event{User: "admin-test", Action: ServiceRestart, Target: ServiceTarget("demo-app.service"), Result: ServiceResult("success"), CorrelationID: cid})
	f.log.Record(Event{User: "admin-test", Action: ServiceStop, Target: ServiceTarget("demo-app.service"), Result: ServiceResult("internal"), CorrelationID: cid})
	f.log.Record(Event{User: "admin-test", Action: ServiceStart, Target: ServiceTarget("../etc/passwd"), Result: Success, CorrelationID: cid})
	f.log.Record(Event{User: "admin-test", Action: ServiceStart, Target: ServiceTarget(strings.Repeat("a", 248) + ".service"), Result: Success, CorrelationID: cid})
	f.log.Close()
	lines := f.lines(t, FileName)
	if len(lines) != 2 {
		t.Fatalf("lines %v", lines)
	}
	if lines[0]["action"] != "service_restart" || lines[0]["target"] != "service/demo-app.service" || lines[0]["result"] != "success" || lines[0]["count"] != float64(1) {
		t.Errorf("first %v", lines[0])
	}
	if lines[1]["action"] != "service_stop" || lines[1]["result"] != "error" {
		t.Errorf("second %v", lines[1])
	}
	if s := f.log.Stats(); s.Dropped != 2 {
		t.Errorf("dropped %d, want 2", s.Dropped)
	}
}

// The administration mode (ADR 0014 S10, TR1b-1): the target admin is exact,
// admin_failed is aggregated like login_failed, admin_opened and admin_closed
// are not, and a secret has no place in any member.
func TestAdminEvents(t *testing.T) {
	for _, a := range []Action{AdminOpened, AdminClosed, AdminFailed} {
		e := Event{User: "admin-test", Action: a, Target: TargetAdmin, Result: Success, CorrelationID: cid}
		if e.validate() != nil {
			t.Errorf("valid %s refused", a)
		}
		e.Target = "Admin"
		if e.validate() == nil {
			t.Errorf("%s with another letter case of the target was accepted", a)
		}
	}
	if !aggregated[AdminFailed] || aggregated[AdminOpened] || aggregated[AdminClosed] {
		t.Error("only admin_failed is aggregated")
	}
	for _, r := range []Result{WrongPassword, RateLimited, Unavailable, TooManyGrants, OpenRateLimited, Failed} {
		e := Event{User: "admin-test", Action: AdminFailed, Target: TargetAdmin, Result: r, CorrelationID: cid}
		if e.validate() != nil {
			t.Errorf("admin_failed with %s refused", r)
		}
	}
}

// The targets of the plugin system (G8.2): plugin/<id> for the plugin
// actions only, host/<kind>/<ref> for host_use_confirmed only, and neither
// carries a name the device or a person chose.
func TestPluginAndHostTargets(t *testing.T) {
	ev := func(a Action, target Target) Event {
		return Event{User: "admin-test", Action: a, Target: target, Result: Success, CorrelationID: "0123456789abcdef"}
	}
	for _, a := range []Action{PluginInstalled, PluginApproved, PluginRevoked, PluginActivated, PluginDeactivated,
		PluginRemoved, PluginDataDeleted, PluginFailed} {
		if err := ev(a, PluginTarget("probe")).validate(); err != nil {
			t.Errorf("%s plugin/probe: %v", a, err)
		}
		for _, bad := range []Target{"plugin/", "plugin/Probe", "plugin/p", "plugin/a.b", "plugin/probe/x", "plugin/" + Target(strings.Repeat("a", 25)),
			TargetAdmin, ServiceTarget("demo-fake.service"), HostTarget("unit", "demo")} {
			if ev(a, bad).validate() == nil {
				t.Errorf("%s accepts %q", a, bad)
			}
		}
	}
	for _, kind := range HostKinds {
		if err := ev(HostUseConfirmed, HostTarget(kind, "demo-fake")).validate(); err != nil {
			t.Errorf("host/%s: %v", kind, err)
		}
	}
	for _, bad := range []Target{"host/unit", "host/unit/", "host/hostname/demo", "host/unit/Demo", "host/unit/a.b",
		"host/unit/a/b", "host/listener/192.168.1.2", "host/unit/" + Target(strings.Repeat("a", 33)), PluginTarget("probe"), TargetSystem} {
		if ev(HostUseConfirmed, bad).validate() == nil {
			t.Errorf("host_use_confirmed accepts %q", bad)
		}
	}
	// No other action takes the new targets.
	for _, a := range []Action{ServiceStart, AdminOpened, SettingChanged} {
		for _, target := range []Target{PluginTarget("probe"), HostTarget("unit", "demo")} {
			if ev(a, target).validate() == nil {
				t.Errorf("%s accepts %q", a, target)
			}
		}
	}
	// G8.3: plugin_failed is aggregated (ADR 0015 P4), the others are not.
	if !aggregated[PluginFailed] || aggregated[HostUseConfirmed] || aggregated[PluginInstalled] {
		t.Error("aggregation of the plugin actions")
	}
	// The plugin a change was made for: an id of the form of P3, or empty.
	e := ev(ServiceStart, ServiceTarget("demo-fake.service"))
	e.Plugin = "probe"
	if e.validate() != nil {
		t.Error("plugin probe refused")
	}
	for _, bad := range []string{"-", "Probe", "a", "a.b", strings.Repeat("a", 25)} {
		e.Plugin = bad
		if e.validate() == nil {
			t.Errorf("plugin %q accepted", bad)
		}
	}
	for _, r := range []string{"plugins_disabled", "plugin_unknown", "plugin_inactive", "capability_not_granted", "platform_not_allowed", "success", "rate_limited"} {
		if PluginResult(r) != Result(r) || !results[Result(r)] {
			t.Errorf("result %s", r)
		}
	}
	if PluginResult("bad_request") != Failed || PluginResult("whatever") != Failed {
		t.Error("PluginResult of an unknown code")
	}
}

// Every action of the plugin system has its text in both languages, under
// the same key (G8.2: no page shows the audit yet; the texts are ready).
func TestPluginActionsHaveTexts(t *testing.T) {
	for _, lang := range []string{"de", "en"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "lib", "locales", lang+".ts"))
		if err != nil {
			t.Fatal(err)
		}
		for a := range pluginActions {
			if !strings.Contains(string(data), "'auditAction."+string(a)+"':") {
				t.Errorf("%s.ts has no text for %s", lang, a)
			}
		}
		for _, key := range []string{"auditAction." + string(HostUseConfirmed), "auditTarget.plugin", "auditTarget.host"} {
			if !strings.Contains(string(data), "'"+key+"':") {
				t.Errorf("%s.ts has no text %s", lang, key)
			}
		}
	}
}
