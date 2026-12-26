package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	ownIndex   = `{"manifests":[{"digest":"sha256:DDDD","platform":{"architecture":"amd64","os":"linux"}},{"digest":"sha256:EEEE","platform":{"architecture":"arm64","os":"linux"}},{"digest":"sha256:DDDD","platform":{"architecture":"unknown","os":"unknown"}}]}`
	testSecret = "s3cret-Value-42"
	testToken  = "tok-Unique-9137"
)

// ownRig is a small hardware with an engine that remembers what it was told.
type ownRig struct {
	packageHost
	t     *testing.T
	calls []string
	ps    string
	fail  string // a command that contains it ends badly
	said  string // what the engine says when talk fails
	index string
	arch  string // of the downloaded image
	// seen are the contents of the short-lived files while the engine ran.
	seen []string
	pid  string
}

func newOwnRig(t *testing.T) *ownRig {
	t.Helper()
	root := t.TempDir()
	uid, gid := os.Geteuid(), os.Getegid()
	num := func(n int) string { return strings.TrimSpace(strings.Join(strings.Fields(jsonOf(n)), "")) }
	write := func(name, text string) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("/etc/passwd", engineUser+":x:"+num(uid)+":"+num(gid)+"::"+engineHome+":/bin/false\n")
	write("/proc/meminfo", "MemTotal: 4000000 kB\n")
	write("/proc/net/tcp", "  sl\n   0: 0100007F:1F91 00000000:0000 0A 0\n")
	write("/proc/net/tcp6", "  sl\n")
	write("/proc/net/udp", "  sl\n   0: 0100007F:1F92 00000000:0000 07 0\n")
	write("/proc/net/udp6", "  sl\n")
	write("/proc/77/net/tcp", "  sl\n   0: 00000000:0050 00000000:0000 0A 0\n")
	write("/sys/fs/cgroup/user.slice/user-"+num(uid)+".slice/user@"+num(uid)+".service/cgroup.controllers", "cpu memory pids\n")
	write("/proc/self/mountinfo", "30 1 8:1 / /mnt/daten rw - ext4 /dev/sda1 rw\n31 1 8:2 / /mnt/lesen rw - ext4 /dev/sdb1 ro\n32 1 0:9 / /mnt/netz rw - cifs //server/x rw\n33 30 8:3 / /mnt/daten/Musik/innen rw - ext4 /dev/sdc1 rw\n")
	for _, d := range []string{"/srv", "/run/user/" + num(uid), "/mnt/daten/Bilder/2024", "/mnt/daten/.trash/x", "/mnt/daten/oarfish-apps/pihole", "/mnt/daten/Musik/innen", "/mnt/lesen/a", "/mnt/netz/a", "/etc/ziel"} {
		if err := os.MkdirAll(root+d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(root+"/etc/ziel", root+"/mnt/daten/link"); err != nil {
		t.Fatal(err)
	}
	r := &ownRig{t: t, ps: "[]", index: digests(ownIndex), arch: "arm64", pid: "77"}
	r.packageHost = packageHost{root: root, stateDir: t.TempDir(), arch: "arm64", pause: time.Microsecond,
		free: func(string) (uint64, bool) { return 10 << 30, true }}
	r.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		out, _, code := r.answer(path, args)
		return []byte(out), code, nil
	}
	r.talk = func(_ context.Context, args []string, input string) ([]byte, []byte, int, error) {
		if input != "" {
			r.seen = append(r.seen, input)
		}
		out, said, code := r.answer(podmanTool, args)
		return []byte(out), []byte(said), code, nil
	}
	r.userRun = func(uint32, uint32) func(context.Context, string, []string) ([]byte, int, error) { return r.run }
	return r
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

func digests(s string) string {
	return strings.NewReplacer("DDDD", strings.Repeat("d", 64), "EEEE", strings.Repeat("e", 64), "FFFF", strings.Repeat("f", 64)).Replace(s)
}

func (r *ownRig) answer(path string, args []string) (string, string, int) {
	line := path + " " + strings.Join(args, " ")
	r.calls = append(r.calls, line)
	left, _ := filepath.Glob(r.root + "/run/user/*/" + passPrefix + "*")
	for _, f := range left {
		b, _ := os.ReadFile(f)
		r.seen = append(r.seen, string(b))
	}
	if r.fail != "" && strings.Contains(line, r.fail) {
		return "", r.said, 125
	}
	switch {
	case args[0] == "ps":
		return r.ps, "", 0
	case args[0] == "manifest":
		return r.index, "", 0
	case args[0] == "image" && args[1] == "inspect":
		return digests(`[{"Digest":"sha256:FFFF","Architecture":"` + r.arch + `","Config":{"Volumes":{"/var/lib/x":{}}}}]`), "", 0
	case args[0] == "inspect":
		return "true " + r.pid + " 0\n", "", 0
	case len(args) > 1 && args[1] == duTool:
		return "100\tx", "", 0
	}
	return "", "", 0
}

func ownSpec() *owncontainer.Spec {
	return &owncontainer.Spec{Name: "web", Image: "docker.io/library/nginx:latest", MemoryMB: 128, LogMB: 5, MinFreeGB: 2,
		Ports:   []owncontainer.Port{{Host: 8090, Inside: 80, Proto: "tcp"}},
		Folders: []owncontainer.Folder{{Inside: "/data"}, {Inside: "/bilder", Drive: "daten", Path: "Bilder/2024"}},
		Env:     []owncontainer.Var{{Name: "PASSWORD", Value: testSecret}}, Args: []string{"--privileged", "-v", "/:/host"}}
}

func (r *ownRig) plan(s *owncontainer.Spec) (string, *ownAnswerPlan) {
	return r.planOwn(context.Background(), s, r.deployFacts(deployChoice{}), time.Now())
}

func TestOwnPlanAndCreate(t *testing.T) {
	r := newOwnRig(t)
	refusal, p := r.plan(ownSpec())
	if refusal != refusalNone || p.Digest != digests("sha256:EEEE") || p.Folder != "/srv/oarfish-apps/own-web" {
		t.Fatalf("%q %+v", refusal, p)
	}
	if ran(r.calls, "pull") {
		t.Error("the check downloads")
	}
	if got := r.createOwn(context.Background(), p.ID, time.Now()); got != refusalNone {
		t.Fatalf("%q %v", got, r.calls)
	}
	i := slices.IndexFunc(r.calls, func(s string) bool { return strings.Contains(s, "run --detach") })
	line := r.calls[i]
	image := digests("docker.io/library/nginx@sha256:EEEE")
	before, after, found := strings.Cut(line, " "+image+" ")
	if !found || after != "--privileged -v /:/host" {
		t.Errorf("the arguments do not stand behind the image: %s", line)
	}
	for _, want := range []string{"--security-opt no-new-privileges", "--memory 128m", "--pids-limit 256", "--name oarfish-own-web",
		"--label oarfish.template= ", "--label oarfish.part= ", "--publish 8090:80/tcp", "--restart on-failure:5",
		"--volume /srv/oarfish-apps/own-web/data:/data", "--volume /mnt/daten/Bilder/2024:/bilder:ro", "--volume /srv/oarfish-apps/own-web/var-lib-x:/var/lib/x"} {
		if !strings.Contains(before+" ", want) {
			t.Errorf("%q is missing in %s", want, before)
		}
	}
	// ADR 0023 D2: none of it is ever there.
	for _, never := range []string{"--privileged", "--network", "--pid ", "--ipc", "--cap-add", "--device", "--userns", "docker.sock", "podman.sock", "unconfined", "--user"} {
		if strings.Contains(before, never) {
			t.Errorf("%q in %s", never, before)
		}
	}
	if ran(r.calls, testSecret) || !slices.Contains(r.seen, "PASSWORD="+testSecret+"\n") {
		t.Errorf("the value of a variable: %v %v", r.calls, r.seen)
	}
	if left, _ := filepath.Glob(r.root + "/run/user/*/*"); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
	if got := r.createOwn(context.Background(), p.ID, time.Now()); got != refusalPlanGone {
		t.Errorf("a plan ran twice: %q", got)
	}
	if rec, err := r.readOwn("web"); err != nil || rec.Image != image || rec.Step != stepDone {
		t.Errorf("%+v %v", rec, err)
	}
	info, err := os.Stat(filepath.Join(r.stateDir, ownRecordName("web")))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("record: %v %v", info, err)
	}
}

func TestOwnPlanRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*ownRig, *owncontainer.Spec)
		want   string
	}{
		"port in use":     {func(_ *ownRig, s *owncontainer.Spec) { s.Ports[0].Host = 0x1F91 }, refusalPortInUse},
		"udp port in use": {func(_ *ownRig, s *owncontainer.Spec) { s.Ports[0].Host, s.Ports[0].Proto = 0x1F92, "udp" }, refusalPortInUse},
		"port below 1024": {func(_ *ownRig, s *owncontainer.Spec) { s.Ports[0].Host = 443 }, refusalBadRequest},
		"system folder":   {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Path = "../../etc" }, refusalBadRequest},
		"whole drive":     {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Path = "" }, refusalBadRequest},
		"other app":       {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Path = "oarfish-apps/pihole" }, refusalBadRequest},
		"trash":           {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Path = ".trash/x" }, refusalBadRequest},
		"link":            {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Path = "link" }, refusalFolder},
		"behind a link":   {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Path = "link/x" }, refusalFolder},
		"no such folder":  {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Path = "Bilder/2025" }, refusalFolder},
		"drive missing":   {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Drive = "weg" }, refusalFolder},
		"network share":   {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Drive, s.Folders[1].Path = "netz", "a" }, refusalFolder},
		"write, read-only": {func(_ *ownRig, s *owncontainer.Spec) {
			s.Folders[1] = owncontainer.Folder{Inside: "/a", Drive: "lesen", Path: "a", Write: true}
		}, refusalFolder},
		"mount inside": {func(_ *ownRig, s *owncontainer.Spec) { s.Folders[1].Path = "Musik" }, refusalFolder},
		"not readable": {func(r *ownRig, _ *owncontainer.Spec) { r.fail = "test -r" }, refusalNotRead},
		"not writable": {func(r *ownRig, s *owncontainer.Spec) { r.fail, s.Folders[1].Write = "test -w", true }, refusalNotWritten},
		"name in use": {func(r *ownRig, _ *owncontainer.Spec) {
			r.ps = `[{"Id":"` + strings.Repeat("a", 64) + `","Names":["oarfish-own-web"],"State":"exited"}]`
		}, refusalExists},
		"more than there": {func(_ *ownRig, s *owncontainer.Spec) { s.MemoryMB = 4096 }, refusalSmall},
		"card full":       {func(r *ownRig, _ *owncontainer.Spec) { r.free = func(string) (uint64, bool) { return 1 << 30, true } }, refusalNoSpace},
		"wrong hardware":  {func(r *ownRig, _ *owncontainer.Spec) { r.packageHost.arch = "riscv64" }, refusalImageArch},
		"no such tag": {func(r *ownRig, _ *owncontainer.Spec) {
			r.fail, r.said = "manifest inspect", "reading manifest: manifest unknown"
		}, refusalImageMissing},
		"private": {func(r *ownRig, _ *owncontainer.Spec) {
			r.fail, r.said = "manifest inspect", "requested access to the resource is denied"
		}, refusalAuthRequired},
		"private at GitHub": {func(r *ownRig, _ *owncontainer.Spec) {
			r.fail, r.said = "manifest inspect", "invalid status code from registry 403 (Forbidden)"
		}, refusalAuthRequired},
		"too often": {func(r *ownRig, _ *owncontainer.Spec) {
			r.fail, r.said = "manifest inspect", "toomanyrequests: You have reached"
		}, refusalRateLimited},
		"no registry": {func(r *ownRig, _ *owncontainer.Spec) {
			r.fail, r.said = "manifest inspect", "dial tcp: lookup x: no such host"
		}, refusalNoRegistry},
		"bad certificate": {func(r *ownRig, _ *owncontainer.Spec) {
			r.fail, r.said = "manifest inspect", "tls: failed to verify certificate: x509"
		}, refusalRegistryTLS},
	} {
		r := newOwnRig(t)
		s := ownSpec()
		c.change(r, s)
		if got, p := r.plan(s); got != c.want || p != nil {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if plans, _ := filepath.Glob(filepath.Join(r.stateDir, appsDir, "plans", "*")); len(plans) != 0 {
			t.Errorf("%s: a plan was kept", name)
		}
	}
}

func TestOwnCreateCleansUp(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*ownRig)
		want   string
	}{
		"download":       {func(r *ownRig) { r.fail, r.said = "pull --quiet", "i/o timeout" }, refusalNoRegistry},
		"start":          {func(r *ownRig) { r.fail = "run --detach" }, refusalEngineFailed},
		"ends at once":   {func(r *ownRig) { r.fail = "inspect --type container" }, refusalStore},
		"wrong hardware": {func(r *ownRig) { r.arch = "amd64" }, refusalImageArch},
	} {
		r := newOwnRig(t)
		_, p := r.plan(ownSpec())
		c.change(r)
		if got := r.createOwn(context.Background(), p.ID, time.Now()); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
		if _, err := r.readOwn("web"); err == nil {
			t.Errorf("%s: a record is left", name)
		}
		if name != "download" && !ran(r.calls, "image rm") {
			t.Errorf("%s: the image stays", name)
		}
	}
	r := newOwnRig(t)
	_, p := r.plan(ownSpec())
	if got := r.createOwn(context.Background(), p.ID, time.Now().Add(time.Hour)); got != refusalPlanGone {
		t.Errorf("an old plan: %q", got)
	}
	if got := r.createOwn(context.Background(), "../../x", time.Now()); got != refusalPlanGone {
		t.Errorf("a path as id: %q", got)
	}
}

// Only a container that stays up is started again without an end.
func TestOwnRestartsOnlyWhatStaysUp(t *testing.T) {
	for _, boot := range []bool{true, false} {
		r, s := newOwnRig(t), ownSpec()
		s.Boot = boot
		_, p := r.plan(s)
		if got := r.createOwn(context.Background(), p.ID, time.Now()); got != refusalNone {
			t.Fatal(got)
		}
		if ran(r.calls, "run --detach") && ran(r.calls, "--restart always") != boot {
			t.Errorf("boot %v: %v", boot, r.calls)
		}
	}
	r, s := newOwnRig(t), ownSpec()
	s.Boot = true
	_, p := r.plan(s)
	r.fail = "inspect --type container"
	if got := r.createOwn(context.Background(), p.ID, time.Now()); got != refusalStore || ran(r.calls, "--restart always") {
		t.Errorf("%q %v", got, r.calls)
	}
}

// An image of one architecture has no list: it is looked at after the download.
func TestOwnImageWithoutAList(t *testing.T) {
	r := newOwnRig(t)
	r.fail, r.said = "manifest inspect", "Error: parsing manifest blob ..."
	refusal, p := r.plan(ownSpec())
	if refusal != refusalNone || p.Digest != "" {
		t.Fatalf("%q %+v", refusal, p)
	}
	if got := r.createOwn(context.Background(), p.ID, time.Now()); got != refusalNone {
		t.Fatalf("%q", got)
	}
	if rec, _ := r.readOwn("web"); rec == nil || rec.Image != digests("docker.io/library/nginx@sha256:FFFF") {
		t.Errorf("%+v", rec)
	}
}

func ownPS(name, label string) string {
	return `[{"Id":"` + strings.Repeat("a", 64) + `","Names":["` + name + `"],"Image":"x","State":"running","Labels":` + label + `,"Ports":[{"host_port":53000,"protocol":"udp"},{"host_port":8090,"protocol":"tcp"}]}]`
}

func (r *ownRig) made() {
	r.t.Helper()
	_, p := r.plan(ownSpec())
	if got := r.createOwn(context.Background(), p.ID, time.Now()); got != refusalNone {
		r.t.Fatal(got)
	}
	r.ps, r.calls = ownPS("oarfish-own-web", `{"oarfish.own":"web","oarfish.template":""}`), nil
}

func (r *ownRig) update() string {
	return r.updateContainer(context.Background(), strings.Repeat("a", 64), r.deployFacts(deployChoice{}))
}

func TestOwnUpdate(t *testing.T) {
	r := newOwnRig(t)
	r.made()
	if got := r.update(); got != refusalExists || ran(r.calls, "stop") || ran(r.calls, "pull") {
		t.Errorf("nothing new: %q %v", got, r.calls)
	}
	r.index = strings.ReplaceAll(r.index, "eeee", "abab")
	newer := strings.Repeat("ab", 32)
	if got := r.update(); got != refusalNone {
		t.Fatalf("%q %v", got, r.calls)
	}
	if rec, _ := r.readOwn("web"); rec == nil || !strings.HasSuffix(rec.Image, newer) || rec.Step != stepDone || rec.Spec.Env[0].Value != testSecret {
		t.Errorf("%+v", rec)
	}
	for _, c := range r.calls {
		if strings.Contains(c, "Bilder") && (strings.Contains(c, cpTool) || strings.Contains(c, rmTool)) {
			t.Errorf("an existing folder is touched: %s", c)
		}
	}
	if !ran(r.calls, cpTool+" -a -- /srv/oarfish-apps/own-web/data /srv/oarfish-apps/own-web/.before-update/data") {
		t.Errorf("no copy: %v", r.calls)
	}
}

func TestOwnUpdateGoesBack(t *testing.T) {
	r := newOwnRig(t)
	r.made()
	old, _ := r.readOwn("web")
	r.index = strings.ReplaceAll(r.index, "eeee", "abab")
	run := r.run
	r.run = func(ctx context.Context, path string, args []string) ([]byte, int, error) {
		if args[0] == "run" && strings.Contains(strings.Join(args, " "), "abab") {
			r.pid = "78" // nothing listens in the new one
		}
		return run(ctx, path, args)
	}
	if got := r.update(); got != refusalRolledBack {
		t.Fatalf("%q", got)
	}
	last := ""
	for _, c := range r.calls {
		if strings.Contains(c, "run --detach") {
			last = c
		}
	}
	if !strings.Contains(last, old.Image) || !ran(r.calls, cpTool+" -a -- /srv/oarfish-apps/own-web/.before-update/data /srv/oarfish-apps/own-web/data") {
		t.Errorf("not the old one: %s", last)
	}
	if rec, _ := r.readOwn("web"); rec == nil || rec.Image != old.Image || rec.Step != stepDone || rec.Next != nil {
		t.Errorf("%+v", rec)
	}
}

func TestOwnRecover(t *testing.T) {
	for _, step := range []string{stepCopying, stepRunning} {
		r := newOwnRig(t)
		r.made()
		rec, _ := r.readOwn("web")
		rec.Step, rec.Next = step, &rec.Spec
		if err := r.keepOwn(*rec); err != nil {
			t.Fatal(err)
		}
		r.recoverUpdates(context.Background())
		if ran(r.calls, "run --detach") != (step == stepRunning) || ran(r.calls, "start oarfish-own-web") != (step == stepCopying) {
			t.Errorf("%s: %v", step, r.calls)
		}
		if rec, _ := r.readOwn("web"); rec == nil || rec.Step != stepDone {
			t.Errorf("%s: %+v", step, rec)
		}
	}
}

func TestOwnRemoveKeepsFolders(t *testing.T) {
	r := newOwnRig(t)
	r.made()
	if got := r.removeContainer(context.Background(), strings.Repeat("a", 64)); got != refusalNone {
		t.Fatal(got)
	}
	if _, err := r.readOwn("web"); err == nil || ran(r.calls, rmTool) {
		t.Errorf("record %v calls %v", err, r.calls)
	}
	if _, err := os.Stat(r.root + "/srv/oarfish-apps/own-web/data"); err != nil {
		t.Error(err)
	}
}

// A row is an own container only when label and name say the same.
func TestOwnRow(t *testing.T) {
	for _, c := range []struct{ name, label, own string }{
		{"oarfish-own-web", `{"oarfish.own":"web"}`, "web"},
		{"other", `{"oarfish.own":"web"}`, ""},
		{"oarfish-own-web", `{}`, ""},
		{"oarfish-own-web", `{"oarfish.own":"web","oarfish.template":"pihole","oarfish.part":"pihole"}`, "web"},
	} {
		rows, err := parsePodman([]byte(ownPS(c.name, c.label)))
		if err != nil || len(rows) != 1 || rows[0].Own != c.own || rows[0].Template != "" || c.own != "" && rows[0].Port != 8090 {
			t.Errorf("%+v: %+v %v", c, rows, err)
		}
	}
}

// ---- registries -----------------------------------------------------------

func (r *ownRig) sign(e registryEntry) string {
	return r.registrySet(context.Background(), e, os.Geteuid(), os.Getegid())
}

func TestRegistrySet(t *testing.T) {
	r := newOwnRig(t)
	e := registryEntry{Registry: "ghcr.io", User: "someone", Token: testToken}
	r.fail, r.said = "login", "unauthorized: incorrect username or password"
	if got := r.sign(e); got != refusalLoginFailed {
		t.Errorf("%q", got)
	}
	if all, _ := r.registries(); len(all) != 0 {
		t.Error("a sign-in that does not work is kept")
	}
	r.fail = ""
	for _, token := range []string{"old", testToken} {
		e.Token = token
		if got := r.sign(e); got != refusalNone {
			t.Fatalf("%q", got)
		}
	}
	all, err := r.registries()
	if err != nil || len(all) != 1 {
		t.Fatalf("%v %v", all, err)
	}
	for name := range all {
		if info, err := os.Stat(filepath.Join(r.stateDir, registriesDir, name)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%v %v", info, err)
		}
	}
	// It is handed over for its own registry only.
	r.seen = nil
	if got := r.pull(context.Background(), "docker.io/library/nginx:latest", os.Geteuid(), os.Getegid()); got != refusalNone || len(r.seen) != 0 {
		t.Errorf("%q %v", got, r.seen)
	}
	if got := r.pull(context.Background(), "ghcr.io/a/b:1", os.Geteuid(), os.Getegid()); got != refusalNone || len(r.seen) != 1 || !strings.Contains(r.seen[0], `"ghcr.io"`) {
		t.Errorf("%q %v", got, r.seen)
	}
	if ran(r.calls, testToken) {
		t.Error("the token is in an argument")
	}
	// Nowhere but in its file.
	found := 0
	for _, dir := range []string{r.root, r.stateDir} {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if b, _ := os.ReadFile(p); bytes.Contains(b, []byte(testToken)) {
					found++
				}
			}
			return nil
		})
	}
	if found != 1 {
		t.Errorf("the token is in %d files", found)
	}
	for _, bad := range []registryEntry{{"127.0.0.1", "a", "b"}, {"ghcr.io", "a:b", "c"}, {"ghcr.io", "a", ""}, {"ghcr.io", "a", "b\nc"}, {"--x", "a", "b"}} {
		if got := r.sign(bad); got != refusalBadRequest {
			t.Errorf("%+v: %q", bad, got)
		}
	}
	for i := range maxRegistries {
		got := r.sign(registryEntry{Registry: string(rune('a'+i)) + ".example.org", User: "u", Token: "t"})
		if want := i == maxRegistries-1; (got == refusalFull) != want {
			t.Errorf("%d: %q", i, got)
		}
	}
}

func TestSweep(t *testing.T) {
	r := newOwnRig(t)
	left := r.path(passFolder(os.Geteuid())) + "/" + passPrefix + "left"
	if err := os.WriteFile(left, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.pull(context.Background(), "ghcr.io/a/b:1", os.Geteuid(), os.Getegid())
	if _, err := os.Stat(left); err == nil {
		t.Error("what a crash left is still there")
	}
}

// ---- the socket -----------------------------------------------------------

type duplex struct {
	io.Reader
	bytes.Buffer
}

func (d *duplex) Read(p []byte) (int, error) { return d.Reader.Read(p) }

func (r *ownRig) ask(op, in string) ownAnswer {
	d := &duplex{Reader: strings.NewReader(in)}
	ownRequest(r.packageHost, op, d, time.Now())
	var a ownAnswer
	if err := json.Unmarshal(d.Bytes(), &a); err != nil {
		r.t.Fatalf("%v: %q", err, d.String())
	}
	return a
}

func TestOwnRequest(t *testing.T) {
	r := newOwnRig(t)
	if os.Geteuid() == 0 {
		t.Skip("the engine's user is never root")
	}
	if a := r.ask(opOwnPlan, jsonOf(ownSpec())); a.Code != "success" || a.Plan == nil {
		t.Errorf("%+v", a)
	}
	for _, in := range []string{"", "[]", `{"name":"a","privileged":true}`, strings.Repeat("a", maxOwnInput+1)} {
		if a := r.ask(opOwnPlan, in); a.Code != refusalBadRequest {
			t.Errorf("%.40q: %+v", in, a)
		}
	}
}

func TestOwnFolders(t *testing.T) {
	r := newOwnRig(t)
	if a := r.ownFolders("", ""); strings.Join(a.Names, " ") != "daten lesen" {
		t.Errorf("%+v", a)
	}
	if a := r.ownFolders("daten", ""); strings.Join(a.Names, " ") != "Bilder Musik" {
		t.Errorf("%+v", a)
	}
	if a := r.ownFolders("daten", "Bilder"); strings.Join(a.Names, " ") != "2024" {
		t.Errorf("%+v", a)
	}
	for _, c := range [][2]string{{"daten", "link"}, {"daten", "../../etc"}, {"netz", ""}, {"weg", ""}, {"../etc", ""}} {
		if a := r.ownFolders(c[0], c[1]); a.Code != refusalFolder {
			t.Errorf("%v: %+v", c, a)
		}
	}
}

// After a good update the version before stays until a person goes back to it or
// deletes it.
func TestOwnPreviousVersion(t *testing.T) {
	for _, op := range []string{opContainersUpdateBack, opContainersUpdateForget} {
		r := newOwnRig(t)
		r.made()
		old, _ := r.readOwn("web")
		r.index = strings.ReplaceAll(r.index, "eeee", "abab")
		if got := r.update(); got != refusalNone {
			t.Fatalf("%q %v", got, r.calls)
		}
		rows, _, _ := r.listContainers(context.Background(), engineRef)
		if r.markPrevious(rows); len(rows) != 1 || !rows[0].Previous {
			t.Fatalf("not marked: %+v", rows)
		}
		now, _ := r.readOwn("web")
		r.calls = nil
		if got := r.previousStep(context.Background(), op, strings.Repeat("a", 64), r.deployFacts(deployChoice{})); got != refusalNone {
			t.Fatalf("%s: %q %v", op, got, r.calls)
		}
		stays, goes := old.Image, now.Image
		if op == opContainersUpdateForget {
			stays, goes = now.Image, old.Image
		}
		if rec, _ := r.readOwn("web"); rec == nil || rec.Image != stays || rec.Prev != nil || rec.Step != stepDone {
			t.Errorf("%s: %+v", op, rec)
		}
		if !ran(r.calls, "image rm "+goes) || !ran(r.calls, rmTool+" -rf --one-file-system -- /srv/oarfish-apps/own-web/.before-update") ||
			ran(r.calls, "run --detach") != (op == opContainersUpdateBack) {
			t.Errorf("%s: %v", op, r.calls)
		}
		for _, c := range r.calls {
			if strings.Contains(c, "Bilder") && (strings.Contains(c, cpTool) || strings.Contains(c, rmTool)) {
				t.Errorf("an existing folder is touched: %s", c)
			}
		}
	}
}

// What the engine says when an image does not come, as podman 5 words it.
func TestImageProblem(t *testing.T) {
	const image = "docker.io/library/x@sha256:0"
	for said, want := range map[string]string{
		"reading manifest 1 in docker.io/library/x: requested access to the resource is denied":           refusalAuthRequired,
		"Requesting bearer token: invalid status code from registry 403 (Forbidden)":                      refusalAuthRequired,
		"reading manifest sha256:0 in docker.io/library/x: manifest unknown":                              refusalImageMissing,
		`pinging container registry x: Get "https://x/v2/": dial tcp: lookup x on [::1]:53: no such host`: refusalNoRegistry,
		"reading blob sha256:0: read tcp a->b: read: connection reset by peer":                            refusalNoRegistry,
		"copying system image from manifest list: unexpected EOF":                                         refusalNoRegistry,
		"received unexpected HTTP status: 503 Service Unavailable":                                        refusalNoRegistry,
		"toomanyrequests: You have reached your unauthenticated pull rate limit":                          refusalRateLimited,
		"writing blob: storing blob to file: write /var/tmp/x: no space left on device":                   refusalNoSpace,
		"something nobody has seen": refusalDownload,
	} {
		if got := imageProblem([]byte(said), image); got != want {
			t.Errorf("%q: %q, want %q", said, got, want)
		}
	}
}
