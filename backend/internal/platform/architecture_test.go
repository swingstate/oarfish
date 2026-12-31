package platform

import (
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "github.com/swingstate/oarfish/backend"

// backendDir is backend/, found from this package's directory (backend/internal/platform).
func backendDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatalf("backend/go.mod not found at %s", dir)
	}
	return dir
}

// importsOf returns the imports of the non-test Go files in one package
// directory (path relative to backend/), parsed without running the compiler.
func importsOf(t testing.TB, rel string) []string {
	t.Helper()
	dir := filepath.Join(backendDir(t), rel)
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			set[path] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// closure returns every package (module-internal and standard library) that the
// package at rel imports, directly or indirectly.
func closure(t testing.TB, rel string) map[string]bool {
	t.Helper()
	seen := map[string]bool{}
	var walk func(rel string)
	walk = func(rel string) {
		for _, imp := range importsOf(t, rel) {
			if seen[imp] {
				continue
			}
			seen[imp] = true
			if sub, ok := strings.CutPrefix(imp, modulePath+"/"); ok {
				walk(sub)
			}
		}
	}
	walk(rel)
	return seen
}

const (
	pkgHardware = "internal/platform/hardware"
	pkgOS       = "internal/platform/operating_system"
	pkgCaps     = "internal/platform/capabilities"
	pkgProfiles = "internal/platform/profiles"
	pkgSource   = "internal/platform/source"
	pkgDetector = "internal/platform/detector"
	pkgServer   = "internal/server"

	pkgMetrics      = "internal/metrics"
	pkgMetricsParse = "internal/metrics/parse"

	pkgAuth       = "internal/auth"
	pkgAudit      = "internal/audit"
	pkgSecurefile = "internal/securefile"
	pkgClock      = "internal/clock"
)

func mod(rel string) string { return modulePath + "/" + rel }

// ORB-HW-010, AT-027, ORB-HW-002: hardware and operating-system detection are
// separate interfaces. Neither imports the other, directly or through another
// package, and neither imports the HTTP server.
func TestArchitectureHardwareAndOperatingSystemAreSeparate(t *testing.T) {
	hw, osys := closure(t, pkgHardware), closure(t, pkgOS)

	for _, bad := range []string{mod(pkgOS), mod(pkgDetector), mod(pkgServer), mod(pkgProfiles)} {
		if hw[bad] {
			t.Errorf("hardware imports %s", bad)
		}
	}
	for _, bad := range []string{mod(pkgHardware), mod(pkgDetector), mod(pkgServer), mod(pkgProfiles), mod(pkgCaps)} {
		if osys[bad] {
			t.Errorf("operating_system imports %s", bad)
		}
	}
	// Positive control: the closure walk does see real imports.
	if !hw[mod(pkgSource)] || !osys[mod(pkgSource)] {
		t.Fatal("the import walk is broken: both packages must import source")
	}
	if !closure(t, pkgDetector)[mod(pkgHardware)] || !closure(t, pkgDetector)[mod(pkgOS)] {
		t.Fatal("the detector must be the package that combines both")
	}
}

// None of the detection packages may depend on the HTTP layer.
func TestArchitectureDetectionDoesNotImportTheServer(t *testing.T) {
	for _, rel := range []string{pkgHardware, pkgOS, pkgCaps, pkgProfiles, pkgSource, pkgDetector} {
		c := closure(t, rel)
		for _, bad := range []string{mod(pkgServer), "net/http", "net"} {
			if c[bad] {
				t.Errorf("%s imports %s", rel, bad)
			}
		}
	}
}

// ADR 0007, ORB-HW-006: detection reads files only. No detection package can run
// a program, and only the source package touches the host file system.
func TestArchitectureDetectionRunsNoProgramsAndOnlySourceTouchesTheHost(t *testing.T) {
	for _, rel := range []string{pkgHardware, pkgOS, pkgCaps, pkgProfiles, pkgSource, pkgDetector} {
		c := closure(t, rel)
		for _, bad := range []string{"os/exec", "syscall", "plugin", "unsafe"} {
			if c[bad] {
				t.Errorf("%s imports %s", rel, bad)
			}
		}
	}
	for _, rel := range []string{pkgHardware, pkgOS, pkgCaps, pkgProfiles, pkgDetector} {
		for _, imp := range importsOf(t, rel) {
			if imp == "os" || imp == "io/ioutil" {
				t.Errorf("%s imports %q directly; read files through the source package", rel, imp)
			}
		}
	}
}

// ORB-HW-005: detection code names no user and no home directory, and does not
// hardcode "pi", "/home" or "raspi-config"/"vcgencmd" (Pflichtenheft 3.5).
func TestArchitectureNoHardcodedUserHomeOrPiTools(t *testing.T) {
	forbidden := []string{`"/home`, `"home/`, `/home/pi`, `"pi"`, "raspi-config", "vcgencmd", "boot/config.txt", "/etc/machine-id", "etc/machine-id", "etc/hostname", "/environ", "sys/class/net"}
	root := filepath.Join(backendDir(t), "internal", "platform")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() && (rel == "testdata" || rel == "platformtest") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for lineNo, line := range strings.Split(string(data), "\n") {
			if t := strings.TrimSpace(line); strings.HasPrefix(t, "//") {
				continue // comments may explain what is not done
			}
			for _, f := range forbidden {
				if strings.Contains(line, f) {
					t.Errorf("%s:%d contains %q", rel, lineNo+1, f)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Go reads a file name ending in _arm64, _linux, _darwin and so on as a build
// constraint, so a file called generic_arm64.go is silently left out of builds
// on other platforms (this happened once: CI on linux/amd64 failed while the
// ARM64 Mac built fine). The detection code must build, and test, everywhere
// the developers and CI run, so no detection file may be constrained.
func TestArchitectureNoPlatformConstrainedFileNames(t *testing.T) {
	var contexts []build.Context
	for _, p := range [][2]string{{"linux", "arm64"}, {"linux", "amd64"}, {"darwin", "arm64"}, {"darwin", "amd64"}} {
		c := build.Default
		c.GOOS, c.GOARCH, c.CgoEnabled = p[0], p[1], false
		contexts = append(contexts, c)
	}
	root := filepath.Join(backendDir(t), "internal", "platform")
	checked := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		checked++
		for _, c := range contexts {
			ok, err := c.MatchFile(filepath.Dir(path), d.Name())
			if err != nil {
				return err
			}
			if !ok {
				t.Errorf("%s is excluded from %s/%s builds (file name or build tag constraint)", d.Name(), c.GOOS, c.GOARCH)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 30 {
		t.Fatalf("only %d files checked", checked)
	}
	// Positive control: the check does notice a constrained name.
	c := build.Default
	c.GOOS, c.GOARCH = "linux", "amd64"
	if ok, _ := c.MatchFile(root, "generic_arm64.go"); ok {
		t.Fatal("MatchFile does not apply the _arm64 constraint; this test would be blind")
	}
}

// The metrics code (Gate G5) follows the same rules as detection: it reads
// files through the source package, runs no program, and does not know the HTTP
// layer. It does not use the hardware or operating-system packages either, so
// those two stay separate and nothing combines them behind their back.
func TestArchitectureMetricsDoesNotImportTheServerOrDetection(t *testing.T) {
	for _, rel := range []string{pkgMetrics, pkgMetricsParse} {
		c := closure(t, rel)
		for _, bad := range []string{
			mod(pkgServer), "net/http", "net", "os/exec", "plugin", "unsafe",
			mod(pkgHardware), mod(pkgOS), mod(pkgDetector), mod(pkgCaps), mod(pkgProfiles),
		} {
			if c[bad] {
				t.Errorf("%s imports %s", rel, bad)
			}
		}
	}
	// Positive control: the walk sees the metrics package's real dependencies.
	if c := closure(t, pkgMetrics); !c[mod(pkgSource)] || !c[mod(pkgMetricsParse)] || !c["syscall"] {
		t.Fatal("the import walk is broken: metrics must import source, parse and syscall")
	}
	// Hardware and operating-system detection do not depend on metrics.
	for _, rel := range []string{pkgHardware, pkgOS, pkgCaps, pkgProfiles, pkgDetector} {
		if closure(t, rel)[mod(pkgMetrics)] {
			t.Errorf("%s imports the metrics package", rel)
		}
	}
}

// The parsers are pure functions of bytes: no file access, no system call.
func TestArchitectureMetricsParsersTouchNothing(t *testing.T) {
	c := closure(t, pkgMetricsParse)
	for _, bad := range []string{"os", "io/fs", "syscall", "net", "net/http", "os/exec", "time", mod(pkgSource)} {
		if c[bad] {
			t.Errorf("the parse package imports %s", bad)
		}
	}
}

// Only the metrics package makes a system call (statfs), and only in statfs.go;
// it reads files only through the source package's fs.FS.
func TestArchitectureMetricsSystemCallIsConfinedToStatfs(t *testing.T) {
	dir := filepath.Join(backendDir(t), pkgMetrics)
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	fset := token.NewFileSet()
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		checked++
		parsed, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			switch path {
			case "syscall":
				if filepath.Base(f) != "statfs.go" {
					t.Errorf("%s imports syscall; only statfs.go may", filepath.Base(f))
				}
			case "os", "io/ioutil", "os/exec":
				t.Errorf("%s imports %q; read files through the source package", filepath.Base(f), path)
			}
		}
	}
	if checked < 6 {
		t.Fatalf("only %d metrics files checked", checked)
	}
}

// No Go file of the product (tests excluded) runs an external program, ADR 0007
// and D-C19. Test helpers that are only imported by tests are excluded too.
// The exceptions are the single function of the update helper that runs
// /usr/bin/systemctl (ADR 0010 U2, G6.6), the single function of the
// privilege broker that runs it (ADR 0011 B2, G7.2) and the single function
// of the service's read path R1 that runs it with the two read shapes (ADR
// 0011 B2, D-C87 item 3, G7.4), and since G9.1 the single function of the
// worker that runs the vendor's /usr/bin/tailscale for the status read (ADR
// 0016 T2), and since G9.2 the one function of the worker that runs the
// package tools apt-get, apt-cache, dpkg and systemctl (class packages), and since ST2 the one function that runs the fixed
// programs of ADR 0018 ST-7 (classes storage-read, storage, storage-health); the
// tests of each pin os/exec to that one file. ADR 0027 adds the one function
// of the worker that runs /usr/bin/journalctl. Each exception
// must be used, so that none stays open without its code.
func TestArchitectureNoProductCodeRunsAProgram(t *testing.T) {
	root := backendDir(t)
	allowed := map[string]bool{"cmd/oarfish-update-helper/systemctl.go": false, "cmd/oarfish-broker/systemctl.go": false,
		"internal/services/systemctl.go": false, "cmd/oarfish-worker/tailscale.go": false, "cmd/oarfish-worker/system.go": false,
		"cmd/oarfish-worker/hostname.go": false, "cmd/oarfish-worker/storage_exec.go": false, "cmd/oarfish-worker/journal.go": false}
	checked := 0
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == "platformtest" || d.Name() == "metricstest" || d.Name() == "clocktest") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		checked++
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range parsed.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == "os/exec" {
				rel, _ := filepath.Rel(root, path)
				if _, ok := allowed[filepath.ToSlash(rel)]; ok {
					allowed[filepath.ToSlash(rel)] = true
					continue
				}
				t.Errorf("%s imports os/exec", rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 30 {
		t.Fatalf("only %d files checked", checked)
	}
	for file, used := range allowed {
		if !used {
			t.Errorf("%s is allowed to run a program and does not", file)
		}
	}
}

// The test helper packages must not leak into the product binary.
func TestArchitectureTestHelpersAreOnlyImportedByTests(t *testing.T) {
	helpers := []string{mod("internal/platform/platformtest"), mod("internal/metrics/metricstest"), mod("internal/clock/clocktest")}
	root := backendDir(t)
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		if strings.Contains(path, "platformtest") || strings.Contains(path, "metricstest") || strings.Contains(path, "clocktest") {
			return nil
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range parsed.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			for _, h := range helpers {
				if p == h {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("%s imports the test helper %s", rel, h)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Privacy by construction: the metrics code names no file that identifies a
// device or a person. The hardware address of an interface, the machine id, the
// environment, process data, user databases and SSH data are never mentioned
// in code (comments may say what is not read).
func TestArchitectureMetricsNamesNoIdentifyingFile(t *testing.T) {
	forbidden := []string{
		"/address", "machine-id", "etc/hostname", "/environ", "/cmdline", "/proc/self/status", "proc/[", "/passwd", "/shadow",
		".ssh", "known_hosts", "authorized_keys", "/home/pi", `"pi"`, "raspi-config", "vcgencmd", "boot/config.txt",
		"serial", "/etc/os-release", "proc/cpuinfo", "/var/log", "/run/user",
	}
	dir := filepath.Join(backendDir(t), pkgMetrics)
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	parseFiles, _ := filepath.Glob(filepath.Join(dir, "parse", "*.go"))
	checked := 0
	for _, f := range append(files, parseFiles...) {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for n, line := range strings.Split(string(data), "\n") {
			if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "//") {
				continue
			}
			for _, bad := range forbidden {
				if strings.Contains(line, bad) {
					t.Errorf("%s:%d contains %q", filepath.Base(f), n+1, bad)
				}
			}
		}
	}
	if checked < 8 {
		t.Fatalf("only %d files checked", checked)
	}
}

// ADR 0009: the access-control and audit packages do not know the HTTP layer
// (the server wires them in), run no program, and do not depend on detection
// or metrics. The audit package does not depend on auth either: it takes only
// typed values.
func TestArchitectureAuthAndAuditAreBelowTheServer(t *testing.T) {
	for _, rel := range []string{pkgAuth, pkgAudit, pkgSecurefile, pkgClock} {
		c := closure(t, rel)
		for _, bad := range []string{
			mod(pkgServer), "net/http", "os/exec", "plugin", "unsafe", "log", "log/slog",
			mod(pkgMetrics), mod(pkgDetector), mod(pkgHardware), mod(pkgOS),
		} {
			if c[bad] {
				t.Errorf("%s imports %s", rel, bad)
			}
		}
	}
	if closure(t, pkgAudit)[mod(pkgAuth)] {
		t.Error("audit imports auth")
	}
	// Positive control: the walk sees the real dependencies.
	if c := closure(t, pkgAuth); !c[mod(pkgSecurefile)] || !c[mod(pkgClock)] || !c["golang.org/x/crypto/argon2"] {
		t.Fatal("the import walk is broken: auth must import securefile, clock and argon2")
	}
	if !closure(t, pkgServer)[mod(pkgAuth)] || !closure(t, pkgServer)[mod(pkgAudit)] {
		t.Fatal("the server must be the package that wires auth and audit in")
	}
}

// ADR 0009, E1 as amended by A1 and A25 (D-C184): the only third-party code is
// golang.org/x/crypto/argon2 everywhere and golang.org/x/crypto/bcrypt in the
// worker only, which hashes the password of the extra login (ADR 0030 V6). No
// Go file imports any other golang.org/x package or any other module, and the
// allowed packages themselves bring only blake2b (argon2's hash core), blowfish
// (bcrypt's cipher) and, on amd64, golang.org/x/sys/cpu. go.mod requires
// exactly those two modules.
func TestArchitectureOnlyArgon2FromXCrypto(t *testing.T) {
	root := backendDir(t)
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		inWorker := strings.HasPrefix(filepath.ToSlash(rel), "cmd/oarfish-worker/")
		for _, imp := range parsed.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			first, _, _ := strings.Cut(p, "/")
			if !strings.Contains(first, ".") || strings.HasPrefix(p, modulePath) {
				continue // standard library or this module
			}
			allowed := p == "golang.org/x/crypto/argon2"
			if !allowed && inWorker {
				allowed = p == "golang.org/x/crypto/bcrypt" // ADR 0009 A25, D-C184
			}
			if !allowed {
				t.Errorf("%s imports %s; allowed are golang.org/x/crypto/argon2 everywhere and golang.org/x/crypto/bcrypt in the worker only (ADR 0009 A25, D-C184)", rel, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// The packages the allowed imports pull in, read from the module cache.
	allowed := map[string]bool{
		"golang.org/x/crypto/argon2":   true,
		"golang.org/x/crypto/blake2b":  true,
		"golang.org/x/crypto/bcrypt":   true,
		"golang.org/x/crypto/blowfish": true,
		"golang.org/x/sys/cpu":         true,
	}
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	var required []string
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require "))
		if len(f) >= 2 && strings.HasPrefix(f[1], "v") && strings.Contains(f[0], ".") {
			required = append(required, f[0])
		}
	}
	sort.Strings(required)
	if strings.Join(required, " ") != "golang.org/x/crypto golang.org/x/sys" {
		t.Errorf("go.mod requires %v, want exactly golang.org/x/crypto and golang.org/x/sys", required)
	}
	modCache := os.Getenv("GOMODCACHE")
	if modCache == "" {
		modCache = filepath.Join(build.Default.GOPATH, "pkg", "mod")
	}
	versions := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require "))
		if len(f) >= 2 && strings.HasPrefix(f[0], "golang.org/x/") {
			versions[f[0]] = f[1]
		}
	}
	dirOf := func(pkg string) string {
		for m, v := range versions {
			if rest, ok := strings.CutPrefix(pkg, m+"/"); ok {
				return filepath.Join(modCache, m+"@"+v, rest)
			}
		}
		return ""
	}
	queue := []string{"golang.org/x/crypto/argon2", "golang.org/x/crypto/bcrypt"}
	seen := map[string]bool{}
	for len(queue) > 0 {
		pkg := queue[0]
		queue = queue[1:]
		if seen[pkg] {
			continue
		}
		seen[pkg] = true
		if !allowed[pkg] {
			t.Errorf("the allowed packages pull in %s", pkg)
			continue
		}
		dir := dirOf(pkg)
		files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
		if len(files) == 0 {
			t.Skipf("module source of %s not in the module cache (%s); run go mod download", pkg, dir)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range parsed.Imports {
				p, _ := strconv.Unquote(imp.Path.Value)
				if first, _, _ := strings.Cut(p, "/"); strings.Contains(first, ".") {
					queue = append(queue, p)
				}
			}
		}
	}
	if !seen["golang.org/x/crypto/blake2b"] {
		t.Fatal("the walk did not see blake2b; it is blind")
	}
	if !seen["golang.org/x/crypto/blowfish"] {
		t.Fatal("the walk did not see blowfish; it is blind")
	}
}
