package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A synthetic answer of the vendor's program: documentation addresses and
// names that stand for nothing. Peer and User hold text that must never leave
// the worker.
const sampleStatus = `{
 "Version": "1.104.6-t000000000-g000000000",
 "TUN": true,
 "BackendState": "Running",
 "HaveNodeKey": true,
 "AuthURL": "https://login.example.invalid/a/SECRETLINK",
 "TailscaleIPs": ["192.0.2.10", "2001:db8::10"],
 "Self": {"HostName": "device-a", "DNSName": "device-a.tail0000.ts.net.", "UserID": 1},
 "Health": ["Some peers are advertising routes but --accept-routes is false",
            "logged in as someone@example.com",
            "see https://login.example.invalid/a/SECRETLINK",
            "cannot reach 192.0.2.1",
            "cannot reach 2001:db8::1",
            "name tail0000.ts.net is not reachable",
            "tailnet Example Net is locked"],
 "MagicDNSSuffix": "tail0000.ts.net",
 "CurrentTailnet": {"Name": "Example Net", "MagicDNSSuffix": "tail0000.ts.net"},
 "Peer": {"nodekey:x": {"HostName": "PEERNAME"}},
 "User": {"1": {"LoginName": "USERLOGIN@example.com"}}
}`

// fakeVendor is a shell script in the place of the vendor's program and a
// listening socket in the place of the daemon's.
func fakeVendor(t *testing.T, output, script string) (vendor, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	if err := os.WriteFile(filepath.Join(dir, "out"), []byte(output), 0o600); err != nil {
		t.Fatal(err)
	}
	if script == "" {
		script = `printf '%s\n' "$@" > ` + dir + `/args; /usr/bin/env > ` + dir + `/env; /bin/cat ` + dir + `/out`
	}
	program := filepath.Join(dir, "tailscale")
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return vendor{program: program, socket: sock, timeout: 3 * time.Second}, dir
}

func TestStatusKeepsOnlyTheNamedFields(t *testing.T) {
	v, dir := fakeVendor(t, sampleStatus, "")
	t.Setenv("HOME", "/nowhere")
	refusal, st := v.status()
	if refusal != refusalNone || st == nil {
		t.Fatalf("refusal %s", refusal)
	}
	want := tailscaleStatus{State: "Running", Tailnet: "Example Net", Node: "device-a", Version: "1.104.6",
		Addresses: []string{"192.0.2.10", "2001:db8::10"},
		Health:    []string{"Some peers are advertising routes but --accept-routes is false"}}
	got, _ := json.Marshal(st)
	wanted, _ := json.Marshal(want)
	if string(got) != string(wanted) {
		t.Errorf("status = %s\nwant     %s", got, wanted)
	}
	for _, never := range []string{"PEERNAME", "USERLOGIN", "SECRETLINK", "@", ".ts.net", "://"} {
		if strings.Contains(string(got), never) {
			t.Errorf("the answer holds %q", never)
		}
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if got, want := strings.Fields(string(args)), []string{"--socket=" + v.socket, "status", "--json", "--peers=false"}; !slices.Equal(got, want) {
		t.Errorf("args %q, want %q", got, want)
	}
	if env, _ := os.ReadFile(filepath.Join(dir, "env")); strings.Contains(string(env), "HOME=") {
		t.Error("the program got the environment")
	}
}

func TestStatusTailnetNames(t *testing.T) {
	for name, want := range map[string]string{
		"someone@example.com": "", "tail0000.ts.net": "", "TAIL0000.TS.NET": "", "example.com": "example.com",
		"a\u001b[31mb\u0000c": "a[31mbc", strings.Repeat("x", 300): strings.Repeat("x", maxTailnetRunes),
	} {
		q, _ := json.Marshal(name)
		st, ok := parseStatus([]byte(`{"BackendState":"Running","Version":"1.2.3","MagicDNSSuffix":"tail0000.ts.net","CurrentTailnet":{"Name":` + string(q) + `}}`))
		if !ok || st.Tailnet != want {
			t.Errorf("%q: %q %v, want %q", name, st.Tailnet, ok, want)
		}
	}
}

func TestStatusForms(t *testing.T) {
	ok := []string{
		`{"BackendState":"NeedsLogin","Version":"1.2.3","TailscaleIPs":null,"Health":null,"CurrentTailnet":null,"Self":null}`,
		`{"BackendState":"Stopped","Version":"1.2.3","a new member":[1,2,3]}`,
	}
	for _, s := range ok {
		st, good := parseStatus([]byte(s))
		if !good || st.Addresses == nil || st.Health == nil {
			t.Errorf("%s: %+v %v", s, st, good)
		}
	}
	long := `"` + strings.Repeat("h", maxVendorString+1) + `"`
	for name, s := range map[string]string{
		"not JSON":               `tailscale is stopped`,
		"an array":               `[]`,
		"null":                   `null`,
		"trailing data":          `{"BackendState":"Running","Version":"1.2.3"} x`,
		"no state":               `{"Version":"1.2.3"}`,
		"an unknown state word":  `{"BackendState":"Sleeping","Version":"1.2.3"}`,
		"the word in other case": `{"backendstate":"Running","Version":"1.2.3"}`,
		"state as a number":      `{"BackendState":1,"Version":"1.2.3"}`,
		"no version":             `{"BackendState":"Running"}`,
		"a version of words":     `{"BackendState":"Running","Version":"latest"}`,
		"addresses as text":      `{"BackendState":"Running","Version":"1.2.3","TailscaleIPs":"192.0.2.1"}`,
		"not an address":         `{"BackendState":"Running","Version":"1.2.3","TailscaleIPs":["device"]}`,
		"an address with a zone": `{"BackendState":"Running","Version":"1.2.3","TailscaleIPs":["fe80::1%eth0"]}`,
		"too many addresses":     `{"BackendState":"Running","Version":"1.2.3","TailscaleIPs":[` + strings.Repeat(`"192.0.2.1",`, maxVendorIPs) + `"192.0.2.1"]}`,
		"health as text":         `{"BackendState":"Running","Version":"1.2.3","Health":"x"}`,
		"a huge notice":          `{"BackendState":"Running","Version":"1.2.3","Health":[` + long + `]}`,
		"a huge node name":       `{"BackendState":"Running","Version":"1.2.3","Self":{"HostName":` + long + `}}`,
		"self as a list":         `{"BackendState":"Running","Version":"1.2.3","Self":[]}`,
	} {
		if _, good := parseStatus([]byte(s)); good {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestStatusBounds(t *testing.T) {
	many := `{"BackendState":"Running","Version":"1.2.3","TailscaleIPs":["192.0.2.1","192.0.2.2","192.0.2.3","192.0.2.4","192.0.2.5"],"Health":[` +
		strings.Repeat(`"`+strings.Repeat("h", 500)+`",`, 9) + `"last"]}`
	st, ok := parseStatus([]byte(many))
	if !ok || len(st.Addresses) != maxAddresses || len(st.Health) != maxHealth || len(st.Health[0]) != maxHealthRunes {
		t.Fatalf("%v %+v", ok, st)
	}
}

func TestStatusRefusals(t *testing.T) {
	good := `{"BackendState":"Running","Version":"1.2.3"}`
	t.Run("no program", func(t *testing.T) {
		v, _ := fakeVendor(t, good, "")
		v.program += "-gone"
		if r, st := v.status(); r != refusalNotInstalled || st != nil {
			t.Error(r)
		}
	})
	t.Run("no daemon", func(t *testing.T) {
		v, _ := fakeVendor(t, good, "")
		v.socket += "-gone"
		if r, _ := v.status(); r != refusalUnreachable {
			t.Error(r)
		}
	})
	for name, c := range map[string]struct{ script, want string }{
		"an error":         {"echo 'secret reason' >&2; exit 1", refusalCLIFailed},
		"output and error": {"echo '" + good + "'; exit 3", refusalCLIFailed},
		"no end":           {"exec /bin/sleep 30", refusalCLIFailed},
		"too much":         {"exec /bin/dd if=/dev/zero bs=1024 count=2048 2>/dev/null", refusalOutputInvalid},
		"no JSON":          {"echo hello", refusalOutputInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			v, _ := fakeVendor(t, "", c.script)
			start := time.Now()
			r, st := v.status()
			if r != c.want || st != nil {
				t.Errorf("%s, want %s", r, c.want)
			}
			if time.Since(start) > v.timeout+2*time.Second {
				t.Error("not stopped at the deadline")
			}
		})
	}
}

// The preflight id of tailscale.use is the one the core computes; the host
// package of the core holds the same vector.
func TestUseReadsTheFactItself(t *testing.T) {
	const foreign = "15f871ebd4002f5cea173224e88282acac813d9c4523c982e5548f1a1fbfb2b9"
	v, _ := fakeVendor(t, "", "")
	if got := v.use(foreign); got != refusalNone {
		t.Errorf("foreign: %s", got)
	}
	if got := v.use(preflightID("package", "tailscale", "absent")); got != "host_changed" {
		t.Errorf("another state: %s", got)
	}
	v.program += "-gone"
	if got := v.use(foreign); got != refusalNotInstalled {
		t.Errorf("no program: %s", got)
	}
}

// The two operations end to end: request file in, result file out.
func TestTailscaleResults(t *testing.T) {
	v, _ := fakeVendor(t, `{"BackendState":"Stopped","Version":"1.2.3"}`, "")
	preflight := preflightID("package", "tailscale", "foreign")
	for _, c := range []struct{ op, extra, want string }{
		{"tailscale.status", "", `"refusal":"none","tailscale":{"state":"Stopped","tailnet":"","node":"","addresses":[],"version":"1.2.3","health":[],"login_url":""}}`},
		{"tailscale.use", `,"preflight":"` + preflight + `"`, `"refusal":"none"}`},
	} {
		dir := rig(t)
		putRequest(t, dir, testCID, `{"v":1,"op":"`+c.op+`","class":"tailscale","correlation_id":"`+testCID+`"`+c.extra+`}`, 0o600)
		if code := run([]string{"tailscale"}, dir, "", v, packageHost{}, time.Now, os.Stderr); code != exitOK {
			t.Fatalf("%s: exit %d", c.op, code)
		}
		data, err := os.ReadFile(filepath.Join(dir, resultsOut, testCID+".json"))
		if err != nil || !strings.HasSuffix(strings.TrimSpace(string(data)), c.want) {
			t.Errorf("%s: %s %v", c.op, data, err)
		}
	}
	// A member of another operation makes the request unusable.
	for _, body := range []string{
		`{"v":1,"op":"tailscale.status","class":"tailscale","correlation_id":"` + testCID + `","preflight":"` + preflight + `"}`,
		`{"v":1,"op":"tailscale.use","class":"tailscale","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"tailscale.use","class":"tailscale","correlation_id":"` + testCID + `","preflight":"` + preflight + `","action":"claim"}`,
		`{"v":1,"op":"tailscale.up","class":"tailscale","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"tailscale.status","class":"tailscale","correlation_id":"` + testCID + `","managed":true}`,
		`{"v":1,"op":"tailscale.down","class":"tailscale","correlation_id":"` + testCID + `","managed":true,"preflight":"` + preflight + `"}`,
		// The kept shield: present for login_start and up, with up or down,
		// and for nothing else.
		`{"v":1,"op":"tailscale.up","class":"tailscale","correlation_id":"` + testCID + `","managed":true}`,
		`{"v":1,"op":"tailscale.up","class":"tailscale","correlation_id":"` + testCID + `","managed":true,"shields":"open"}`,
		`{"v":1,"op":"tailscale.login_start","class":"tailscale","correlation_id":"` + testCID + `","managed":true,"shields":""}`,
		`{"v":1,"op":"tailscale.shields_down","class":"tailscale","correlation_id":"` + testCID + `","managed":true,"shields":"down"}`,
		`{"v":1,"op":"tailscale.down","class":"tailscale","correlation_id":"` + testCID + `","managed":true,"shields":"up"}`,
		`{"v":1,"op":"tailscale.status","class":"tailscale","correlation_id":"` + testCID + `","shields":"down"}`,
	} {
		dir := rig(t)
		putRequest(t, dir, testCID, body, 0o600)
		if code := run([]string{"tailscale"}, dir, "", v, packageHost{}, time.Now, os.Stderr); code != exitNoRequest {
			t.Errorf("%s: exit %d", body, code)
		}
	}
}

// FuzzParseStatus: arbitrary bytes as the vendor's output. Nothing panics, and
// what is accepted keeps the bounds and holds nothing that names a person or a
// link.
func FuzzParseStatus(f *testing.F) {
	for _, s := range []string{sampleStatus, `{}`, `null`, `{"BackendState":"Running","Version":"1.2.3","Health":["a@b"]}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		st, ok := parseStatus(data)
		if !ok {
			return
		}
		if !slices.Contains(backendStates, st.State) || len(st.Addresses) > maxAddresses || len(st.Health) > maxHealth {
			t.Fatalf("%+v", st)
		}
		for _, h := range append([]string{st.Tailnet}, st.Health...) {
			if strings.Contains(h, "@") {
				t.Fatalf("an address of a person: %q", h)
			}
		}
		for _, h := range st.Health {
			if strings.Contains(h, "://") {
				t.Fatalf("a link: %q", h)
			}
		}
	})
}

// A daemon whose node the tailnet does not see still says Running.
func TestStatusOffline(t *testing.T) {
	for _, c := range []struct {
		state, self string
		offline     bool
	}{
		{"Running", `{"HostName":"device-a","Online":false}`, true},
		{"Running", `{"HostName":"device-a","Online":true}`, false},
		{"Running", `{"HostName":"device-a"}`, false},
		{"Stopped", `{"HostName":"device-a","Online":false}`, false},
	} {
		st, ok := parseStatus([]byte(`{"BackendState":"` + c.state + `","Version":"1.104.6","Self":` + c.self + `}`))
		if !ok || st.Offline != c.offline {
			t.Errorf("%s %s: %v %v", c.state, c.self, ok, st.Offline)
		}
	}
}

func TestAdopt(t *testing.T) {
	v, dir := fakeVendor(t, sampleStatus, "")
	v.packageList = filepath.Join(dir, "tailscale.list")
	foreign, inUse := preflightID("package", "tailscale", "foreign"), preflightID("package", "tailscale", "in_use")
	if got := v.adopt(foreign); got != "host_foreign_present" {
		t.Errorf("without a package: %s", got)
	}
	if err := os.WriteFile(v.packageList, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{foreign: refusalNone, inUse: refusalNone, strings.Repeat("0", 64): "host_changed"} {
		if got := v.adopt(id); got != want {
			t.Errorf("%s: %s, want %s", id[:8], got, want)
		}
	}
	v.program = filepath.Join(dir, "gone")
	if got := v.adopt(foreign); got != refusalNotInstalled {
		t.Errorf("no program: %s", got)
	}
}
