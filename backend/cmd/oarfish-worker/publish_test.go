package main

// Class C: the worker side of publishing (ADR 0030 V1, V3, V4, V6, V7, V11;
// PUB1) against a fake engine and temporary directories. Throwaway values
// only; the base name is the example name of ADR 0030, no real value appears.

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// newPublishHost makes a worker host with a fake engine and a temporary
// root: /srv for the folders, /proc/meminfo for the memory, and a fake run
// that answers the engine's list and records every call.
func newPublishHost(t *testing.T, meminfo string, list string) (*packageHost, *[]string) {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{"/srv", "/proc", "/run/oarfish-broker/grants"} {
		if err := os.MkdirAll(root+d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(root+"/proc/meminfo", []byte(meminfo), 0o644); err != nil {
		t.Fatal(err)
	}
	calls := &[]string{}
	h := &packageHost{root: root, stateDir: root, pause: time.Millisecond, answersHTTP: func(context.Context, int, string) bool { return true }}
	h.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		*calls = append(*calls, path+" "+strings.Join(args, " "))
		if args[0] == "ps" {
			return []byte(list), 0, nil
		}
		return []byte("[]"), 0, nil
	}
	return h, calls
}

const publishTestMeminfo = "MemTotal:      512000 kB\nMemAvailable:   200000 kB\n"

// engineImageRef answers the form the engine lists a pinned image in (review
// PUB1, blocker 5): repository@sha256:... without the tag. Measured with
// Podman on the boards; the update check must match this form by digest.
func engineImageRef(pinned string) string {
	ref := pinned
	if i := strings.LastIndex(ref, "@"); i >= 0 {
		ref = ref[:i]
	}
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		ref = ref[:i] // drop the tag, keep a registry port
	}
	return ref + "@" + digestOf(pinned)
}

// The list of the engine with one running app and the two hidden containers,
// in the form the engine answers (images without the tag, review PUB1
// blocker 5).
func publishTestList(app string, port int) string {
	id := func(c string) string { return strings.Repeat(c, 64) }
	return `[
{"Id":"` + id("a") + `","Names":["oarfish-` + app + `"],"Image":"example.io/` + app + `:1","State":"running","Labels":{"oarfish.template":"` + app + `"},"Ports":[{"host_port":` + strconv.Itoa(port) + `,"protocol":"tcp"}]},
{"Id":"` + id("b") + `","Names":["` + publishProxyName + `"],"Image":"` + engineImageRef(publishProxyImage) + `","State":"running","Labels":{"` + publishLabel + `":"proxy"}},
{"Id":"` + id("c") + `","Names":["` + publishLoginName + `"],"Image":"` + engineImageRef(publishLoginImage) + `","State":"running","Labels":{"` + publishLabel + `":"login"}}
]`
}

// The configuration of V4 from the fixed template: the global block, the
// identity headers stripped on every name, the login, and one block per app
// with its login mode. A name is written only when the worker sees the
// container on its port (V11).
func TestRenderCaddyfile(t *testing.T) {
	rec := &publishRecord{Base: "home.example.org", User: "alice", Apps: []publishRecordApp{
		{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080},
		{App: "syncthing", Sub: "sync", Login: "app", Port: 8081},
		{App: "immich", Sub: "bilder", Login: "extra", Port: 8082},
	}}
	out := string(renderCaddyfile(rec, map[string]int{"jellyfin": 8080, "syncthing": 8081}))
	for _, want := range []string{
		"admin off", "http_port 8880", "https_port 8943", "protocols h1 h2",
		"(strip_identity) {", "request_header -Remote-User", "request_header -Remote-Groups",
		"auth.home.example.org {", "reverse_proxy 127.0.0.1:8478",
		"fotos.home.example.org {", "forward_auth 127.0.0.1:8478 {", "uri /api/auth/caddy",
		"copy_headers Remote-User Remote-Name Remote-Email Remote-Groups", "reverse_proxy 127.0.0.1:8080",
		"sync.home.example.org {", "reverse_proxy 127.0.0.1:8081",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// immich is not up: its name answers nothing (V11).
	if strings.Contains(out, "bilder.home.example.org") {
		t.Errorf("the name of a container that is not up is written:\n%s", out)
	}
	// No request carries a port: the ports come from the live list, and the
	// record's own port is not used when the live one differs (V11).
	out = string(renderCaddyfile(rec, map[string]int{"jellyfin": 8099}))
	if !strings.Contains(out, "reverse_proxy 127.0.0.1:8099") || strings.Contains(out, "127.0.0.1:8080") {
		t.Errorf("the live port is not used:\n%s", out)
	}
}

// The argv of the two hidden containers (V1, V2, V3 corrected, V11).
func TestPublishArgv(t *testing.T) {
	proxy := strings.Join(publishProxyArgs("/srv/oarfish-apps/publish"), " ")
	for _, want := range []string{
		"--name " + publishProxyName, "--network host", "--cap-drop ALL", "--cap-add net_bind_service",
		"--security-opt no-new-privileges", "--restart always", "--memory 128m", "--log-opt max-size=5mb",
		"--oom-score-adj 500", publishProxyImage,
	} {
		if !strings.Contains(proxy, want) {
			t.Errorf("proxy argv misses %q: %s", want, proxy)
		}
	}
	if strings.Contains(proxy, "--publish") {
		t.Errorf("the proxy with host networking publishes no port: %s", proxy)
	}
	login := strings.Join(publishLoginArgs("/srv/oarfish-apps/publish"), " ")
	for _, want := range []string{
		"--name " + publishLoginName, "--cap-drop ALL", "--cap-add net_bind_service",
		"--security-opt no-new-privileges", "--restart always", "--memory 96m",
		"--publish 127.0.0.1:8478:8478", "--env-file", publishLoginImage,
	} {
		if !strings.Contains(login, want) {
			t.Errorf("login argv misses %q: %s", want, login)
		}
	}
	if strings.Contains(login, "--network host") {
		t.Errorf("only the proxy gets host networking (V3): %s", login)
	}
	validate := strings.Join(publishValidateArgs("/srv/oarfish-apps/publish"), " ")
	// The image has no entrypoint (measured on the board in PUB1), so the
	// command names the caddy binary itself.
	if !strings.Contains(validate, "caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile") || !strings.Contains(validate, "--cap-add net_bind_service") {
		t.Errorf("validate argv: %s", validate)
	}
	// Both images are pinned by digest (V1).
	for _, image := range []string{publishProxyImage, publishLoginImage} {
		if !strings.Contains(image, "@sha256:") {
			t.Errorf("image not pinned by digest: %s", image)
		}
	}
}

// The environment of the login program (V4, V6).
func TestLoginEnv(t *testing.T) {
	env := loginEnv("home.example.org")
	for _, want := range []string{
		"TINYAUTH_SERVER_PORT=8478", "TINYAUTH_APPURL=https://auth.home.example.org",
		"TINYAUTH_LABELPROVIDER=none", "TINYAUTH_ANALYTICS_ENABLED=false",
		"TINYAUTH_AUTH_USERSFILE=/data/users.txt", "TINYAUTH_AUTH_SECURECOOKIE=true",
		"TINYAUTH_AUTH_SESSIONEXPIRY=604800", "TINYAUTH_AUTH_LOGINMAXRETRIES=5",
		"TINYAUTH_AUTH_LOGINTIMEOUT=300", "TINYAUTH_DATABASE_PATH=/data/tinyauth.db",
	} {
		if !strings.Contains(env, want) {
			t.Errorf("login env misses %q", want)
		}
	}
	// The login does not listen on the loopback of its own network only: the
	// host publishes 127.0.0.1, and no address inside narrows it wrongly.
	if strings.Contains(env, "TINYAUTH_SERVER_ADDRESS") {
		t.Errorf("the login env names an address: %s", env)
	}
}

// The setup of V4 and V6 with a fake engine: the folders, the users file with
// the bcrypt hash, the configuration, the two containers, the record, and the
// restart service of V11.
func TestPublishSetup(t *testing.T) {
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	req := request{Op: opPublishSetup, CorrelationID: strings.Repeat("a", 64),
		Publish: &publishRequest{Base: "home.example.org", User: "alice", Second: true}}
	// The password file of the fixed rule, written by the broker.
	pwPath := h.root + publishPWPath(req.CorrelationID)
	if err := os.MkdirAll(filepath.Dir(pwPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pwPath, []byte("a-throwaway-password-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	refusal, st := h.publishSetup(context.Background(), req, nil, on)
	if refusal != refusalNone {
		t.Fatalf("setup: %q (calls %v)", refusal, *calls)
	}
	if st == nil || !st.Setup || st.Provisioning == "" || !strings.HasPrefix(st.Provisioning, "otpauth://totp/alice?secret=") {
		t.Errorf("answer: %+v", st)
	}
	// The users file: one line, the bcrypt hash of the password, the secret
	// of the second factor; mode 0600, owned by the engine's user.
	users, err := os.ReadFile(h.root + "/srv/oarfish-apps/publish/login-data/users.txt")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(strings.TrimRight(string(users), "\n"), ":")
	if len(parts) != 3 || parts[0] != "alice" {
		t.Fatalf("users file: %q", users)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(parts[1]), []byte("a-throwaway-password-1")); err != nil {
		t.Errorf("the hash does not verify: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(parts[1]), []byte("wrong-password")); err == nil {
		t.Errorf("the hash verifies a wrong password")
	}
	if fi, err := os.Stat(h.root + "/srv/oarfish-apps/publish/login-data/users.txt"); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("users file mode: %v %v", fi, err)
	}
	// The password file is removed after reading (success case).
	if _, err := os.Stat(pwPath); !os.IsNotExist(err) {
		t.Errorf("the password file is still there: %v", err)
	}
	// The password is in no file the worker wrote but the users file hash.
	for _, f := range []string{"/srv/oarfish-apps/publish/login.env", "/srv/oarfish-apps/publish/Caddyfile"} {
		b, err := os.ReadFile(h.root + f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "a-throwaway-password-1") {
			t.Errorf("the password is in %s", f)
		}
	}
	// Both containers are started, the proxy with host networking, and the
	// restart service is enabled (V11: they come back after a reboot).
	joined := strings.Join(*calls, "\n")
	for _, want := range []string{"run --detach", publishProxyName, publishLoginName, "pull", "validate", "--user enable podman-restart.service"} {
		if !strings.Contains(joined, want) {
			t.Errorf("calls miss %q", want)
		}
	}
	// The record is kept, without the password.
	rec, err := h.readPublishRecord()
	if err != nil || rec == nil || rec.Base != "home.example.org" || rec.User != "alice" || !rec.Second {
		t.Errorf("record: %+v %v", rec, err)
	}
	raw, _ := os.ReadFile(filepath.Join(h.stateDir, publishRecordName))
	if strings.Contains(string(raw), "a-throwaway-password-1") || strings.Contains(string(raw), "$2") {
		t.Errorf("the record carries a secret: %s", raw)
	}
	// A second setup is refused (V7).
	if refusal, _ := h.publishSetup(context.Background(), req, rec, on); refusal != refusalPublishAlreadySetup {
		t.Errorf("second setup: %q", refusal)
	}
}

// The refusals of the setup and the way back of V11.
func TestPublishSetupRefusals(t *testing.T) {
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	mkreq := func() request {
		return request{Op: opPublishSetup, CorrelationID: strings.Repeat("b", 64),
			Publish: &publishRequest{Base: "home.example.org", User: "alice"}}
	}
	// Little memory: refused before anything is downloaded (V11).
	h, calls := newPublishHost(t, "MemTotal: 512000 kB\nMemAvailable: 100000 kB\n", "[]")
	if refusal, _ := h.publishSetup(context.Background(), mkreq(), nil, on); refusal != refusalPublishMemoryLow {
		t.Errorf("little memory: %q", refusal)
	}
	if slices.ContainsFunc(*calls, func(s string) bool { return strings.Contains(s, "pull") }) {
		t.Errorf("downloaded before the memory check: %v", *calls)
	}
	// No memory limit where the kernel offers none (V11, ADR 0019 finding 1).
	h, _ = newPublishHost(t, publishTestMeminfo, "[]")
	if refusal, _ := h.publishSetup(context.Background(), mkreq(), nil, deployHost{uid: os.Geteuid(), gid: os.Getegid()}); refusal != refusalNoMemoryLimit {
		t.Errorf("no memory limit: %q", refusal)
	}
	// No password file: refused, and nothing is left behind.
	h, calls = newPublishHost(t, publishTestMeminfo, "[]")
	if refusal, _ := h.publishSetup(context.Background(), mkreq(), nil, on); refusal != refusalPublishFailed {
		t.Errorf("no password file: %q", refusal)
	}
	if _, err := h.readPublishRecord(); err != nil {
		t.Errorf("record after refusal: %v", err)
	} else if rec, _ := h.readPublishRecord(); rec != nil {
		t.Errorf("a record was written on refusal")
	}
	// A failed validation puts the old file back and starts no proxy (V11).
	h, calls = newPublishHost(t, publishTestMeminfo, "[]")
	h.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		*calls = append(*calls, path+" "+strings.Join(args, " "))
		if args[0] == "ps" {
			return []byte("[]"), 0, nil
		}
		if slices.Contains(args, "validate") {
			return nil, 1, nil // the configuration is refused
		}
		return []byte("[]"), 0, nil
	}
	req := mkreq()
	pwPath := h.root + publishPWPath(req.CorrelationID)
	if err := os.MkdirAll(filepath.Dir(pwPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pwPath, []byte("a-throwaway-password-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if refusal, _ := h.publishSetup(context.Background(), req, nil, on); refusal != refusalPublishFailed {
		t.Errorf("failed validation: %q", refusal)
	}
	if slices.ContainsFunc(*calls, func(s string) bool {
		return strings.Contains(s, publishProxyName) && strings.Contains(s, "run --detach")
	}) {
		t.Errorf("the proxy was started with an unvalidated configuration: %v", *calls)
	}
	if rec, _ := h.readPublishRecord(); rec != nil {
		t.Errorf("a record was written on failed validation")
	}
	// The password file is removed on the error case too.
	if _, err := os.Stat(pwPath); !os.IsNotExist(err) {
		t.Errorf("error case: the password file is still there: %v", err)
	}
}

// The password file is removed in every case (owner, 2026-12-29): success,
// error, crash and reboot. The worker removes it after reading; the broker
// removes it after the worker's end and sweeps stale files; the directory is
// a tmpfs, so a reboot leaves nothing.
func TestPublishPasswordFileCases(t *testing.T) {
	// The fixed rule names the memory-backed grants directory.
	if publishPWDir != "/run/oarfish-broker/grants" || !strings.HasPrefix(publishPWDir, "/run/") {
		t.Fatalf("the password file is not on memory-backed storage: %q", publishPWDir)
	}
	h, _ := newPublishHost(t, publishTestMeminfo, "[]")
	cid := strings.Repeat("c", 64)
	path := h.root + publishPWPath(cid)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	// Success and error: readPublishPassword removes the file in both cases.
	if err := os.WriteFile(path, []byte("a-throwaway-password-1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pw, err := h.readPublishPassword(cid); err != nil || pw != "a-throwaway-password-1" {
		t.Errorf("read: %q %v", pw, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("success: still there: %v", err)
	}
	if err := os.WriteFile(path, []byte("bad\nline\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.readPublishPassword(cid); err == nil {
		t.Errorf("a line end in the file was accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("error: still there: %v", err)
	}
	// Crash: a file left behind is gone after a reboot, because the directory
	// is a tmpfs; until then the broker's sweep removes it (tested there).
	// Here: a missing file after a reboot is an error, not a panic.
	if _, err := h.readPublishPassword(strings.Repeat("d", 64)); err == nil {
		t.Errorf("a missing file after a reboot was accepted")
	}
}

// The refusals of publish.add, .change and .remove (V5, V7).
func TestPublishAddChangeRemoveRefusals(t *testing.T) {
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	ctx := context.Background()
	// Not set up.
	h, _ := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	req := request{Publish: &publishRequest{App: "jellyfin", Sub: "fotos", Login: "extra"}}
	if got := h.publishAdd(ctx, req, nil, on); got != refusalPublishNotSetup {
		t.Errorf("add without setup: %q", got)
	}
	if got := h.publishChange(ctx, req, nil, on); got != refusalPublishNotSetup {
		t.Errorf("change without setup: %q", got)
	}
	if got := h.publishRemove(ctx, req, nil, on); got != refusalPublishNotSetup {
		t.Errorf("remove without setup: %q", got)
	}
	rec := &publishRecord{Base: "home.example.org", User: "alice", Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	// The name is taken: the same sub-name, the same app, or "auth".
	for name, p := range map[string]*publishRequest{
		"same sub":    {App: "immich", Sub: "fotos", Login: "extra"},
		"same app":    {App: "jellyfin", Sub: "andere", Login: "app"},
		"sub auth":    {App: "immich", Sub: "auth", Login: "extra"},
		"unknown app": {App: "nextcloud", Sub: "cloud", Login: "extra"},
	} {
		if got := h.publishAdd(ctx, request{Publish: p}, rec, on); got == refusalNone {
			t.Errorf("%s: accepted", name)
		}
	}
	// An app whose container is not running is not published (V11). The
	// record of this case has no apps yet, so the name is free and the
	// refusal comes from the missing container.
	h2, _ := newPublishHost(t, publishTestMeminfo, `[]`)
	fresh := &publishRecord{Base: "home.example.org", User: "alice"}
	if err := h2.writePublishRecord(fresh); err != nil {
		t.Fatal(err)
	}
	if got := h2.publishAdd(ctx, request{Publish: &publishRequest{App: "jellyfin", Sub: "fotos2", Login: "extra"}}, fresh, on); got != refusalPublishAppUnknown {
		t.Errorf("app without container: %q", got)
	}
	// Change and remove of an app that is not published.
	if got := h.publishChange(ctx, request{Publish: &publishRequest{App: "immich", Login: "app"}}, rec, on); got != refusalPublishNotPublished {
		t.Errorf("change of an unpublished app: %q", got)
	}
	if got := h.publishRemove(ctx, request{Publish: &publishRequest{App: "immich"}}, rec, on); got != refusalPublishNotPublished {
		t.Errorf("remove of an unpublished app: %q", got)
	}
}

// "Off" removes the two containers and keeps settings, certificates and
// accounts (V7, V11): no reboot brings them back, because they are removed,
// not stopped.
func TestPublishOff(t *testing.T) {
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	rec := &publishRecord{Base: "home.example.org", User: "alice", Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	if got := h.publishOff(context.Background(), rec); got != refusalNone {
		t.Fatalf("off: %q", got)
	}
	joined := strings.Join(*calls, "\n")
	for _, name := range []string{publishProxyName, publishLoginName} {
		if !strings.Contains(joined, "rm --force --ignore "+name) {
			t.Errorf("off does not remove %s: %v", name, *calls)
		}
	}
	if strings.Contains(joined, " stop ") {
		t.Errorf("off stops instead of removing (a reboot would bring them back): %v", *calls)
	}
	// The record stays and says off (review PUB1, blocker 1): while off,
	// nothing starts either container and no name comes back.
	if got, _ := h.readPublishRecord(); got == nil {
		t.Errorf("off removed the record")
	} else if !got.Off {
		t.Errorf("off did not mark the record off: %+v", got)
	}
	// Nothing set up: the containers are still removed (leftovers of an
	// interrupted setup, review PUB1 blockers 4 and 8), without a refusal.
	h2, calls2 := newPublishHost(t, publishTestMeminfo, "[]")
	if got := h2.publishOff(context.Background(), nil); got != refusalNone {
		t.Errorf("off without setup: %q", got)
	}
	joined2 := strings.Join(*calls2, "\n")
	for _, name := range []string{publishProxyName, publishLoginName} {
		if !strings.Contains(joined2, "rm --force --ignore "+name) {
			t.Errorf("off without setup does not remove %s: %v", name, *calls2)
		}
	}
}

// "Unlock" stops and starts the login program, never restarts it (V6, V11):
// the lock is gone and the sessions stay.
func TestPublishUnlock(t *testing.T) {
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	rec := &publishRecord{Base: "home.example.org", User: "alice"}
	if got := h.publishUnlock(context.Background(), rec, on); got != refusalNone {
		t.Fatalf("unlock: %q (calls %v)", got, *calls)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "stop "+publishLoginName) || !strings.Contains(joined, "run --detach") {
		t.Errorf("unlock does not stop and start: %v", *calls)
	}
	// V11 forbids "podman restart": no call may have restart as its
	// subcommand (the run argv carries --restart always, which is fine).
	for _, call := range *calls {
		f := strings.Fields(call)
		if len(f) > 1 && f[1] == "restart" {
			t.Errorf("unlock restarts (V11 forbids podman restart): %v", *calls)
		}
	}
	if got := h.publishUnlock(context.Background(), nil, on); got != refusalPublishNotSetup {
		t.Errorf("unlock without setup: %q", got)
	}
}

// The update check of V11: the status compares the running images with the
// ones this version names, and the update replaces them with a way back.
func TestPublishUpdateCheck(t *testing.T) {
	// The engine lists the pinned image without the tag (review PUB1,
	// blocker 5); an old image carries a different digest.
	oldProxy := "example.io/caddy@sha256:" + strings.Repeat("0", 64)
	old := strings.Replace(publishTestList("jellyfin", 8080), engineImageRef(publishProxyImage), oldProxy, 1)
	h, _ := newPublishHost(t, publishTestMeminfo, old)
	rec := &publishRecord{Base: "home.example.org", User: "alice"}
	refusal, st := h.publishStatus(context.Background(), rec)
	if refusal != refusalNone || st == nil {
		t.Fatalf("status: %q", refusal)
	}
	if !st.Proxy.Running || st.Proxy.Pinned {
		t.Errorf("the update check does not see the old proxy image: %+v", st.Proxy)
	}
	if !st.Login.Running || !st.Login.Pinned {
		t.Errorf("the login check: %+v", st.Login)
	}
	// The update replaces the old image and checks (V11).
	h2, calls := newPublishHost(t, publishTestMeminfo, old)
	if got := h2.publishUpdate(context.Background(), rec, deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true}); got != refusalNone {
		t.Fatalf("update: %q (calls %v)", got, *calls)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "pull") || !strings.Contains(joined, "rm --force "+publishProxyName) {
		t.Errorf("update does not download and replace: %v", *calls)
	}
	// A failed start goes back to the old image (V11).
	h3, calls3 := newPublishHost(t, publishTestMeminfo, old)
	h3.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		*calls3 = append(*calls3, path+" "+strings.Join(args, " "))
		if args[0] == "ps" {
			return []byte(old), 0, nil
		}
		if args[0] == "run" && slices.Contains(args, publishProxyImage) {
			return nil, 1, nil // the new proxy does not start
		}
		return []byte("[]"), 0, nil
	}
	h3.answersHTTP = func(context.Context, int, string) bool { return false }
	if got := h3.publishUpdate(context.Background(), rec, deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true}); got != refusalPublishFailed {
		t.Errorf("failed update: %q", got)
	}
	if !slices.ContainsFunc(*calls3, func(s string) bool {
		return strings.Contains(s, oldProxy) && strings.Contains(s, "run --detach")
	}) {
		t.Errorf("the update does not go back to the old image: %v", *calls3)
	}
	// Pinned images (same digest, engine form without the tag) are not
	// replaced (review PUB1, blocker 5): the update only downloads.
	h4, calls4 := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	if got := h4.publishUpdate(context.Background(), rec, deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true}); got != refusalNone {
		t.Fatalf("update of pinned images: %q (calls %v)", got, *calls4)
	}
	joined4 := strings.Join(*calls4, "\n")
	if !strings.Contains(joined4, "pull") {
		t.Errorf("the update does not download first: %v", *calls4)
	}
	if strings.Contains(joined4, "rm --force "+publishProxyName) || strings.Contains(joined4, "rm --force "+publishLoginName) {
		t.Errorf("the update replaces pinned images: %v", *calls4)
	}
}

// The two hidden containers are not apps (V1): they are not in the list, and
// the lifecycle and removal operations refuse them.
func TestPublishHiddenFromApps(t *testing.T) {
	list := publishTestList("jellyfin", 8080)
	h, _ := newPublishHost(t, publishTestMeminfo, list)
	rows, _, refusal := h.listContainers(context.Background(), engineRef)
	if refusal != refusalNone {
		t.Fatal(refusal)
	}
	// The list itself still sees them (the filter is on the answer); the
	// answer of containers.list does not.
	if len(rows) != 3 {
		t.Fatalf("rows: %d", len(rows))
	}
	proxyID := strings.Repeat("b", 64)
	if got := h.controlContainer(context.Background(), engineRef, "stop", proxyID); got != refusalContainerGone {
		t.Errorf("stop of the proxy: %q", got)
	}
	if got := h.controlContainer(context.Background(), engineRef, "start", proxyID); got != refusalContainerGone {
		t.Errorf("start of the proxy: %q", got)
	}
	if got := h.removeContainer(context.Background(), proxyID); got != refusalContainerGone {
		t.Errorf("remove of the proxy: %q", got)
	}
	// The filter of the answer.
	filtered := slices.DeleteFunc(rows, isPublishRow)
	if len(filtered) != 1 || filtered[0].Template != "jellyfin" {
		t.Errorf("filtered: %+v", filtered)
	}
}

// A name follows its app, not a port number (V11): before a change of the
// container the name goes out of the proxy first; after it the configuration
// is written again from the live state; a removed app loses its binding; a
// port of a published app is not handed to another one.
func TestPublishNameFollowsApp(t *testing.T) {
	ctx := context.Background()
	list := publishTestList("jellyfin", 8080)
	h, calls := newPublishHost(t, publishTestMeminfo, list)
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	rec := &publishRecord{Base: "home.example.org", User: "alice", Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	appID := strings.Repeat("a", 64)
	// Before a stop the name goes out first.
	h.publishBeforeChange(ctx, appID, false, on)
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "validate") {
		t.Errorf("the name was not taken out before the change: %v", *calls)
	}
	caddy, err := os.ReadFile(h.root + "/srv/oarfish-apps/publish/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(caddy), "fotos.home.example.org") {
		t.Errorf("the name is still in the configuration before the stop:\n%s", caddy)
	}
	// The binding stays (a start brings the name back).
	if got, _ := h.readPublishRecord(); got == nil || len(got.Apps) != 1 {
		t.Errorf("the binding is gone after a stop: %+v", got)
	}
	// After the change the configuration is written again from the live state.
	*calls = nil
	h.syncPublish(ctx, on)
	caddy, _ = os.ReadFile(h.root + "/srv/oarfish-apps/publish/Caddyfile")
	if !strings.Contains(string(caddy), "fotos.home.example.org") {
		t.Errorf("the name did not come back with the running container:\n%s", caddy)
	}
	// A removed app loses its binding.
	h.publishBeforeChange(ctx, appID, true, on)
	if got, _ := h.readPublishRecord(); got == nil || len(got.Apps) != 0 {
		t.Errorf("the binding of a removed app stays: %+v", got)
	}
	// A port of a published app is not handed to another one.
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	if !h.publishPortHeld(8080) {
		t.Errorf("the port of a published app is not held")
	}
	if h.publishPortHeld(8081) {
		t.Errorf("a free port is held")
	}
}

// The record round trip and hostile records.
func TestPublishRecord(t *testing.T) {
	h, _ := newPublishHost(t, publishTestMeminfo, "[]")
	if rec, err := h.readPublishRecord(); err != nil || rec != nil {
		t.Errorf("empty: %+v %v", rec, err)
	}
	rec := &publishRecord{Base: "home.example.org", User: "alice", Second: true,
		Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	got, err := h.readPublishRecord()
	if err != nil || got == nil || got.Base != rec.Base || len(got.Apps) != 1 || got.Apps[0].Port != 8080 {
		t.Errorf("round trip: %+v %v", got, err)
	}
	for name, bad := range map[string]string{
		"no base":      `{"base":"","user":"alice","second":false,"apps":[]}`,
		"sub auth":     `{"base":"home.example.org","user":"alice","second":false,"apps":[{"app":"jellyfin","sub":"auth","login":"extra","port":8080}]}`,
		"port outside": `{"base":"home.example.org","user":"alice","second":false,"apps":[{"app":"jellyfin","sub":"fotos","login":"extra","port":80}]}`,
		"bad login":    `{"base":"home.example.org","user":"alice","second":false,"apps":[{"app":"jellyfin","sub":"fotos","login":"both","port":8080}]}`,
		"duplicate":    `{"base":"home.example.org","user":"alice","second":false,"apps":[{"app":"jellyfin","sub":"fotos","login":"extra","port":8080},{"app":"immich","sub":"fotos","login":"app","port":8081}]}`,
	} {
		if err := os.WriteFile(filepath.Join(h.stateDir, publishRecordName), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := h.readPublishRecord(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// review PUB1, blocker 1: after off, no path starts either container and no
// name comes back; the record says off.
func TestPublishOffStaysOff(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	rec := &publishRecord{Base: "home.example.org", User: "alice", Off: true,
		Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	// An app container change (start, stop, remove) re-renders nothing.
	h.syncPublish(ctx, on)
	h.publishBeforeChange(ctx, strings.Repeat("a", 64), false, on)
	for _, c := range *calls {
		if strings.Contains(c, "run --detach") || strings.Contains(c, "validate") {
			t.Errorf("while off a container is started: %v", *calls)
		}
	}
	// The changing operations refuse while off.
	for name, got := range map[string]string{
		"add":    h.publishAdd(ctx, request{Publish: &publishRequest{App: "immich", Sub: "bilder", Login: "extra"}}, rec, on),
		"change": h.publishChange(ctx, request{Publish: &publishRequest{App: "jellyfin", Login: "app"}}, rec, on),
		"remove": h.publishRemove(ctx, request{Publish: &publishRequest{App: "jellyfin"}}, rec, on),
		"unlock": h.publishUnlock(ctx, rec, on),
		"update": h.publishUpdate(ctx, rec, on),
	} {
		if got != refusalPublishOff {
			t.Errorf("%s while off: %q, want %q", name, got, refusalPublishOff)
		}
	}
	// The status says off.
	refusal, st := h.publishStatus(ctx, rec)
	if refusal != refusalNone || st == nil || !st.Off || !st.Setup {
		t.Errorf("status while off: %q %+v", refusal, st)
	}
	// A removed app loses its binding in the record, and still nothing starts.
	*calls = nil
	h.publishBeforeChange(ctx, strings.Repeat("a", 64), true, on)
	if got, _ := h.readPublishRecord(); got == nil || len(got.Apps) != 0 {
		t.Errorf("the binding of a removed app stays while off: %+v", got)
	}
	for _, c := range *calls {
		if strings.Contains(c, "run --detach") || strings.Contains(c, "validate") {
			t.Errorf("while off a container is started by a removal: %v", *calls)
		}
	}
}

// review PUB1, blocker 1: publish.on switches publishing on again from the
// kept record, and is idempotent.
func TestPublishOn(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	rec := &publishRecord{Base: "home.example.org", User: "alice", Off: true,
		Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	if got := h.publishOn(ctx, rec, on); got != refusalNone {
		t.Fatalf("on: %q (calls %v)", got, *calls)
	}
	joined := strings.Join(*calls, "\n")
	for _, want := range []string{"rm --force --ignore " + publishLoginName, "run --detach", "validate", "systemctl --user enable"} {
		if !strings.Contains(joined, want) {
			t.Errorf("on misses %q: %v", want, *calls)
		}
	}
	if got, _ := h.readPublishRecord(); got == nil || got.Off {
		t.Errorf("on did not clear the off flag: %+v", got)
	}
	// The name comes back from the live state.
	caddy, err := os.ReadFile(h.root + "/srv/oarfish-apps/publish/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(caddy), "fotos.home.example.org") {
		t.Errorf("on did not bring the name back:\n%s", caddy)
	}
	// Called again, it answers success again with the same end state.
	*calls = nil
	if got := h.publishOn(ctx, rec, on); got != refusalNone {
		t.Errorf("on again: %q", got)
	}
	// Without a setup there is nothing to switch on.
	h2, _ := newPublishHost(t, publishTestMeminfo, "[]")
	if got := h2.publishOn(ctx, nil, on); got != refusalPublishNotSetup {
		t.Errorf("on without setup: %q", got)
	}
}

// review PUB1, blocker 8: off works even when the record cannot be read.
func TestPublishOffUnreadableRecord(t *testing.T) {
	ctx := context.Background()
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	if err := os.MkdirAll(filepath.Join(h.stateDir, "apps"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.stateDir, publishRecordName), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.readPublishRecord(); err == nil {
		t.Fatal("the corrupt record was read")
	}
	if got := h.publishOff(ctx, nil); got != refusalNone {
		t.Fatalf("off with an unreadable record: %q", got)
	}
	joined := strings.Join(*calls, "\n")
	for _, name := range []string{publishProxyName, publishLoginName} {
		if !strings.Contains(joined, "rm --force --ignore "+name) {
			t.Errorf("off with an unreadable record does not remove %s: %v", name, *calls)
		}
	}
}

// review PUB1, blocker 8: the status answers the live components when the
// record cannot be read, and guesses nothing.
func TestPublishStatusNoRecord(t *testing.T) {
	h, _ := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	refusal, st := h.publishStatusNoRecord(context.Background())
	if refusal != refusalNone || st == nil {
		t.Fatalf("status without record: %q", refusal)
	}
	if st.Setup || st.Base != "" || st.User != "" || len(st.Apps) != 0 {
		t.Errorf("the status guesses a setup: %+v", st)
	}
	if !st.Proxy.Running || !st.Proxy.Pinned || !st.Login.Running || !st.Login.Pinned {
		t.Errorf("the live components are missing: %+v", st)
	}
}

// review PUB1, blocker 7: the new configuration is validated BEFORE the
// swap; a failed validate leaves the old file untouched and stops nothing.
// Blocker 3: the file is written for the engine's user (privateFile), mode
// 0600 — a root-owned file would be unreadable for the rootless container.
func TestApplyValidatesBeforeSwap(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	folder := "/srv/oarfish-apps/publish"
	mk := func(t *testing.T) (*packageHost, *[]string) {
		h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
		if err := os.MkdirAll(h.root+folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(h.root+folder+"/Caddyfile", []byte("old\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return h, calls
	}
	// A failing validate: the old file stays, nothing is stopped.
	h, calls := mk(t)
	h.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		*calls = append(*calls, path+" "+strings.Join(args, " "))
		if args[0] == "ps" {
			return []byte(publishTestList("jellyfin", 8080)), 0, nil
		}
		if slices.Contains(args, "validate") {
			return nil, 1, nil
		}
		return []byte("[]"), 0, nil
	}
	if got := h.applyCaddyfile(ctx, folder, []byte("new\n"), on, true); got != refusalPublishFailed {
		t.Fatalf("apply with a failing validate: %q", got)
	}
	b, err := os.ReadFile(h.root + folder + "/Caddyfile")
	if err != nil || string(b) != "old\n" {
		t.Errorf("the old file was touched: %q %v", b, err)
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "validate") {
		t.Errorf("no validate happened: %v", *calls)
	}
	if !strings.Contains(joined, "Caddyfile.new:/etc/caddy/Caddyfile:ro") {
		t.Errorf("the validate does not check the new file: %v", *calls)
	}
	if strings.Contains(joined, "stop "+publishProxyName) {
		t.Errorf("the proxy was stopped although the validate failed: %v", *calls)
	}
	if _, err := os.Stat(h.root + folder + "/Caddyfile.new"); !os.IsNotExist(err) {
		t.Errorf("the new file was left behind: %v", err)
	}
	// A passing validate: validate before stop, swap, then start; the file
	// belongs to the engine's user with mode 0600.
	h2, calls2 := mk(t)
	if got := h2.applyCaddyfile(ctx, folder, []byte("new\n"), on, true); got != refusalNone {
		t.Fatalf("apply: %q (calls %v)", got, *calls2)
	}
	joined2 := strings.Join(*calls2, "\n")
	vi := strings.Index(joined2, "validate")
	st := strings.Index(joined2, "stop "+publishProxyName)
	if vi < 0 || st < 0 || vi > st {
		t.Errorf("the validate did not happen before the stop: %v", *calls2)
	}
	fi, err := os.Stat(h2.root + folder + "/Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("the configuration mode: %v", fi.Mode().Perm())
	}
	if b, _ := os.ReadFile(h2.root + folder + "/Caddyfile"); string(b) != "new\n" {
		t.Errorf("the new file was not swapped in: %q", b)
	}
}

// review PUB1, blocker 4: the login container is removed before the run —
// the engine refuses a run whose name is already in use.
func TestUnlockRemovesBeforeRun(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	rec := &publishRecord{Base: "home.example.org", User: "alice"}
	if got := h.publishUnlock(ctx, rec, on); got != refusalNone {
		t.Fatalf("unlock: %q (calls %v)", got, *calls)
	}
	joined := strings.Join(*calls, "\n")
	stop := strings.Index(joined, "stop "+publishLoginName)
	rm := strings.Index(joined, "rm --force --ignore "+publishLoginName)
	run := strings.Index(joined, "run --detach")
	if stop < 0 || rm < 0 || run < 0 || !(stop < rm && rm < run) {
		t.Errorf("unlock does not remove before the run: %v", *calls)
	}
}

// review PUB1, blocker 4: a setup removes a leftover login container before
// its run (an interrupted setup must not block the next one).
func TestSetupRemovesLeftoverLogin(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	req := request{Op: opPublishSetup, CorrelationID: strings.Repeat("b", 64),
		Publish: &publishRequest{Base: "home.example.org", User: "alice"}}
	pwPath := h.root + publishPWPath(req.CorrelationID)
	if err := os.MkdirAll(filepath.Dir(pwPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pwPath, []byte("a-throwaway-password-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if refusal, _ := h.publishSetup(ctx, req, nil, on); refusal != refusalNone {
		t.Fatalf("setup: %q (calls %v)", refusal, *calls)
	}
	joined := strings.Join(*calls, "\n")
	rm := strings.Index(joined, "rm --force --ignore "+publishLoginName)
	run := strings.Index(joined, "run --detach")
	if rm < 0 || run < 0 || rm > run {
		t.Errorf("the setup does not remove a leftover login before its run: %v", *calls)
	}
}

// failValidate makes every validate of the host fail (review PUB1,
// blocker 2): the apply cannot succeed.
func failValidate(h *packageHost, calls *[]string, list string) {
	h.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		*calls = append(*calls, path+" "+strings.Join(args, " "))
		if args[0] == "ps" {
			return []byte(list), 0, nil
		}
		if slices.Contains(args, "validate") {
			return nil, 1, nil
		}
		return []byte("[]"), 0, nil
	}
}

// review PUB1, blocker 2: a remove whose apply fails removes the proxy
// instead of keeping the name served; the new record (without the app)
// stays.
func TestFailClosedRemove(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	list := publishTestList("jellyfin", 8080)
	h, calls := newPublishHost(t, publishTestMeminfo, list)
	failValidate(h, calls, list)
	rec := &publishRecord{Base: "home.example.org", User: "alice",
		Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	if got := h.publishRemove(ctx, request{Publish: &publishRequest{App: "jellyfin"}}, rec, on); got == refusalNone {
		t.Fatal("the remove succeeded although the validate failed")
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "rm --force --ignore "+publishProxyName) {
		t.Errorf("the remove did not fail closed: %v", *calls)
	}
	if got, _ := h.readPublishRecord(); got == nil || len(got.Apps) != 0 {
		t.Errorf("the record went back instead of staying without the app: %+v", got)
	}
}

// review PUB1, blocker 2: a container change whose name-taking apply fails
// removes the proxy.
func TestFailClosedBeforeChange(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	list := publishTestList("jellyfin", 8080)
	h, calls := newPublishHost(t, publishTestMeminfo, list)
	failValidate(h, calls, list)
	rec := &publishRecord{Base: "home.example.org", User: "alice",
		Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	h.publishBeforeChange(ctx, strings.Repeat("a", 64), false, on)
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "rm --force --ignore "+publishProxyName) {
		t.Errorf("the change did not fail closed: %v", *calls)
	}
}

// review PUB1, blocker 2: a login change towards more protection fails
// closed; the new record (with the extra login) stays.
func TestChangeMoreProtectionFailClosed(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	list := publishTestList("jellyfin", 8080)
	h, calls := newPublishHost(t, publishTestMeminfo, list)
	failValidate(h, calls, list)
	rec := &publishRecord{Base: "home.example.org", User: "alice",
		Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "app", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	if got := h.publishChange(ctx, request{Publish: &publishRequest{App: "jellyfin", Login: "extra"}}, rec, on); got == refusalNone {
		t.Fatal("the change succeeded although the validate failed")
	}
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "rm --force --ignore "+publishProxyName) {
		t.Errorf("the change towards more protection did not fail closed: %v", *calls)
	}
	if got, _ := h.readPublishRecord(); got == nil || len(got.Apps) != 1 || got.Apps[0].Login != "extra" {
		t.Errorf("the record went back instead of keeping the extra login: %+v", got)
	}
	// The other direction (extra -> app) keeps the way back: the old,
	// more protected configuration stays and the proxy is not removed.
	h2, calls2 := newPublishHost(t, publishTestMeminfo, list)
	failValidate(h2, calls2, list)
	rec2 := &publishRecord{Base: "home.example.org", User: "alice",
		Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h2.writePublishRecord(rec2); err != nil {
		t.Fatal(err)
	}
	if got := h2.publishChange(ctx, request{Publish: &publishRequest{App: "jellyfin", Login: "app"}}, rec2, on); got == refusalNone {
		t.Fatal("the change succeeded although the validate failed")
	}
	if strings.Contains(strings.Join(*calls2, "\n"), "rm --force --ignore "+publishProxyName) {
		t.Errorf("the change towards less protection removed the proxy: %v", *calls2)
	}
	if got, _ := h2.readPublishRecord(); got == nil || got.Apps[0].Login != "extra" {
		t.Errorf("the way back did not restore the old record: %+v", got)
	}
}

// TestRunPublishUnreadableRecord drives the dispatch of runPublish itself
// (review PUB1, blocker 8): with a record that cannot be read, off and status
// keep working and every other operation refuses; nothing is guessed and
// nothing overwrites the unreadable record.
func TestRunPublishUnreadableRecord(t *testing.T) {
	ctx := context.Background()
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	// The engine user of an installed system, so that asEngine succeeds;
	// userRun keeps every program in the mock of newPublishHost.
	if err := os.MkdirAll(h.root+"/etc", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.root+"/etc/passwd", []byte(engineUser+":x:999:999::"+engineHome+":/bin/false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mock := h.run
	h.userRun = func(uid, gid uint32) func(context.Context, string, []string) ([]byte, int, error) {
		if uid != 999 || gid != 999 {
			t.Errorf("asEngine user %d:%d, want 999:999", uid, gid)
		}
		return mock
	}
	if err := os.MkdirAll(filepath.Join(h.stateDir, "apps"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.stateDir, publishRecordName), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.readPublishRecord(); err == nil {
		t.Fatal("the corrupt record was read")
	}
	// off removes both containers even without a readable record.
	res := &result{}
	h.runPublish(ctx, request{V: 1, Op: opPublishOff}, res)
	if res.Refusal == nil || *res.Refusal != refusalNone {
		t.Fatalf("off with an unreadable record: %v", res.Refusal)
	}
	joined := strings.Join(*calls, "\n")
	for _, name := range []string{publishProxyName, publishLoginName} {
		if !strings.Contains(joined, "rm --force --ignore "+name) {
			t.Errorf("off did not remove %s: %v", name, *calls)
		}
	}
	// status answers the live components and guesses no setup.
	*calls = nil
	res = &result{}
	h.runPublish(ctx, request{V: 1, Op: opPublishStatus}, res)
	if res.Refusal == nil || *res.Refusal != refusalNone {
		t.Fatalf("status with an unreadable record: %v", res.Refusal)
	}
	if res.Publish == nil || res.Publish.Setup {
		t.Errorf("status guessed a setup: %+v", res.Publish)
	}
	// Every other operation refuses; the unreadable record stays unread.
	for _, op := range []string{opPublishSetup, opPublishAdd, opPublishChange, opPublishRemove, opPublishOn, opPublishUnlock, opPublishUpdate} {
		res = &result{}
		h.runPublish(ctx, request{V: 1, Op: op}, res)
		if res.Refusal == nil || *res.Refusal != refusalPublishFailed {
			t.Errorf("%s with an unreadable record: %v, want %q", op, res.Refusal, refusalPublishFailed)
		}
	}
	if b, err := os.ReadFile(filepath.Join(h.stateDir, publishRecordName)); err != nil || string(b) != "{corrupt" {
		t.Errorf("the unreadable record changed: %q %v", b, err)
	}
}

// TestPublishAnswersRetries drives the bounded wait for a fresh container
// (review PUB1, board finding D-C187): a program that needs two pauses
// before it listens must not fail the operation, one that never answers
// refuses after the bounded tries, and no check refuses as before.
func TestPublishAnswersRetries(t *testing.T) {
	ctx := context.Background()
	h, _ := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	tries := 0
	h.answersHTTP = func(context.Context, int, string) bool {
		tries++
		return tries >= 3 // the container listens only on the third ask
	}
	if !h.publishAnswers(ctx, publishLoginPort) {
		t.Fatal("the answer check gave up although the program came up")
	}
	if tries != 3 {
		t.Errorf("answer check made %d tries, want 3", tries)
	}
	// A program that never answers refuses after the bounded tries.
	h2, _ := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	tries2 := 0
	h2.answersHTTP = func(context.Context, int, string) bool { tries2++; return false }
	if h2.publishAnswers(ctx, publishLoginPort) {
		t.Error("the answer check succeeded although nothing answers")
	}
	if tries2 != publishAnswerTries {
		t.Errorf("answer check made %d tries, want %d", tries2, publishAnswerTries)
	}
	// No check at all refuses, as before.
	h3, _ := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	h3.answersHTTP = nil
	if h3.publishAnswers(ctx, publishLoginPort) {
		t.Error("the answer check succeeded without a check")
	}
}

// TestPublishSetupWaitsForTheLogin proves the operation itself waits: the
// login answers only on the third ask, and the setup still succeeds.
func TestPublishSetupWaitsForTheLogin(t *testing.T) {
	ctx := context.Background()
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	tries := 0
	h.answersHTTP = func(context.Context, int, string) bool {
		tries++
		return tries >= 3
	}
	req := request{Op: opPublishSetup, CorrelationID: strings.Repeat("b", 64),
		Publish: &publishRequest{Base: "home.example.org", User: "alice", Second: true}}
	pwPath := h.root + publishPWPath(req.CorrelationID)
	if err := os.MkdirAll(filepath.Dir(pwPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pwPath, []byte("a-throwaway-password-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	refusal, st := h.publishSetup(ctx, req, nil, on)
	if refusal != refusalNone {
		t.Fatalf("setup although the login came up late: %q (calls %v)", refusal, *calls)
	}
	if st == nil || !st.Setup {
		t.Errorf("answer: %+v", st)
	}
	if tries < 3 {
		t.Errorf("setup did not wait for the login: %d tries", tries)
	}
}

// TestPublishApplyFailClosedEarlyReturns (review PUB1, second round item 1):
// every early return of publishApply on a path that takes a name out must
// remove the proxy — a failed record read, a failed record write, a failed
// container list, a failed folder step. Without the fix the record said
// "removed" while the proxy kept serving the name.
func TestPublishApplyFailClosedEarlyReturns(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	const proxyRM = "rm --force --ignore " + publishProxyName
	rec := func() *publishRecord {
		return &publishRecord{Base: "home.example.org", User: "alice",
			Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	}
	for _, c := range []struct {
		name    string
		breakIt func(t *testing.T, h *packageHost)
	}{
		{"record unreadable", func(t *testing.T, h *packageHost) {
			if err := os.MkdirAll(filepath.Join(h.stateDir, "apps"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(h.stateDir, publishRecordName), []byte("{corrupt"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"record unwritable", func(t *testing.T, h *packageHost) {
			// The read works, the write fails: the apps folder loses its write bit.
			if err := h.writePublishRecord(rec()); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(h.stateDir, "apps")
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		}},
		{"container list fails", func(t *testing.T, h *packageHost) {
			if err := h.writePublishRecord(rec()); err != nil {
				t.Fatal(err)
			}
			run := h.run
			h.run = func(ctx context.Context, path string, args []string) ([]byte, int, error) {
				if args[0] == "ps" {
					return nil, 1, nil
				}
				return run(ctx, path, args)
			}
		}},
		{"folder step fails", func(t *testing.T, h *packageHost) {
			if err := h.writePublishRecord(rec()); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(h.root + "/srv"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name+" fail-closed", func(t *testing.T) {
			h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
			c.breakIt(t, h)
			if got := h.publishApply(ctx, rec(), on, true); got == refusalNone {
				t.Fatal("the apply succeeded although it could not apply")
			}
			if !slices.Contains(*calls, podmanTool+" "+proxyRM) {
				t.Errorf("the proxy was not removed fail-closed: %v", *calls)
			}
		})
		t.Run(c.name+" with a way back", func(t *testing.T) {
			h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
			c.breakIt(t, h)
			if got := h.publishApply(ctx, rec(), on, false); got == refusalNone {
				t.Fatal("the apply succeeded although it could not apply")
			}
			if slices.Contains(*calls, podmanTool+" "+proxyRM) {
				t.Errorf("the way-back path removed the proxy: %v", *calls)
			}
		})
	}
	// The reproduced scenario: publish.remove with a failing "ps".
	t.Run("remove with a failing ps", func(t *testing.T) {
		h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
		if err := h.writePublishRecord(rec()); err != nil {
			t.Fatal(err)
		}
		run := h.run
		h.run = func(ctx context.Context, path string, args []string) ([]byte, int, error) {
			if args[0] == "ps" {
				return nil, 1, nil
			}
			return run(ctx, path, args)
		}
		got := h.publishRemove(ctx, request{Publish: &publishRequest{App: "jellyfin"}}, rec(), on)
		if got == refusalNone {
			t.Fatal("the remove succeeded although the list could not be read")
		}
		if !slices.Contains(*calls, podmanTool+" "+proxyRM) {
			t.Errorf("the proxy was not removed fail-closed: %v", *calls)
		}
		if got, _ := h.readPublishRecord(); got == nil || len(got.Apps) != 0 {
			t.Errorf("the new record did not stay: %+v", got)
		}
	})
}

// TestApplyCaddyfileListUnknown (review PUB1, second round item 1): when the
// container list cannot be read, unknown must not count as an absent proxy —
// with start=false the old code swapped the file and answered success, and the
// running proxy kept serving the old configuration with the removed name.
func TestApplyCaddyfileListUnknown(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	folder := "/srv/oarfish-apps/publish"
	old := []byte("old configuration\n")
	newConfig := []byte("new configuration\n")
	// The list fails: every ask refuses, and nothing may change.
	for _, start := range []bool{false, true} {
		h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
		if err := os.MkdirAll(h.root+folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(h.root+folder+"/Caddyfile", old, 0o600); err != nil {
			t.Fatal(err)
		}
		run := h.run
		h.run = func(ctx context.Context, path string, args []string) ([]byte, int, error) {
			if args[0] == "ps" {
				return nil, 1, nil
			}
			return run(ctx, path, args)
		}
		if got := h.applyCaddyfile(ctx, folder, newConfig, on, start); got == refusalNone {
			t.Errorf("start=%v: the apply succeeded although the list could not be read", start)
		}
		if data, err := os.ReadFile(h.root + folder + "/Caddyfile"); err != nil || string(data) != string(old) {
			t.Errorf("start=%v: the file changed although the list could not be read: %q %v", start, data, err)
		}
		for _, c := range *calls {
			if strings.Contains(c, "run --detach") {
				t.Errorf("start=%v: a container was started although the list could not be read: %v", start, *calls)
			}
		}
	}
	// The list works and the proxy is absent: start=false still swaps the file
	// and starts nothing (the behavior the fix must keep). The list holds only
	// the app, not the two hidden containers.
	appOnly := `[{"Id":"` + strings.Repeat("a", 64) + `","Names":["oarfish-jellyfin"],"Image":"example.io/jellyfin:1","State":"running","Labels":{"oarfish.template":"jellyfin"},"Ports":[{"host_port":8080,"protocol":"tcp"}]}]`
	h, calls := newPublishHost(t, publishTestMeminfo, appOnly)
	if err := os.MkdirAll(h.root+folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.root+folder+"/Caddyfile", old, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.applyCaddyfile(ctx, folder, newConfig, on, false); got != refusalNone {
		t.Fatalf("start=false with an absent proxy: %q (calls %v)", got, *calls)
	}
	if data, err := os.ReadFile(h.root + folder + "/Caddyfile"); err != nil || string(data) != string(newConfig) {
		t.Errorf("the file was not swapped: %q %v", data, err)
	}
	for _, c := range *calls {
		if strings.Contains(c, "run --detach") {
			t.Errorf("an absent proxy was started with start=false: %v", *calls)
		}
	}
}

// TestPublishBeforeChangeListFailsDuringRender (review PUB1, second round
// item 1): the list fails only when the configuration is applied — the name
// must still go out, fail-closed.
func TestPublishBeforeChangeListFailsDuringRender(t *testing.T) {
	ctx := context.Background()
	on := deployHost{uid: os.Geteuid(), gid: os.Getegid(), memoryLimit: true, memoryMB: 512}
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	rec := &publishRecord{Base: "home.example.org", User: "alice",
		Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	if err := h.writePublishRecord(rec); err != nil {
		t.Fatal(err)
	}
	// The first two lists work (the change and the render), the presence
	// check of the apply fails.
	psN := 0
	run := h.run
	h.run = func(ctx context.Context, path string, args []string) ([]byte, int, error) {
		if args[0] == "ps" {
			psN++
			if psN >= 3 {
				return nil, 1, nil
			}
		}
		return run(ctx, path, args)
	}
	h.publishBeforeChange(ctx, strings.Repeat("a", 64), false, on)
	if !slices.Contains(*calls, podmanTool+" rm --force --ignore "+publishProxyName) {
		t.Errorf("the proxy was not removed fail-closed: %v (ps calls %d)", *calls, psN)
	}
}

// TestPublishOffWithoutEngine (review PUB1, second round item 3): where there
// is no engine there is no container — off marks the record off and succeeds,
// so that the removal of the engine entry and of the containers plugin is not
// blocked for ever.
func TestPublishOffWithoutEngine(t *testing.T) {
	ctx := context.Background()
	rec := func() *publishRecord {
		return &publishRecord{Base: "home.example.org", User: "alice",
			Apps: []publishRecordApp{{App: "jellyfin", Sub: "fotos", Login: "extra", Port: 8080}}}
	}
	// (a) The engine user is gone: the dispatch of off still works, marks the
	// record and runs no engine command; every other operation refuses.
	h, calls := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	// No /etc/passwd in the fake root: asEngine fails.
	if err := h.writePublishRecord(rec()); err != nil {
		t.Fatal(err)
	}
	res := &result{}
	h.runPublish(ctx, request{V: 1, Op: opPublishOff}, res)
	if res.Refusal == nil || *res.Refusal != refusalNone {
		t.Fatalf("off without an engine user: %v", res.Refusal)
	}
	if got, _ := h.readPublishRecord(); got == nil || !got.Off {
		t.Errorf("the record was not marked off: %+v", got)
	}
	for _, c := range *calls {
		if strings.Contains(c, podmanTool) {
			t.Errorf("an engine command ran although the engine is gone: %q", c)
		}
	}
	res = &result{}
	h.runPublish(ctx, request{V: 1, Op: opPublishStatus}, res)
	if res.Refusal == nil || *res.Refusal != refusalPublishEngineMissing {
		t.Errorf("status without an engine user: %v, want %q", res.Refusal, refusalPublishEngineMissing)
	}
	// (b) The record is unreadable and the engine is gone: nothing is guessed,
	// and off succeeds all the same — there is nothing to remove.
	h2, _ := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	if err := os.MkdirAll(filepath.Join(h2.stateDir, "apps"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h2.stateDir, publishRecordName), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	res = &result{}
	h2.runPublish(ctx, request{V: 1, Op: opPublishOff}, res)
	if res.Refusal == nil || *res.Refusal != refusalNone {
		t.Errorf("off with an unreadable record and no engine: %v", res.Refusal)
	}
	// (c) The engine binary is gone: publishOff skips the removal and marks
	// the record off.
	h3, _ := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	h3.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		return nil, -1, fs.ErrNotExist
	}
	rec3 := rec()
	if err := h3.writePublishRecord(rec3); err != nil {
		t.Fatal(err)
	}
	if got := h3.publishOff(ctx, rec3); got != refusalNone {
		t.Errorf("off without an engine binary: %q", got)
	}
	if got, _ := h3.readPublishRecord(); got == nil || !got.Off {
		t.Errorf("the record was not marked off: %+v", got)
	}
	// (d) A real removal failure still refuses (regression guard).
	h4, _ := newPublishHost(t, publishTestMeminfo, publishTestList("jellyfin", 8080))
	h4.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		return nil, 1, nil
	}
	rec4 := rec()
	if err := h4.writePublishRecord(rec4); err != nil {
		t.Fatal(err)
	}
	if got := h4.publishOff(ctx, rec4); got != refusalPublishFailed {
		t.Errorf("off with a failing engine: %q, want %q", got, refusalPublishFailed)
	}
}
