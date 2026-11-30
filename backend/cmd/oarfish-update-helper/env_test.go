package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// tenv is a complete helper environment in temporary directories: an installed
// release 1.0.0 with a component set, a state directory, a cache, a throwaway
// key and fake clocks. Requests go to h.respond; the socket-level tests use
// startServer.
type tenv struct {
	t        *testing.T
	root     string
	stateDir string
	cacheDir string
	key      testKey
	trust    testTrust
	h        *handler
	fs       *testFS
	journal  *syncBuffer

	grantsDir string // the broker's grants as the helper reads them

	uptime atomic.Int64
	mono   atomic.Int64 // nanoseconds
	ids    atomic.Int64

	installed string
	sd        *fakeSystemd

	// sets is the set hash each component set must have on the disk (A22):
	// the installed set, every set makeSet wrote, and the set of every stage
	// that recorded one. A set whose files are mixed with another set's, or
	// that differs from what stage recorded, does not have it.
	setsMu sync.Mutex
	sets   map[string]string
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

const (
	installedVersionString = "1.0.0"
	freeSpaceForTests      = 1 << 40
)

// newTenv builds the environment. Nothing is staged and the state file does not
// exist yet.
func newTenv(t *testing.T) *tenv {
	t.Helper()
	v := &tenv{t: t, installed: installedVersionString, journal: &syncBuffer{}}
	v.root, v.stateDir, v.cacheDir = shortDir(t), shortDir(t), shortDir(t)
	v.key = newTestKey(t, "release key")
	v.trust = newTestTrust(t, v.key)

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(v.root, "releases", v.installed), 0o755))
	must(os.WriteFile(filepath.Join(v.root, "releases", v.installed, "oarfish.service"), baseServiceUnit, 0o644))
	must(os.Symlink("releases/"+v.installed, filepath.Join(v.root, "current")))
	must(os.MkdirAll(filepath.Join(v.root, "components", v.installed), 0o755))
	for n, d := range baseComponents {
		p := filepath.Join(v.root, "components", v.installed, n)
		must(os.WriteFile(p, d, setMode(n)))
		must(os.Chmod(p, setMode(n))) // the installer's modes, whatever the umask
	}
	v.expectSet(v.installed, baseSetDigest())
	must(os.Symlink(v.installed, filepath.Join(v.root, "components", "active")))
	must(os.Symlink(v.installed, filepath.Join(v.root, "components", "known-good")))
	must(os.Chmod(v.stateDir, 0o700))
	must(os.MkdirAll(filepath.Join(v.cacheDir, "update"), 0o755))

	v.uptime.Store(1000)
	v.grantsDir = filepath.Join(t.TempDir(), "grants")
	must(os.Mkdir(v.grantsDir, 0o700))
	storeGrant(t, v.grantsDir, testGrant, 99999999999)
	v.h = v.newHandler(linkActive)
	v.fs = nil
	v.h.wrapFS = func(inner fsops) fsops {
		v.fs = newTestFS(inner)
		return v.fs
	}
	return v
}

// newHandler is one process of the helper in this environment: the fake clocks
// and ids, and as its own executable image the bytes of the helper that the
// given component link names now (what an exec of that path would run).
func (v *tenv) newHandler(link string) *handler {
	v.t.Helper()
	o := testOptions(v.root)
	o.stateDir, o.cacheDir, o.arch, o.journal = v.stateDir, v.cacheDir, "arm64", v.journal
	o.grantsDir = v.grantsDir
	h := newHandler(o, v.trust.roots, v.trust.list, v.trust.sigs)
	h.uptime = func() (int64, error) { return v.uptime.Load(), nil }
	h.monotonic = func() time.Duration { return time.Duration(v.mono.Load()) }
	h.wall = func() time.Time { return time.Unix(1_700_000_000, 0) }
	h.newID = func() (string, error) { return fmt.Sprintf("%016x", 0xa0000+v.ids.Add(1)), nil }
	h.freeBytes = func(*os.File) (uint64, error) { return freeSpaceForTests, nil }
	image, err := os.ReadFile(filepath.Join(v.root, "components", link, "oarfish-update-helper"))
	h.selfImage = func() (io.ReadCloser, error) {
		if err != nil {
			return nil, err
		}
		return io.NopCloser(bytes.NewReader(image)), nil
	}
	return h
}

// release builds a signed components-shape release of a version.
func (v *tenv) release(version string) *release {
	v.t.Helper()
	return newRelease(v.t, v.key, version, true)
}

// place writes the four files of a build into the cache as the service would
// (directory 0755, files 0644).
func (v *tenv) place(version string, b built) {
	v.t.Helper()
	dir := filepath.Join(v.cacheDir, "update", version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		v.t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		nameChecksums: b.Checksums, nameSignature: b.Sig, nameManifest: b.Manifest, b.BundleName: b.Bundle,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			v.t.Fatal(err)
		}
	}
}

// stageable builds, places and returns a release of a version.
func (v *tenv) stageable(version string) (*release, built) {
	r := v.release(version)
	b := r.build()
	v.place(version, b)
	return r, b
}

const testCID = "0123456789abcdef"

func stageLine(version, cid string) []byte {
	return []byte(fmt.Sprintf(`{"v":1,"op":"stage","version":%q,"correlation_id":%q}`+"\n", version, cid))
}

func discardLine(version string) []byte {
	return []byte(fmt.Sprintf(`{"v":1,"op":"discard","version":%q}`+"\n", version))
}

// request sends a request line to the handler and returns the answer. The line
// goes through readRequest like on the socket, minus the newline.
func (v *tenv) request(line []byte) []byte {
	v.t.Helper()
	l, err := readRequest(bytes.NewReader(line))
	if err != nil {
		v.t.Fatalf("request line: %v", err)
	}
	return v.h.respond(l)
}

// stage sends stage and notes the set hash that it recorded, if any.
func (v *tenv) stage(version string) []byte {
	out := v.request(stageLine(version, testCID))
	v.noteStagedSet()
	return out
}

// expectSet records the set hash that components/<id> must have.
func (v *tenv) expectSet(id, sum string) {
	v.setsMu.Lock()
	defer v.setsMu.Unlock()
	if v.sets == nil {
		v.sets = map[string]string{}
	}
	v.sets[id] = sum
}

// expectedSet is the hash recorded for components/<id>; ok false for a set
// that no fixture and no stage named.
func (v *tenv) expectedSet(id string) (sum string, ok bool) {
	v.setsMu.Lock()
	defer v.setsMu.Unlock()
	sum, ok = v.sets[id]
	return sum, ok
}

// noteStagedSet takes the set hash of a staged component set from the state:
// the hash that stage recorded and activate and the commit compare (A22).
func (v *tenv) noteStagedSet() {
	data, err := os.ReadFile(filepath.Join(v.stateDir, stateFile))
	if err != nil {
		return
	}
	if st, err := decodeState(data); err == nil && st.Txn.ComponentsTo != "" && st.Txn.ComponentsSetSHA256 != "" {
		v.expectSet(st.Txn.ComponentsTo, st.Txn.ComponentsSetSHA256)
	}
}

// filesSetDigest is the set hash (ADR 0013 R1) of the given bytes per file
// name, with the mode of each file in a set (setMode).
func filesSetDigest(files map[string][]byte) string {
	var in []setFile
	for n, d := range files {
		in = append(in, setFile{name: n, mode: uint32(setMode(n)), sum: sha256.Sum256(d)})
	}
	return setHash(in)
}

// setMode is the mode of a set file: 0755 for a program, 0644 for a unit.
func setMode(name string) os.FileMode {
	for _, f := range componentSet {
		if f.name == name && !f.unit {
			return 0o755
		}
	}
	if name == helperBinary || name == brokerBinary {
		return 0o755
	}
	return 0o644
}

func baseSetDigest() string { return filesSetDigest(baseComponents) }

func (v *tenv) status() reply { return parseReply(v.t, v.request([]byte(okStatus))) }

// stateFile reads the state file; ok false means it does not exist.
func (v *tenv) readState() (*state, bool) {
	v.t.Helper()
	data, err := os.ReadFile(filepath.Join(v.stateDir, stateFile))
	if os.IsNotExist(err) {
		return nil, false
	}
	if err != nil {
		v.t.Fatal(err)
	}
	st, err := decodeState(data)
	if err != nil {
		v.t.Fatalf("state.json: %v\n%s", err, data)
	}
	return st, true
}

func (v *tenv) writeState(st *state) {
	v.t.Helper()
	if err := os.WriteFile(filepath.Join(v.stateDir, stateFile), encodeState(st), 0o600); err != nil {
		v.t.Fatal(err)
	}
}

// phase is the phase of the state file ("idle" when there is none).
func (v *tenv) phase() string {
	if st, ok := v.readState(); ok {
		return st.Txn.Phase
	}
	return phaseIdle
}

// releasesEntries lists the names below releases/.
func (v *tenv) releasesEntries() []string {
	v.t.Helper()
	ents, err := os.ReadDir(filepath.Join(v.root, "releases"))
	if err != nil {
		v.t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

// wantClean fails when anything but the installed release is below releases/.
func (v *tenv) wantClean() {
	v.t.Helper()
	if got := v.releasesEntries(); len(got) != 1 || got[0] != v.installed {
		v.t.Fatalf("releases/ holds %v, want only %s", got, v.installed)
	}
}

// wantErr checks that raw is the error answer for a code.
func wantErrCode(t *testing.T, raw []byte, code errorCode) reply {
	t.Helper()
	r := parseReply(t, raw)
	if r.OK || r.Error != string(code) || r.Message != errorTexts[code] {
		t.Fatalf("answer %s, want error %s", raw, code)
	}
	return r
}

func wantOK(t *testing.T, raw []byte) reply {
	t.Helper()
	r := parseReply(t, raw)
	if !r.OK {
		t.Fatalf("answer %s, want ok", raw)
	}
	return r
}

func mustJSON(t testing.TB, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
