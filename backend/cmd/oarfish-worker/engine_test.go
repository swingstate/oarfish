package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	engineSim = "Reading package lists...\nInst conmon (2.1.13 Debian:13/stable [arm64])\nInst crun (1.21 Debian:13/stable [arm64])\n" +
		"Inst libsubid5 [1:4.17.0-3] (1:4.17.4-2 Debian:13/stable [arm64])\nInst passt (2025.01 Debian:13/stable [arm64])\n" +
		"Inst podman (5.4.2 Debian:13/stable [arm64])\nInst uidmap (1:4.17.4-2 Debian:13/stable [arm64])\nConf podman (5.4.2)\n"
	engineStatusPodman = cleanStatus + "Package: podman\nStatus: install ok installed\nVersion: 5.4.2\n\n"
)

// engineFake is a fake system for the engine: the same programs as fakeSystem
// and the three that make the user.
type engineFake struct {
	*fakeSystem
	userFails bool
}

func newEngineFake(t *testing.T) *engineFake {
	f := &engineFake{fakeSystem: newFake(t)}
	f.simOut, f.installStatus, f.removeSim = engineSim, engineStatusPodman, "Remv podman [5.4.2]\nRemv passt [2025.01]\n"
	f.removeStatus = cleanStatus
	f.write("etc/passwd", "root:x:0:0::/root:/bin/bash\n")
	f.write("etc/subuid", "pi:100000:65536\n")
	f.write("etc/subgid", "pi:100000:65536\n")
	base := f.fakeSystem.run
	f.h.run = func(ctx context.Context, path string, args []string) ([]byte, int, error) {
		switch path {
		case useraddTool:
			f.calls = append(f.calls, path+" "+strings.Join(args, " "))
			if f.userFails {
				return nil, 1, nil
			}
			f.write("etc/passwd", "root:x:0:0::/root:/bin/bash\n"+engineUser+":x:998:998:Oarfish containers:"+engineHome+":/usr/sbin/nologin\n")
			if err := os.MkdirAll(filepath.Join(f.root, engineHome), 0o755); err != nil {
				t.Fatal(err)
			}
			return nil, 0, nil
		case usermodTool:
			f.calls = append(f.calls, path+" "+strings.Join(args, " "))
			span := args[1]
			first, _, _ := strings.Cut(span, "-")
			for _, file := range []string{"etc/subuid", "etc/subgid"} {
				data, _ := os.ReadFile(filepath.Join(f.root, file))
				f.write(file, string(data)+engineUser+":"+first+":65536\n")
			}
			return nil, 0, nil
		case loginctlTool:
			f.calls = append(f.calls, path+" "+strings.Join(args, " "))
			return nil, 0, nil
		}
		return base(ctx, path, args)
	}
	return f
}

func (f *engineFake) planID() string {
	f.t.Helper()
	refusal, p := f.h.enginePlan(context.Background())
	if refusal != refusalNone {
		f.t.Fatalf("plan: %s", refusal)
	}
	return p.ID
}

var podmanAbsent = preflightID("package", "podman", "absent")
var podmanManaged = preflightID("package", "podman", "managed")

func TestEnginePlan(t *testing.T) {
	f := newEngineFake(t)
	refusal, p := f.h.enginePlan(context.Background())
	if refusal != refusalNone || p == nil || p.Distribution != "debian trixie" || len(p.Packages) != 6 || p.DownloadBytes == 0 {
		t.Fatalf("%q %+v", refusal, p)
	}
	if !slices.ContainsFunc(p.Packages, func(pk planPackage) bool { return pk.Name == "podman" && !pk.Upgrade }) ||
		!slices.ContainsFunc(p.Packages, func(pk planPackage) bool { return pk.Name == "libsubid5" && pk.Upgrade }) {
		t.Errorf("packages %+v", p.Packages)
	}
	if !slices.Equal(f.phases, []string{"checking", "refreshing", "planning"}) {
		t.Errorf("phases %v", f.phases)
	}
	// A plan changes nothing: no call that installs, makes a user or writes a source.
	for _, c := range f.calls {
		if strings.Contains(c, " install ") && !strings.Contains(c, " -s ") && !strings.Contains(c, "--print-uris") || strings.HasPrefix(c, useraddTool) {
			t.Errorf("a plan changed the system: %s", c)
		}
	}
	if f.exists("etc/apt/sources.list.d/oarfish-tailscale.list") || f.exists("var/lib/oarfish-broker/apt") {
		t.Error("files left")
	}
}

func TestEnginePlanRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		setup func(f *engineFake)
		want  string
	}{
		"debian bookworm": {func(f *engineFake) { f.write("etc/os-release", "ID=debian\nVERSION_CODENAME=bookworm\n") }, refusalSourceUnknown},
		"ubuntu noble":    {func(f *engineFake) { f.write("etc/os-release", "ID=ubuntu\nVERSION_CODENAME=noble\n") }, refusalSourceUnknown},
		"podman package":  {func(f *engineFake) { f.write("var/lib/dpkg/status", engineStatusPodman) }, refusalForeign},
		"podman binary":   {func(f *engineFake) { f.write("usr/bin/podman", "x") }, refusalForeign},
		"podman socket":   {func(f *engineFake) { f.write("run/podman/podman.sock", "") }, refusalForeign},
		"no status file":  {func(f *engineFake) { os.Remove(filepath.Join(f.root, "var/lib/dpkg/status")) }, refusalHostUnknown},
		"source down":     {func(f *engineFake) { f.updateExit = 100 }, refusalUnreachableS},
		"lock held":       {func(f *engineFake) { f.updateOut, f.updateExit = "E: Could not get lock", 100 }, refusalOSBusy},
		"would remove":    {func(f *engineFake) { f.simOut = "Remv bash [5]\n" + engineSim }, refusalInstallFailed},
		"no podman":       {func(f *engineFake) { f.simOut = "Inst conmon (2 Debian [arm64])\n" }, refusalInstallFailed},
		"little space":    {func(f *engineFake) { f.free = 1 << 20 }, refusalNoSpace},
	} {
		f := newEngineFake(t)
		c.setup(f)
		if got, p := f.h.enginePlan(context.Background()); got != c.want || p != nil {
			t.Errorf("%s: %q %v", name, got, p)
		}
	}
	// Ubuntu 26.04 is in the table.
	f := newEngineFake(t)
	f.write("etc/os-release", "ID=ubuntu\nVERSION_CODENAME=resolute\n")
	if refusal, p := f.h.enginePlan(context.Background()); refusal != refusalNone || p.Distribution != "ubuntu resolute" {
		t.Errorf("ubuntu resolute: %q %+v", refusal, p)
	}
}

func TestEngineInstall(t *testing.T) {
	f := newEngineFake(t)
	plan := f.planID()
	f.calls, f.phases = nil, nil
	if refusal := f.h.engineInstall(context.Background(), plan, podmanAbsent); refusal != refusalNone {
		t.Fatalf("%q", refusal)
	}
	joined := strings.Join(f.calls, "\n")
	for _, want := range []string{
		"--no-install-recommends --no-remove install podman=5.4.2 uidmap=1:4.17.4-2 passt=2025.01 dbus-user-session",
		useraddTool + " --system --home-dir " + engineHome + " --create-home --shell /usr/sbin/nologin --comment Oarfish containers " + engineUser,
		usermodTool + " --add-subuids 200000-265535 --add-subgids 200000-265535 " + engineUser,
		loginctlTool + " enable-linger " + engineUser,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("no call %q in\n%s", want, joined)
		}
	}
	if !slices.Equal(f.phases, []string{"checking", "refreshing", "planning", "installing", "verifying"}) {
		t.Errorf("phases %v", f.phases)
	}
	fi, err := os.Lstat(filepath.Join(f.root, engineHome))
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("home %v %v", fi, err)
	}
	// The engine of Tailscale's source file is not made.
	if f.exists("etc/apt/sources.list.d/oarfish-tailscale.list") {
		t.Error("a source file")
	}
}

func TestEngineInstallCases(t *testing.T) {
	for name, c := range map[string]struct {
		setup     func(f *engineFake)
		plan, pre string
		want      string
	}{
		"other facts":  {func(f *engineFake) {}, "", preflightID("package", "podman", "foreign"), refusalHostChanged},
		"plan changed": {func(f *engineFake) {}, strings.Repeat("0", 64), podmanAbsent, refusalPlanChanged},
		"foreign":      {func(f *engineFake) { f.write("usr/bin/podman", "x") }, "", podmanAbsent, refusalForeign},
		"apt fails":    {func(f *engineFake) { f.installExit, f.installStatus = 100, cleanStatus }, "", podmanAbsent, refusalInstallFailed},
		"lock": {func(f *engineFake) {
			f.installExit, f.installStatus, f.installOut = 100, cleanStatus, "Could not get lock"
		}, "", podmanAbsent, refusalOSBusy},
		"half": {func(f *engineFake) {
			f.installStatus = cleanStatus + "Package: podman\nStatus: install ok half-configured\nVersion: 5.4.2\n\n"
		}, "", podmanAbsent, refusalPartial},
		"user fails": {func(f *engineFake) { f.userFails = true }, "", podmanAbsent, refusalPartial},
		"audit":      {func(f *engineFake) { f.auditOut = "dpkg: warning" }, "", podmanAbsent, refusalPartial},
	} {
		f := newEngineFake(t)
		plan := f.planID()
		if c.plan != "" {
			plan = c.plan
		}
		c.setup(f)
		if got := f.h.engineInstall(context.Background(), plan, c.pre); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// An existing user of Oarfish's is used again, and a range of ids it has is not
// added to.
func TestEngineInstallAgainUsesTheUser(t *testing.T) {
	f := newEngineFake(t)
	f.write("etc/passwd", "root:x:0:0::/root:/bin/bash\n"+engineUser+":x:998:998::"+engineHome+":/usr/sbin/nologin\n")
	f.write("etc/subuid", engineUser+":300000:65536\n")
	f.write("etc/subgid", engineUser+":300000:65536\n")
	if err := os.MkdirAll(filepath.Join(f.root, engineHome), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := f.planID()
	if refusal := f.h.engineInstall(context.Background(), plan, podmanAbsent); refusal != refusalNone {
		t.Fatalf("%q", refusal)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, useraddTool) || strings.HasPrefix(c, usermodTool) {
			t.Errorf("made again: %s", c)
		}
	}
}

func TestFreeSubidStart(t *testing.T) {
	f := newEngineFake(t)
	if n, ok := f.h.freeSubidStart(); !ok || n != 200000 {
		t.Errorf("start %d %v", n, ok)
	}
	f.write("etc/subgid", "pi:100000:65536\nx:400000:65536\n")
	if n, ok := f.h.freeSubidStart(); !ok || n != 465536 {
		t.Errorf("start %d %v", n, ok)
	}
	f.write("etc/subuid", "bad line\n")
	if n, ok := f.h.freeSubidStart(); !ok || n != 465536 {
		t.Errorf("a line of another form is skipped: %d %v", n, ok)
	}
	f.write("etc/subuid", "x:-1:5\n")
	if _, ok := f.h.freeSubidStart(); ok {
		t.Error("a negative start is accepted")
	}
}

func TestEngineRemove(t *testing.T) {
	f := newEngineFake(t)
	f.write("var/lib/dpkg/status", engineStatusPodman+"Package: passt\nStatus: install ok installed\nVersion: 2025.01\n\n")
	if refusal, failed := f.h.engineRemove(context.Background(), podmanManaged); refusal != refusalNone || failed {
		t.Fatalf("%q %v", refusal, failed)
	}
	joined := strings.Join(f.calls, "\n")
	if !strings.Contains(joined, "--no-autoremove remove podman passt") || strings.Contains(joined, "purge") {
		t.Errorf("calls:\n%s", joined)
	}
	if !slices.Equal(f.phases, []string{"checking", "removing", "verifying"}) {
		t.Errorf("phases %v", f.phases)
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "/usr/sbin/userdel") {
			t.Errorf("the user is kept: %s", c)
		}
	}
}

func TestEngineRemoveCases(t *testing.T) {
	for name, c := range map[string]struct {
		setup   func(f *engineFake)
		pre     string
		want    string
		failed  bool
		changed bool
	}{
		"absent":     {func(f *engineFake) { f.write("var/lib/dpkg/status", cleanStatus) }, podmanManaged, refusalHostChanged, false, true},
		"other":      {func(f *engineFake) {}, preflightID("package", "podman", "foreign"), refusalHostChanged, false, true},
		"more goes":  {func(f *engineFake) { f.removeSim = "Remv podman [5]\nRemv bash [5]\n" }, podmanManaged, refusalNone, true, false},
		"not podman": {func(f *engineFake) { f.removeSim = "Remv passt [5]\n" }, podmanManaged, refusalNone, true, false},
		"stays":      {func(f *engineFake) { f.removeStatus = engineStatusPodman }, podmanManaged, refusalNone, true, false},
		"partial":    {func(f *engineFake) { f.removeExit = 100 }, podmanManaged, refusalPartial, false, false},
	} {
		f := newEngineFake(t)
		f.write("var/lib/dpkg/status", engineStatusPodman+"Package: passt\nStatus: install ok installed\nVersion: 2025.01\n\n")
		c.setup(f)
		if got, failed := f.h.engineRemove(context.Background(), c.pre); got != c.want || failed != c.failed {
			t.Errorf("%s: %q %v", name, got, failed)
		}
	}
}

func TestEngineRemoveDrifted(t *testing.T) {
	drifted := preflightID("package", "podman", "drifted")
	f := newEngineFake(t)
	f.write("var/lib/dpkg/status", "Package: passt\nStatus: install ok installed\nVersion: 2025.01\n\n")
	f.removeSim, f.removeStatus = "Remv passt [2025.01]\n", cleanStatus
	if refusal, failed := f.h.engineRemove(context.Background(), drifted); refusal != refusalNone || failed {
		t.Fatalf("left over: %q %v", refusal, failed)
	}
	if joined := strings.Join(f.calls, "\n"); !strings.Contains(joined, "--no-autoremove remove passt") {
		t.Errorf("calls:\n%s", joined)
	}
	f = newEngineFake(t)
	f.write("var/lib/dpkg/status", cleanStatus)
	if refusal, failed := f.h.engineRemove(context.Background(), drifted); refusal != refusalNone || failed || len(f.calls) != 0 {
		t.Errorf("nothing left: %q %v %v", refusal, failed, f.calls)
	}
}

func TestEngineRequest(t *testing.T) {
	dir := t.TempDir()
	writeReq := func(body string) request {
		t.Helper()
		reqDir := filepath.Join(dir, requestsIn)
		os.MkdirAll(reqDir, 0o700)
		os.MkdirAll(filepath.Join(dir, resultsOut), 0o700)
		_ = os.WriteFile(filepath.Join(reqDir, testCID+".json"), []byte(body), 0o600)
		r, err := findRequest(reqDir, filepath.Join(dir, resultsOut), "packages")
		if err != nil {
			return request{}
		}
		return r
	}
	good := `{"v":1,"op":"containers.engine_plan","class":"packages","correlation_id":"` + testCID + `","engine":"podman"}`
	if r := writeReq(good); r.Op != opEnginePlan || r.Engine != "podman" {
		t.Errorf("%+v", r)
	}
	for _, bad := range []string{
		`{"v":1,"op":"containers.engine_plan","class":"packages","correlation_id":"` + testCID + `"}`,
		`{"v":1,"op":"containers.engine_plan","class":"packages","correlation_id":"` + testCID + `","engine":"docker"}`,
		`{"v":1,"op":"tailscale.plan","class":"packages","correlation_id":"` + testCID + `","engine":"podman"}`,
		`{"v":1,"op":"containers.engine_install","class":"packages","correlation_id":"` + testCID + `","engine":"podman","preflight":"` + podmanAbsent + `"}`,
	} {
		os.RemoveAll(filepath.Join(dir, requestsIn))
		if r := writeReq(bad); r.Op != "" {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestEngineMemorySwitch(t *testing.T) {
	const line = "console=serial0,115200 root=PARTUUID=1 rootwait cgroup_disable=memory"
	setup := func(f *engineFake, cmd string) {
		f.write("var/lib/dpkg/status", engineStatusPodman)
		f.write("boot/firmware/cmdline.txt", cmd)
		f.write("sys/fs/cgroup/cgroup.controllers", "cpuset cpu io pids\n")
	}
	f := newEngineFake(t)
	setup(f, line+"\n")
	if got := f.h.engineMemorySwitch(context.Background(), podmanManaged); got != refusalNone {
		t.Fatalf("%q", got)
	}
	data, _ := os.ReadFile(filepath.Join(f.root, "boot/firmware/cmdline.txt"))
	if string(data) != line+" "+cmdlineTokens+"\n" {
		t.Errorf("file %q", data)
	}
	if b, _ := os.ReadFile(filepath.Join(f.root, "boot/firmware/cmdline.txt.oarfish-backup")); string(b) != line+"\n" {
		t.Errorf("backup %q", b)
	}
	if got := f.h.engineMemorySwitch(context.Background(), podmanManaged); got != refusalAlreadyInState {
		t.Errorf("twice: %q", got)
	}
	g := newEngineFake(t)
	setup(g, line+"\n")
	g.write("sys/fs/cgroup/cgroup.controllers", "cpuset memory pids\n")
	if got := g.h.engineMemorySwitch(context.Background(), podmanManaged); got != refusalAlreadyInState {
		t.Errorf("controller: %q", got)
	}
	h := newEngineFake(t)
	setup(h, "a\nb\n")
	if got := h.h.engineMemorySwitch(context.Background(), podmanManaged); got != refusalHostUnknown {
		t.Errorf("two lines: %q", got)
	}
	k := newEngineFake(t)
	setup(k, line+"\n")
	if got := k.h.engineMemorySwitch(context.Background(), preflightID("package", "podman", "foreign")); got != refusalHostChanged {
		t.Errorf("changed: %q", got)
	}
}
