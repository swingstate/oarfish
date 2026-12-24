//go:build linux

package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ---- the rig: a temporary folder stands for /home, and the frames of an answer ----------

type filesRig struct {
	dir string
	src *hostFiles
}

func newFilesRig(t *testing.T) *filesRig {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "home")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	saved := fileRoots
	fileRoots = []fileRoot{{"home", dir}, {"media", filepath.Join(filepath.Dir(dir), "media")}}
	t.Cleanup(func() { fileRoots = saved })
	r := &filesRig{dir: dir, src: &hostFiles{absent: filepath.Join(filepath.Dir(dir), "absent"), system: []string{dir}}}
	st, err := statx(-100, dir, 0)
	if err != nil {
		t.Skipf("no statx with mount ids here: %v", err)
	}
	// The folder counts as the place of its name on the system's partition.
	r.src.mounts = map[uint64]mountEntry{st.MntID: {st.device(), "/", "ext4", ""}}
	return r
}

func (r *filesRig) put(t *testing.T, name, body string) {
	t.Helper()
	p := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

type memStream struct {
	bytes.Buffer
	closed bool
}

func (m *memStream) Close() error { m.closed = true; return nil }

type gotAnswer struct {
	refusal string
	header  streamHeader
	data    []byte
	end     *streamEnd
}

func (r *filesRig) ask(t *testing.T, req request) gotAnswer {
	t.Helper()
	req.V, req.CorrelationID = 1, testCID
	if req.Root == "" {
		req.Root = "home"
	}
	var m memStream
	refusal, _ := filesRequest(r.src, req, func() (io.WriteCloser, error) { return &m, nil })
	if !m.closed {
		t.Error("the stream stays open")
	}
	a := gotAnswer{refusal: refusal}
	for i := 0; m.Len() > 0; i++ {
		var head [5]byte
		if _, err := io.ReadFull(&m, head[:]); err != nil {
			t.Fatal(err)
		}
		n := binary.BigEndian.Uint32(head[1:])
		if n > maxPiece {
			t.Fatalf("a frame of %d bytes", n)
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(&m, body); err != nil {
			t.Fatal(err)
		}
		switch {
		case i == 0 && head[0] == frameHeader:
			if err := json.Unmarshal(body, &a.header); err != nil {
				t.Fatal(err)
			}
		case i > 0 && head[0] == frameData && a.end == nil:
			a.data = append(a.data, body...)
		case i > 0 && head[0] == frameEnd && a.end == nil:
			a.end = &streamEnd{}
			if err := json.Unmarshal(body, a.end); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatalf("frame %d is %q", i, head[0])
		}
	}
	if a.header.CorrelationID != req.CorrelationID || a.header.Op != req.Op {
		t.Errorf("header %+v", a.header)
	}
	return a
}

func (r *filesRig) list(t *testing.T, path, after string, hidden bool) ([]fileEntry, gotAnswer) {
	t.Helper()
	a := r.ask(t, request{Op: opFilesList, Path: path, After: after, Hidden: hidden})
	var out []fileEntry
	sc := bufio.NewScanner(bytes.NewReader(a.data))
	for sc.Scan() {
		var e fileEntry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out, a
}

func entryNames(es []fileEntry) string {
	var n []string
	for _, e := range es {
		n = append(n, e.Name+":"+e.Kind)
	}
	return strings.Join(n, " ")
}

// wantRefused asks with view and read and wants the code, and nothing of the file.
func (r *filesRig) wantRefused(t *testing.T, path, code string) {
	t.Helper()
	for _, op := range []string{opFilesView, opFilesRead} {
		a := r.ask(t, request{Op: op, Path: path})
		if a.refusal != code || a.header.Code != code || a.end != nil || len(a.data) != 0 {
			t.Errorf("%s %q: %+v, want %s", op, path, a, code)
		}
	}
}

// ---- reading ---------------------------------------------------------------------------

func TestFilesListViewRead(t *testing.T) {
	r := newFilesRig(t)
	r.put(t, "ada/b.txt", "zwei\n")
	r.put(t, "ada/a.txt", "password=fake-value\n")
	r.put(t, "ada/sub/c", "")
	when := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(filepath.Join(r.dir, "ada/a.txt"), when, when); err != nil {
		t.Fatal(err)
	}
	es, a := r.list(t, "ada", "", false)
	if entryNames(es) != "a.txt:file b.txt:file sub:directory" || es[0].Size != 20 || es[0].MTime != when.Unix() || es[2].Size != 0 {
		t.Fatalf("%+v", es)
	}
	if a.refusal != "none" || a.end == nil || a.end.Total != 3 || a.end.LeftOut != 0 || a.end.More || a.header.Kind != "list" {
		t.Fatalf("%+v %+v", a, a.end)
	}
	// Nothing is masked (R1): the bytes are those of the file, in both.
	for op, kind := range map[string]string{opFilesView: "text", opFilesRead: "binary"} {
		a := r.ask(t, request{Op: op, Path: "ada/a.txt"})
		if string(a.data) != "password=fake-value\n" || a.header.Kind != kind || a.header.Size != 20 || a.end.Bytes != 20 || a.end.Changed || a.refusal != "none" {
			t.Errorf("%s: %+v %+v", op, a, a.end)
		}
	}
	r.wantRefused(t, "ada/none", filesNotFound)
	r.wantRefused(t, "ada", filesNotAFile)
	r.wantRefused(t, "", filesNotAFile)
	r.wantRefused(t, "ada/a.txt/x", filesNotADirectory)
	if _, a := r.list(t, "ada/a.txt", "", false); a.refusal != filesNotADirectory {
		t.Errorf("a file listed: %+v", a)
	}
	if _, a := r.list(t, "nobody", "", false); a.refusal != filesNotFound {
		t.Errorf("a missing folder listed: %+v", a)
	}
}

func TestFilesRoots(t *testing.T) {
	r := newFilesRig(t)
	if refusal, roots := filesRequest(r.src, request{Op: opFilesRoots}, nil); refusal != "none" || !slices.Equal(roots, []string{"home"}) {
		t.Fatalf("%s %v", refusal, roots)
	}
	if a := r.ask(t, request{Op: opFilesList, Root: "etc"}); a.refusal != filesRootUnknown {
		t.Errorf("%+v", a)
	}
	if a := r.ask(t, request{Op: opFilesList, Root: "media"}); a.refusal != filesRootMissing {
		t.Errorf("%+v", a)
	}
	if err := os.Symlink(r.dir, fileRoots[1].path); err != nil {
		t.Fatal(err)
	}
	if a := r.ask(t, request{Op: opFilesList, Root: "media"}); a.refusal != filesRootMissing {
		t.Errorf("a link as root: %+v", a)
	}
}

// Where the sandbox does not hide the system, nothing is read.
func TestFilesRefusesWithoutTheSandbox(t *testing.T) {
	r := newFilesRig(t)
	r.put(t, "a.txt", "x")
	r.src.absent = "/etc/passwd"
	r.wantRefused(t, "a.txt", filesReadFailed)
	if r.src.Exists(fileRoots[0]) {
		t.Error("the root is offered")
	}
	// On the device a root is a mount of its own; a folder of the top mount is
	// the empty place of a root that the device lacks.
	st, err := statx(-100, "/", 0)
	if err != nil {
		t.Fatal(err)
	}
	h := &hostFiles{absent: r.dir + "/absent", system: []string{"/"}, mounted: true,
		mounts: map[uint64]mountEntry{st.MntID: {st.device(), "/", "ext4", ""}}}
	if home, err := statx(-100, "/home", 0); err == nil && home.MntID == st.MntID && h.Exists(fileRoot{"home", "/home"}) {
		t.Error("a folder of the top mount counts as a root")
	}
}

// ---- escapes ---------------------------------------------------------------------------

func TestFilesEscapes(t *testing.T) {
	r := newFilesRig(t)
	outside := filepath.Join(filepath.Dir(r.dir), "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "f.txt"), []byte("OUTSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.put(t, "in/f.txt", "inside")
	for _, p := range []string{"..", "../outside/f.txt", "in/../../outside/f.txt", "in/..", outside + "/f.txt", "in//f.txt", "./in"} {
		r.wantRefused(t, p, filesPathInvalid)
	}
	r.wantRefused(t, "..%2foutside%2ff.txt", filesNotFound) // an ordinary name
	links := map[string]string{"file": outside + "/f.txt", "dir": outside, "inside": "in/f.txt", "up": "../outside", "magic": "/proc/self/cwd"}
	for name, to := range links {
		if err := os.Symlink(to, filepath.Join(r.dir, name)); err != nil {
			t.Fatal(err)
		}
		r.wantRefused(t, name, filesNotAFile)
	}
	for _, p := range []string{"dir/f.txt", "up/f.txt", "magic/f.txt"} {
		r.wantRefused(t, p, filesNotADirectory)
	}
	if _, a := r.list(t, "dir", "", false); a.refusal != filesNotADirectory {
		t.Errorf("a link listed: %+v", a)
	}
	es, _ := r.list(t, "", "", false)
	if entryNames(es) != "dir:link file:link in:directory inside:link magic:link up:link" {
		t.Errorf("%s", entryNames(es))
	}
}

// The kernel holds the walk too, without the rules for names.
func TestFilesWalkIsBeneath(t *testing.T) {
	r := newFilesRig(t)
	fd, _, code := r.src.openRoot(fileRoots[0])
	if code != "" {
		t.Fatal(code)
	}
	defer syscall.Close(fd)
	for _, name := range []string{"..", "../..", "/"} {
		if got, err := openat2(fd, name, oPath|syscall.O_DIRECTORY, resolveStep); !errors.Is(err, syscall.EXDEV) {
			if err == nil {
				syscall.Close(got)
			}
			t.Errorf("openat2 %q: %v", name, err)
		}
	}
}

// A folder swapped for a link while it is read never shows the outside.
func TestFilesSwapDuringTheWalk(t *testing.T) {
	r := newFilesRig(t)
	outside := filepath.Join(filepath.Dir(r.dir), "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "f.txt"), []byte("OUTSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.put(t, "d/f.txt", "inside")
	d, l, x := filepath.Join(r.dir, "d"), filepath.Join(r.dir, "l"), filepath.Join(r.dir, "x")
	if err := os.Symlink(outside, l); err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				// d is the folder, then the link, then the folder again.
				_ = os.Rename(d, x)
				_ = os.Rename(l, d)
				_ = os.Rename(d, l)
				_ = os.Rename(x, d)
			}
		}
	}()
	seen := map[string]int{}
	for i := 0; i < 2000; i++ {
		a := r.ask(t, request{Op: opFilesRead, Path: "d/f.txt"})
		if bytes.Contains(a.data, []byte("OUTSIDE")) {
			t.Error("the outside was read")
			break
		}
		seen[a.refusal]++
	}
	close(stop)
	<-done
	t.Logf("%v", seen)
}

// ---- names -----------------------------------------------------------------------------

func TestFilesBlockedNames(t *testing.T) {
	r := newFilesRig(t)
	secrets := []string{".ssh", ".gnupg", "id_rsa", "id_rsa.bak", "id_dsa", "id_ecdsa_sk", "id_ed25519", "authorized_keys2", "known_hosts",
		"server.pem", "x.key", "x.p12", "x.pfx", "x.jks", "x.keystore", "x.kdbx", "x.ovpn", "wg0.conf", "secring.gpg", "shadow", "shadow-", "gshadow",
		".htpasswd", "credentials.json", "x.credentials", "secrets.txt", "x.secret", "x.secrets", "x.token", "x.kubeconfig", "kubeconfig", "wallet.dat", "tailscaled.state"}
	for _, s := range secrets {
		for _, n := range []string{s, strings.ToUpper(s)} {
			r.put(t, "k/"+n, "FAKE")
			r.wantRefused(t, "k/"+n, filesBlocked)
			r.wantRefused(t, n+"/x", filesBlocked) // before the file system is asked
			if _, a := r.list(t, n, "", true); a.refusal != filesBlocked {
				t.Errorf("list %q: %+v", n, a)
			}
		}
	}
	r.put(t, "k/keys.txt", "free")
	if es, a := r.list(t, "k", "", true); entryNames(es) != "keys.txt:file" || a.end.LeftOut != 2*len(secrets) {
		t.Errorf("%s, left out %d of %d", entryNames(es), a.end.LeftOut, 2*len(secrets))
	}
	for _, p := range []string{"/etc", "/etc/x", "/", "/usr/share", "/opt/oarfish", "/opt", "/var", "/var/lib/oarfish", "/proc", "/sys", "/dev", "/boot/firmware", "/root", "/run/x"} {
		if !blockedPlace(p) {
			t.Errorf("%s is not blocked", p)
		}
	}
	for _, p := range []string{"/home", "/media", "/mnt", "/srv"} {
		if blockedPlace(p) {
			t.Errorf("%s is blocked", p)
		}
	}
	if _, _, code := r.src.openRoot(fileRoot{"x", "/etc"}); code != filesBlocked {
		t.Errorf("/etc as a root: %q", code)
	}
}

// The switch shows hidden entries; key stores stay out (R1.3).
func TestFilesHidden(t *testing.T) {
	r := newFilesRig(t)
	r.put(t, "ada/.profile", "x")
	r.put(t, "ada/.ssh/config", "x")
	r.put(t, "ada/.config/app/a", "x")
	r.put(t, "ada/b", "x")
	if es, a := r.list(t, "ada", "", false); entryNames(es) != "b:file" || a.end.LeftOut != 3 || a.end.Total != 1 {
		t.Errorf("%s %+v", entryNames(es), a.end)
	}
	if es, a := r.list(t, "ada", "", true); entryNames(es) != ".config:directory .profile:file b:file" || a.end.LeftOut != 1 {
		t.Errorf("%s %+v", entryNames(es), a.end)
	}
}

func TestFilesNamesOnDisk(t *testing.T) {
	r := newFilesRig(t)
	for _, n := range []string{"bad\xffutf8", "new\nline", "dir\u202etxt", "del\x7f", "<b>x", strings.Repeat("n", 255)} {
		r.put(t, n, "x")
	}
	if es, a := r.list(t, "", "", false); len(es) != 2 || es[0].Name != "<b>x" || a.end.LeftOut != 4 {
		t.Errorf("%q %+v", entryNames(es), a.end)
	}
}

func TestFilesPipeIsNotRead(t *testing.T) {
	r := newFilesRig(t)
	if err := syscall.Mkfifo(filepath.Join(r.dir, "pipe"), 0o644); err != nil {
		t.Skip(err)
	}
	r.wantRefused(t, "pipe", filesNotAFile)
	if es, _ := r.list(t, "", "", false); entryNames(es) != "pipe:other" {
		t.Errorf("%s", entryNames(es))
	}
}

// The vectors are shared with the broker and the service.
func TestPathVectors(t *testing.T) {
	data, err := os.ReadFile("../../internal/files/testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Roots   [][2]string `json:"roots"`
		Valid   []string    `json:"path_valid"`
		Invalid []string    `json:"path_invalid"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	for _, p := range v.Valid {
		if _, ok := pathElements(p); !ok {
			t.Errorf("%q refused", p)
		}
	}
	for _, p := range v.Invalid {
		if _, ok := pathElements(p); ok {
			t.Errorf("%q accepted", p)
		}
	}
	var roots [][2]string
	for _, r := range fileRoots {
		roots = append(roots, [2]string{r.id, r.path})
	}
	if !slices.Equal(roots, v.Roots) {
		t.Errorf("roots %v", roots)
	}
}

// ---- limits ----------------------------------------------------------------------------

func TestFilesPages(t *testing.T) {
	r := newFilesRig(t)
	const count = 2*pageEntries + 1
	for i := 0; i < count; i++ {
		r.put(t, fmt.Sprintf("d/%04d", i), "")
	}
	var got []string
	after, pages := "", 0
	for {
		es, a := r.list(t, "d", after, false)
		pages++
		for _, e := range es {
			got = append(got, e.Name)
		}
		if a.end.Total != count || len(es) == 0 || len(es) > pageEntries {
			t.Fatalf("%d entries, %+v", len(es), a.end)
		}
		if !a.end.More {
			break
		}
		after = es[len(es)-1].Name
	}
	if pages != 3 || len(got) != count || !slices.IsSorted(got) || len(slices.Compact(got)) != count {
		t.Errorf("%d pages, %d names", pages, len(got))
	}
	if a := r.ask(t, request{Op: opFilesList, Path: "d", After: "../x"}); a.refusal != filesPathInvalid {
		t.Errorf("%+v", a)
	}
	p := page{seen: maxEntries - 1}
	if !p.add("a") || p.add("b") {
		t.Error("the bound of a directory does not hold")
	}
}

func TestFilesSizes(t *testing.T) {
	r := newFilesRig(t)
	text := strings.Repeat("Grüße\n", maxView/8+1)[:maxView]
	r.put(t, "fits", text)
	r.put(t, "over", text+"x")
	if a := r.ask(t, request{Op: opFilesView, Path: "fits"}); a.refusal != "none" || string(a.data) != text {
		t.Errorf("1 MiB: %s, %d bytes", a.refusal, len(a.data))
	}
	if a := r.ask(t, request{Op: opFilesView, Path: "over"}); a.refusal != filesTooLarge {
		t.Errorf("one byte more: %s", a.refusal)
	}
	if a := r.ask(t, request{Op: opFilesRead, Path: "over"}); a.refusal != "none" || len(a.data) != maxView+1 {
		t.Errorf("download: %s, %d bytes", a.refusal, len(a.data))
	}
	r.put(t, "huge", "")
	if err := os.Truncate(filepath.Join(r.dir, "huge"), maxDownload+1); err != nil { // sparse
		t.Fatal(err)
	}
	r.wantRefused(t, "huge", filesTooLarge)
	r.put(t, "empty", "")
	if a := r.ask(t, request{Op: opFilesView, Path: "empty"}); a.refusal != "none" || a.end == nil || a.end.Bytes != 0 {
		t.Errorf("empty: %+v", a)
	}
}

func TestFilesNotText(t *testing.T) {
	r := newFilesRig(t)
	for name, body := range map[string]string{"nul": "a\x00b", "latin": "Gr\xfc\xdfe"} {
		r.put(t, name, body)
		if a := r.ask(t, request{Op: opFilesView, Path: name}); a.refusal != filesNotText || len(a.data) != 0 {
			t.Errorf("%s: %+v", name, a)
		}
		if a := r.ask(t, request{Op: opFilesRead, Path: name}); a.refusal != "none" || string(a.data) != body {
			t.Errorf("%s: %+v", name, a)
		}
	}
	r.put(t, "cut", strings.Repeat("a", maxPiece-1)+"ü") // a character across two pieces
	if a := r.ask(t, request{Op: opFilesView, Path: "cut"}); a.refusal != "none" || len(a.data) != maxPiece+1 {
		t.Errorf("cut: %s", a.refusal)
	}
}

type fakeFile struct {
	io.Reader
	changed bool
}

func (f *fakeFile) Close() error  { return nil }
func (f *fakeFile) Changed() bool { return f.changed }

func TestFilesThatChange(t *testing.T) {
	for name, c := range map[string]struct {
		size int64
		file *fakeFile
		code string
		end  string
	}{
		"shrunk":            {10, &fakeFile{Reader: strings.NewReader("abc")}, filesReadFailed, `"code":"files_read_failed","bytes":3,"changed":true`},
		"grown":             {3, &fakeFile{Reader: strings.NewReader("abcdef"), changed: true}, "none", `"code":"success","bytes":3,"changed":true`},
		"shrunk at a piece": {maxPiece + 5, &fakeFile{Reader: strings.NewReader(strings.Repeat("a", maxPiece))}, filesReadFailed, `"bytes":65536,"changed":true`},
	} {
		var m memStream
		code, _ := sendFile(&m, streamHeader{Kind: "binary", Size: c.size}, c.file, func(c string) (string, []string) { return c, nil })
		if code != c.code || !strings.Contains(m.String(), c.end) || strings.Contains(m.String(), "abcd") {
			t.Errorf("%s: %s", name, code)
		}
	}
}

// ---- mounts, as data only ----------------------------------------------------------------

func TestParseMounts(t *testing.T) {
	m, err := parseMounts(strings.NewReader(`36 35 98:0 / /mnt rw,noatime master:1 - ext4 /dev/x rw
37 35 98:1 /etc /srv rw - ext4 /dev/x rw
broken
38 35 0:44 / /mnt/share rw shared:2 master:3 - nfs4 host:/x rw
39 35 bad / /x rw - ext4 a b
`))
	if err != nil || len(m) != 3 || m[36] != (mountEntry{device{98, 0}, "/", "ext4", "/mnt"}) || m[37].root != "/etc" || m[38].fstype != "nfs4" {
		t.Errorf("%v %+v", err, m)
	}
}

func TestMountRule(t *testing.T) {
	dir := t.TempDir()
	sys, err := statx(-100, dir, 0)
	if err != nil {
		t.Skip(err)
	}
	h := &hostFiles{system: []string{dir}, mounts: map[uint64]mountEntry{}}
	drive := device{250, 7}
	for i, c := range []struct {
		dev  device
		root string
		fs   string
		want bool
	}{
		{drive, "/", "ext4", true}, {drive, "/", "vfat", true}, {drive, "/", "exfat", true}, {drive, "/", "btrfs", true},
		{drive, "/", "xfs", true}, {drive, "/", "f2fs", true}, {drive, "/", "ntfs3", true}, {drive, "/", "fuseblk", true},
		{drive, "/etc", "ext4", false}, {drive, "/", "nfs4", false}, {drive, "/", "cifs", false}, {drive, "/", "tmpfs", false},
		{drive, "/", "proc", false}, {drive, "/", "fuse.sshfs", false}, {drive, "/", "overlay", false},
		{sys.device(), "/", "ext4", false}, {sys.device(), "/etc", "ext4", false},
	} {
		h.mounts[uint64(i)] = mountEntry{c.dev, c.root, c.fs, ""}
		if got := h.mayEnter(statxBuf{MntID: uint64(i), DevMajor: c.dev.major, DevMinor: c.dev.minor}); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
	if h.mayEnter(statxBuf{MntID: 99, DevMajor: 250}) {
		t.Error("an unknown mount is entered")
	}
	h.mounted = true
	for root, want := range map[string]bool{"/mnt": true, "/@/mnt": true, "/@mnt": true, "/etc": false, "/": false, "/home": false} {
		h.mounts[50] = mountEntry{sys.device(), root, "ext4", ""}
		if got := h.rootAllowed(fileRoot{"mnt", "/mnt"}, statxBuf{MntID: 50, DevMajor: sys.DevMajor, DevMinor: sys.DevMinor}); got != want {
			t.Errorf("system folder %s as /mnt: %v", root, got)
		}
	}
}

// ---- the request file --------------------------------------------------------------------

func TestFilesRequestMembers(t *testing.T) {
	dir := t.TempDir()
	for body, ok := range map[string]bool{
		`"op":"files.roots","class":"files"`:                                                   true,
		`"op":"files.list","class":"files","root":"home"`:                                      true,
		`"op":"files.list","class":"files","root":"home","path":"a","after":"b","hidden":true`: true,
		`"op":"files.view","class":"files","root":"home","path":"a"`:                           true,
		`"op":"files.read","class":"files-transfer","root":"home","path":"a"`:                  true,
		`"op":"files.roots","class":"files","root":"home"`:                                     false,
		`"op":"files.list","class":"files"`:                                                    false,
		`"op":"files.view","class":"files","root":"home","path":"a","after":"b"`:               false,
		`"op":"files.view","class":"files","root":"home","path":"a","hidden":true`:             false,
		`"op":"worker.probe","class":"hostread","path":"a"`:                                    false,
		`"op":"files.view","class":"files","root":"home","path":"a","offset":1`:                false,
	} {
		p := filepath.Join(dir, testCID+".json")
		if err := os.WriteFile(p, []byte(`{"v":1,`+body+`,"correlation_id":"`+testCID+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := readRequest(p, testCID); (err == nil) != ok {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// The path of a request reaches neither the result file nor the journal.
func TestFilesRunWritesNoPath(t *testing.T) {
	r := newFilesRig(t)
	r.put(t, "ada-private/letter.txt", "x")
	savedFiles, savedStream := filesFrom, streamOut
	defer func() { filesFrom, streamOut = savedFiles, savedStream }()
	filesFrom = func() fileSource { return r.src }
	streamOut = func() (io.WriteCloser, error) { return &memStream{}, nil }
	dir := t.TempDir()
	for _, d := range []string{requestsIn, resultsOut} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	body := `{"v":1,"op":"files.read","class":"files-transfer","correlation_id":"` + testCID + `","root":"home","path":"ada-private/letter.txt"}`
	if err := os.WriteFile(filepath.Join(dir, requestsIn, testCID+".json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var se bytes.Buffer
	if code := run([]string{classTransfer}, dir, "", vendor{}, packageHost{}, time.Now, &se); code != exitOK {
		t.Fatal(code, se.String())
	}
	out, _ := os.ReadFile(filepath.Join(dir, resultsOut, testCID+".json"))
	if !bytes.Contains(out, []byte(`"refusal":"none"`)) || bytes.Contains(out, []byte("letter")) || bytes.Contains(out, []byte("ada")) || se.Len() != 0 {
		t.Errorf("%s %s", out, se.String())
	}
}

func FuzzCheckPath(f *testing.F) {
	for _, s := range []string{"", "a/b", "../x", ".ssh/x", "a\x00", "/etc", "a//b", "\u202e"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		el, code := checkPath(p)
		if code != "" {
			return
		}
		if strings.Join(el, "/") != p {
			t.Fatalf("%q became %q", p, el)
		}
		if p != "" && (!filepath.IsLocal(p) || filepath.Clean(p) != p) {
			t.Fatalf("%q accepted", p)
		}
		if slices.ContainsFunc(el, secretName) {
			t.Fatalf("%q accepted", p)
		}
	})
}

// F-3 widened: a network file system is entered only at /mnt/<name> of a
// share the broker named.
func TestShareMayBeEntered(t *testing.T) {
	h := &hostFiles{shares: []string{"nas"}}
	for _, c := range []struct {
		m    mountEntry
		want bool
	}{
		{mountEntry{root: "/", fstype: "cifs", point: "/mnt/nas"}, true},
		{mountEntry{root: "/", fstype: "nfs4", point: "/mnt/nas"}, true},
		{mountEntry{root: "/", fstype: "cifs", point: "/mnt/other"}, false},
		{mountEntry{root: "/", fstype: "cifs", point: "/home/nas"}, false},
		{mountEntry{root: "/", fstype: "tmpfs", point: "/mnt/nas"}, false},
		{mountEntry{root: "/", fstype: "fuse.sshfs", point: "/mnt/nas"}, false},
	} {
		if got := h.isShare(c.m); got != c.want {
			t.Errorf("%+v: %v", c.m, got)
		}
	}
}

// On NFS a rename has no flags; the way without them still replaces nothing.
func TestRenameWithoutFlags(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"a": "1", "b": "2"} {
		if err := os.WriteFile(dir+"/"+name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(dir+"/d", 0o755); err != nil {
		t.Fatal(err)
	}
	fd, err := syscall.Open(dir, syscall.O_RDONLY|syscall.O_DIRECTORY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	if err := renameNoFlags(fd, "a", fd, "b"); !errors.Is(err, syscall.EEXIST) {
		t.Fatalf("replaced: %v", err)
	}
	for _, c := range [][2]string{{"a", "c"}, {"d", "e"}} {
		if err := renameNoFlags(fd, c[0], fd, c[1]); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(dir + "/" + c[0]); !os.IsNotExist(err) {
			t.Errorf("%s stayed", c[0])
		}
		if _, err := os.Lstat(dir + "/" + c[1]); err != nil {
			t.Errorf("%s: %v", c[1], err)
		}
	}
}
