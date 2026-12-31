package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeNames is a system in a temporary folder whose program writes the static
// name the way the real one does.
type fakeNames struct {
	nameSystem
	calls [][]string
	fail  bool // the program ends with an error
	other bool // the program ends well but the system holds another name
}

func newFakeNames(t *testing.T, current, hosts string) *fakeNames {
	t.Helper()
	dir := t.TempDir()
	f := &fakeNames{}
	f.program = filepath.Join(dir, "hostnamectl")
	f.static = filepath.Join(dir, "hostname")
	f.hosts = filepath.Join(dir, "hosts")
	for path, content := range map[string]string{f.program: "", f.static: current + "\n", f.hosts: hosts} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.run = func(_ context.Context, program string, args []string) bool {
		f.calls = append(f.calls, append([]string{program}, args...))
		if f.fail {
			return false
		}
		name := args[len(args)-1]
		if f.other {
			name = "something-else"
		}
		return os.WriteFile(f.static, []byte(name+"\n"), 0o644) == nil
	}
	return f
}

func (f *fakeNames) read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const hostsOfACard = "127.0.0.1 localhost\n::1 localhost ip6-localhost ip6-loopback\nff02::1 ip6-allnodes\n\n127.0.1.1\toarfish-test\n"

// The worker's copy of the rule follows the shared vector.
func TestHostnameRuleFollowsTheVector(t *testing.T) {
	data, err := os.ReadFile("../../internal/hostname/testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Valid, Invalid []string }
	if err := json.Unmarshal(data, &v); err != nil || len(v.Valid) < 5 || len(v.Invalid) < 20 {
		t.Fatalf("vector: %v", err)
	}
	for _, n := range v.Valid {
		if !validHostname(n) {
			t.Errorf("%q must be valid", n)
		}
	}
	for _, n := range v.Invalid {
		if validHostname(n) {
			t.Errorf("%q must be invalid", n)
		}
	}
}

// The program is called once with the fixed list, the name as its last
// element, and the own line of the hosts file follows.
func TestSetNameRunsTheFixedList(t *testing.T) {
	f := newFakeNames(t, "oarfish-test", hostsOfACard)
	if r := f.setName("oarfish-test-a"); r != refusalNone {
		t.Fatalf("refusal %s", r)
	}
	want := [][]string{{f.program, "--no-ask-password", "hostname", "oarfish-test-a"}}
	if !slices.EqualFunc(f.calls, want, func(a, b []string) bool { return slices.Equal(a, b) }) {
		t.Errorf("calls %v", f.calls)
	}
	if got := f.read(t, f.hosts); got != strings.Replace(hostsOfACard, "oarfish-test", "oarfish-test-a", 1) {
		t.Errorf("hosts file:\n%s", got)
	}
	if hostnameProgram != "/usr/bin/hostnamectl" || staticNameFile != "/etc/hostname" || hostsFile != "/etc/hosts" {
		t.Error("a location of the class changed")
	}
	if productionNames.program != hostnameProgram || productionNames.static != staticNameFile || productionNames.hosts != hostsFile {
		t.Error("the production system does not use the constants")
	}
}

// A name that does not pass the rule never reaches the program.
func TestSetNameRefusesBeforeTheProgram(t *testing.T) {
	for _, name := range []string{"", "Oarfish", "a;reboot", "a b", "$(id)", "a\nb", "-a", "12345", "localhost", strings.Repeat("a", 64), "a.b", "--help", "-h"} {
		f := newFakeNames(t, "oarfish-test", hostsOfACard)
		if r := f.setName(name); r != refusalHostnameInvalid {
			t.Errorf("%q: %s", name, r)
		}
		if len(f.calls) != 0 || f.read(t, f.hosts) != hostsOfACard || f.read(t, f.static) != "oarfish-test\n" {
			t.Errorf("%q changed something", name)
		}
	}
}

func TestSetNameFailures(t *testing.T) {
	f := newFakeNames(t, "oarfish-test", hostsOfACard)
	os.Remove(f.program)
	if r := f.setName("oarfish-test-a"); r != refusalHostnameUnsupported || len(f.calls) != 0 {
		t.Errorf("no program: %s, %d calls", r, len(f.calls))
	}
	f = newFakeNames(t, "oarfish-test", hostsOfACard)
	f.fail = true
	if r := f.setName("oarfish-test-a"); r != refusalHostnameFailed || f.read(t, f.hosts) != hostsOfACard {
		t.Errorf("the program failed: %s", r)
	}
	// The program ended well, but the system holds another name: the state is
	// read again, and the hosts file is not touched.
	f = newFakeNames(t, "oarfish-test", hostsOfACard)
	f.other = true
	if r := f.setName("oarfish-test-a"); r != refusalHostnameFailed || f.read(t, f.hosts) != hostsOfACard {
		t.Errorf("another name afterwards: %s", r)
	}
}

// Only the one line that names the device follows, and only in a form Oarfish
// knows. Every other file stays byte for byte, and the name is set either way.
func TestHostsFileForms(t *testing.T) {
	for name, c := range map[string]struct{ before, after string }{
		"a card":              {hostsOfACard, strings.Replace(hostsOfACard, "oarfish-test", "oarfish-test-a", 1)},
		"blanks and comment":  {"127.0.1.1   oarfish-test   # set by the image\n", "127.0.1.1   oarfish-test-a   # set by the image\n"},
		"two words":           {"127.0.1.1 oarfish-test oarfish-test\n", "127.0.1.1 oarfish-test-a oarfish-test-a\n"},
		"with a longer form":  {"127.0.1.1 oarfish-test.example oarfish-test\n", "127.0.1.1 oarfish-test.example oarfish-test-a\n"},
		"no line end":         {"127.0.0.1 localhost\n127.0.1.1 oarfish-test", "127.0.0.1 localhost\n127.0.1.1 oarfish-test-a"},
		"name only in a note": {"127.0.1.1 other # oarfish-test\n", "127.0.1.1 other # oarfish-test\n"},
		"part of a word":      {"127.0.1.1 oarfish-test-box\n", "127.0.1.1 oarfish-test-box\n"},
		"no own line":         {"127.0.0.1 localhost oarfish-test\n", "127.0.0.1 localhost oarfish-test\n"},
		"two own lines":       {"127.0.1.1 oarfish-test\n127.0.1.1 oarfish-test\n", "127.0.1.1 oarfish-test\n127.0.1.1 oarfish-test\n"},
		"another address":     {"192.0.2.7 oarfish-test\n", "192.0.2.7 oarfish-test\n"},
		"own line commented":  {"#127.0.1.1 oarfish-test\n", "#127.0.1.1 oarfish-test\n"},
		"empty":               {"", ""},
	} {
		f := newFakeNames(t, "oarfish-test", c.before)
		if r := f.setName("oarfish-test-a"); r != refusalNone {
			t.Errorf("%s: refusal %s", name, r)
		}
		if got := f.read(t, f.hosts); got != c.after {
			t.Errorf("%s:\n%q\nwant\n%q", name, got, c.after)
		}
	}
	// A shorter name leaves no rest of the longer file behind.
	f := newFakeNames(t, "oarfish-test-long-name", "127.0.1.1 oarfish-test-long-name\n# end\n")
	if r := f.setName("pi"); r != refusalNone || f.read(t, f.hosts) != "127.0.1.1 pi\n# end\n" {
		t.Errorf("shorter name: %s, %q", r, f.read(t, f.hosts))
	}
}

// A link in place of the hosts file is not followed, a file that is too large
// is left alone, and a missing one is no error.
func TestHostsFileIsNeverFollowed(t *testing.T) {
	f := newFakeNames(t, "oarfish-test", hostsOfACard)
	target := filepath.Join(t.TempDir(), "target")
	os.WriteFile(target, []byte(hostsOfACard), 0o644)
	os.Remove(f.hosts)
	if err := os.Symlink(target, f.hosts); err != nil {
		t.Fatal(err)
	}
	if r := f.setName("oarfish-test-a"); r != refusalNone || f.read(t, target) != hostsOfACard {
		t.Errorf("a link: %s, target changed: %v", r, f.read(t, target) != hostsOfACard)
	}
	big := hostsOfACard + strings.Repeat("# filler\n", maxHostsBytes/9)
	f = newFakeNames(t, "oarfish-test", big)
	if r := f.setName("oarfish-test-a"); r != refusalNone || f.read(t, f.hosts) != big {
		t.Errorf("a large file: %s", r)
	}
	f = newFakeNames(t, "oarfish-test", "")
	os.Remove(f.hosts)
	if r := f.setName("oarfish-test-a"); r != refusalNone {
		t.Errorf("no hosts file: %s", r)
	}
	// A static name that is a link is not read: the name set cannot be
	// confirmed.
	f = newFakeNames(t, "oarfish-test", hostsOfACard)
	f.run = func(context.Context, string, []string) bool { return true }
	os.Remove(f.static)
	os.Symlink(target, f.static)
	if r := f.setName("oarfish-test-a"); r != refusalHostnameFailed {
		t.Errorf("static name a link: %s", r)
	}
}

// The request: the name belongs to the two operations and to no other, and a
// request of the class without it is not usable.
func TestHostnameRequestRules(t *testing.T) {
	body := func(op, class, extra string) string {
		return `{"v":1,"op":"` + op + `","class":"` + class + `","correlation_id":"` + testCID + `"` + extra + `}` + "\n"
	}
	old := names
	t.Cleanup(func() { names = old })
	f := newFakeNames(t, "oarfish-test", hostsOfACard)
	names = f.nameSystem
	for _, op := range []string{opHostnameSet, opHostnameRevert} {
		dir := rig(t)
		putRequest(t, dir, testCID, body(op, classHostname, `,"name":"oarfish-test-a"`), 0o600)
		if code, _ := runWorker(dir, classHostname); code != exitOK {
			t.Fatalf("%s: exit %d", op, code)
		}
		got, err := os.ReadFile(filepath.Join(dir, resultsOut, testCID+".json"))
		want := `{"v":1,"correlation_id":"` + testCID + `","op":"` + op + `","class":"hostname","code":"success","catalogue_version":` + strconv.Itoa(catalogueVersion) + `,"worker_version":"worker-34","refusal":"none"}` + "\n"
		if err != nil || string(got) != want {
			t.Errorf("%s: result %q, %v", op, got, err)
		}
		if strings.Contains(string(got), "oarfish-test") {
			t.Errorf("%s: the result carries a name", op)
		}
		os.WriteFile(f.static, []byte("oarfish-test\n"), 0o644)
	}
	for name, b := range map[string]string{
		"no name":               body(opHostnameSet, classHostname, ``),
		"name on a probe":       body("worker.probe", "hostread", `,"name":"oarfish-test-a"`),
		"name twice":            body(opHostnameSet, classHostname, `,"name":"a","name":"b"`),
		"name in another case":  body(opHostnameSet, classHostname, `,"Name":"oarfish-test-a"`),
		"a path with the name":  body(opHostnameSet, classHostname, `,"name":"oarfish-test-a","path":"x"`),
		"a member not known":    body(opHostnameSet, classHostname, `,"name":"oarfish-test-a","program":"/bin/sh"`),
		"another class in file": body(opHostnameSet, "tailscale", `,"name":"oarfish-test-a"`),
	} {
		dir := rig(t)
		putRequest(t, dir, testCID, b, 0o600)
		class := classHostname
		if strings.Contains(name, "probe") {
			class = "hostread"
		}
		if code, _ := runWorker(dir, class); code == exitOK {
			t.Errorf("%s: a result was written", name)
		}
	}
	// The class carries its two operations and no other.
	dir := rig(t)
	putRequest(t, dir, testCID, probeBody(testCID, classHostname), 0o600)
	if code, _ := runWorker(dir, classHostname); code != exitWrongClass {
		t.Errorf("a probe in the class: exit %d", code)
	}
}

// FuzzSetName: whatever the name, the program sees only names of the rule, as
// one element, after the fixed two.
func FuzzSetName(f *testing.F) {
	for _, s := range []string{"oarfish-test-a", "a;b", "--static", "a b", "\x00", "ä", strings.Repeat("a", 70)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		fn := newFakeNames(t, "oarfish-test", hostsOfACard)
		fn.setName(name)
		for _, c := range fn.calls {
			if len(c) != 4 || c[1] != "--no-ask-password" || c[2] != "hostname" || c[3] != name {
				t.Fatalf("call %q", c)
			}
			for i := 0; i < len(name); i++ {
				ch := name[i]
				if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
					t.Fatalf("%q reached the program", name)
				}
			}
			if name[0] == '-' {
				t.Fatalf("%q could be read as an option", name)
			}
		}
	})
}
