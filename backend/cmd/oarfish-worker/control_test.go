package main

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

// controlVendor answers status with the state in the file out and records
// every other call. After an up it shows the file after, if there is one.
func controlVendor(t *testing.T, state, loginURL string) (vendor, string) {
	t.Helper()
	status := func(state, url string) string {
		return `{"BackendState":"` + state + `","Version":"1.2.3","AuthURL":"` + url + `"}`
	}
	v, dir := fakeVendor(t, status(state, ""), "")
	script := `case "$2" in status) /bin/cat ` + dir + `/out; exit 0;; esac
printf '%s\n' "$*" >> ` + dir + `/calls
/usr/bin/env > ` + dir + `/env
[ -f ` + dir + `/after ] && /bin/cp ` + dir + `/after ` + dir + `/out
[ -f ` + dir + `/fail ] && exit 1
exit 0`
	if err := os.WriteFile(v.program, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if loginURL != "" {
		if err := os.WriteFile(dir+"/after", []byte(status("NeedsLogin", loginURL)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return v, dir
}

func calls(t *testing.T, v vendor, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(dir + "/calls")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		out = append(out, strings.TrimPrefix(l, "--socket="+v.socket+" "))
	}
	return out
}

const settings = "--reset --accept-dns=false --accept-routes=false --netfilter-mode=off --shields-up=true --ssh=false" +
	" --advertise-routes= --advertise-exit-node=false --exit-node= --operator="

// openSettings is the second form, with the kept shield down (ADR 0012 A6 T-7).
var openSettings = strings.Replace(settings, "--shields-up=true", "--shields-up=false", 1)

const goodLogin = "https://login.tailscale.com/a/0123456789abc"

// The argument lists of ADR 0016 T8: the fixed list for a daemon Oarfish set
// up, the bare command for one it only uses.
func TestControlArguments(t *testing.T) {
	for _, c := range []struct {
		op      string
		managed bool
		open    bool
		state   string
		want    string
	}{
		{"tailscale.login_start", true, false, "NeedsLogin", "up " + settings + " --timeout=5s"},
		{"tailscale.login_start", true, true, "NeedsLogin", "up " + openSettings + " --timeout=5s"},
		{"tailscale.up", true, false, "Stopped", "up " + settings + " --timeout=10s"},
		{"tailscale.up", true, true, "Stopped", "up " + openSettings + " --timeout=10s"},
		{"tailscale.up", false, false, "Stopped", "up"},
		{"tailscale.up", false, true, "Stopped", "up"},
		{"tailscale.down", true, false, "Running", "down"},
		{"tailscale.down", false, false, "Starting", "down"},
		{"tailscale.logout", true, false, "Running", "logout"},
		{"tailscale.logout", true, false, "Stopped", "logout"},
		{"tailscale.shields_down", true, false, "Running", "set --shields-up=false"},
		{"tailscale.shields_up", true, false, "Running", "set --shields-up=true"},
		{"tailscale.shields_down", true, false, "Starting", "set --shields-up=false"},
	} {
		login := ""
		if c.op == "tailscale.login_start" {
			login = goodLogin
		}
		v, dir := controlVendor(t, c.state, login)
		t.Setenv("HOME", "/nowhere")
		if got := v.control(c.op, c.managed, c.open); got != refusalNone {
			t.Errorf("%s %v: %s", c.op, c.managed, got)
		}
		if got := calls(t, v, dir); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s %v: calls %q, want %q", c.op, c.managed, got, c.want)
		}
		env, err := os.ReadFile(dir + "/env")
		if err != nil || strings.Contains(string(env), "HOME=") {
			t.Errorf("%s: environment %q %v", c.op, env, err)
		}
	}
}

// A state in which an operation makes no sense refuses it, and a daemon Oarfish
// only uses is never signed in or out. The vendor's program is then only asked
// for the state.
func TestControlRefusals(t *testing.T) {
	allowed := map[string]string{
		"tailscale.login_start": "NeedsLogin",
		"tailscale.up":          "Stopped",
		"tailscale.down":        "Running Starting NeedsMachineAuth",
		"tailscale.logout":      "Running Stopped Starting NeedsMachineAuth",
	}
	for op, states := range allowed {
		for _, state := range backendStates {
			if strings.Contains(" "+states+" ", " "+state+" ") {
				continue
			}
			v, dir := controlVendor(t, state, "")
			if got := v.control(op, true, false); got != refusalState || len(calls(t, v, dir)) != 0 {
				t.Errorf("%s in %s: %s %v", op, state, got, calls(t, v, dir))
			}
		}
	}
	for _, op := range []string{"tailscale.login_start", "tailscale.logout"} {
		v, dir := controlVendor(t, "NeedsLogin", goodLogin)
		if got := v.control(op, false, false); got != "host_not_managed" || len(calls(t, v, dir)) != 0 {
			t.Errorf("%s of a daemon only used: %s", op, got)
		}
	}
	v, dir := controlVendor(t, "Running", "")
	if err := os.WriteFile(dir+"/fail", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := v.control("tailscale.down", true, false); got != refusalCLIFailed {
		t.Errorf("a failing down: %s", got)
	}
	v.program += ".gone"
	if got := v.control("tailscale.down", true, false); got != refusalNotInstalled {
		t.Errorf("without a program: %s", got)
	}
}

// A shield operation on a daemon that does not run changes nothing now: the next up
// carries the kept value. A daemon Oarfish only uses never gets it.
func TestShieldsWithoutRunningDaemon(t *testing.T) {
	for _, state := range []string{"Stopped", "NeedsLogin", "NoState"} {
		v, dir := controlVendor(t, state, "")
		for _, op := range []string{"tailscale.shields_down", "tailscale.shields_up"} {
			if got := v.control(op, true, false); got != refusalNone || len(calls(t, v, dir)) != 0 {
				t.Errorf("%s %s: %s %v", op, state, got, calls(t, v, dir))
			}
		}
	}
	v, dir := controlVendor(t, "Running", "")
	if got := v.control("tailscale.shields_down", false, false); got != "host_not_managed" || len(calls(t, v, dir)) != 0 {
		t.Errorf("a daemon only used: %s %v", got, calls(t, v, dir))
	}
}

// login_start counts the address the daemon holds, not the end of the vendor's
// program, which fails while the login is open.
func TestLoginStart(t *testing.T) {
	for _, c := range []struct{ url, want string }{
		{goodLogin, refusalNone},
		{"", refusalCLIFailed},
		{"https://example.com/a/0123456789abc", refusalLoginURL},
	} {
		v, dir := controlVendor(t, "NeedsLogin", c.url)
		if err := os.WriteFile(dir+"/fail", nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := v.control("tailscale.login_start", true, false); got != c.want {
			t.Errorf("%q: %s, want %s", c.url, got, c.want)
		}
	}
}

func TestStatusLoginAddress(t *testing.T) {
	parse := func(state, u string) tailscaleStatus {
		t.Helper()
		st, ok := parseStatus([]byte(`{"BackendState":"` + state + `","Version":"1.2.3","AuthURL":"` + u + `"}`))
		if !ok {
			t.Fatalf("%s %s refused", state, u)
		}
		return st
	}
	if st := parse("NeedsLogin", goodLogin); st.LoginURL != goodLogin || st.badLoginURL {
		t.Errorf("%+v", st)
	}
	if st := parse("Running", goodLogin); st.LoginURL != "" || st.badLoginURL {
		t.Errorf("an address is only there while a login is open: %+v", st)
	}
	for _, u := range []string{
		"http://login.tailscale.com/a/0123456789abc", "https://login.tailscale.com.example/a/0123456789abc",
		"https://u@login.tailscale.com/a/0123456789abc", "https://login.tailscale.com:8443/a/0123456789abc",
		"https://login.tailscale.com/a/0123456789abc?x=1", "https://login.tailscale.com/a/0123456789abc/",
		"https://login.tailscale.com/admin", "https://login.tailscale.com/a/" + strings.Repeat("a", 200),
	} {
		if st := parse("NeedsLogin", u); st.LoginURL != "" || !st.badLoginURL {
			t.Errorf("%s passed: %+v", u, st)
		}
	}
}

// Whatever the daemon says, an address that leaves the worker is a plain https
// address of the one host.
func FuzzLoginURL(f *testing.F) {
	for _, s := range []string{goodLogin, "https://login.tailscale.com/a/x?y", "https://login.tailscale.com@example.com/a/0123456789abc",
		"https://login.tailscale.com/a/0123456789abc\n", "javascript:alert(1)", "//login.tailscale.com/a/0123456789abc"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !loginURLForm.MatchString(s) {
			return
		}
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "https" || u.Host != "login.tailscale.com" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
			u.Fragment != "" || !strings.HasPrefix(u.Path, "/a/") || strings.Count(u.Path, "/") != 2 || len(s) > 200 || strings.ContainsAny(s, " \r\n\t%\\") {
			t.Errorf("accepted %q", s)
		}
	})
}
