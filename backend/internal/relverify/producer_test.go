package relverify

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// goBinary finds the go tool of the running toolchain.
func goBinary() string {
	p := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return "go"
}

func run(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out)
}

// TestProducerCompatibility proves that the package accepts what the release
// tooling produces. scripts/bundlegen is a separate module that backend tests
// cannot import, so this test builds it, makes throwaway roots, a release key
// and a component key with the shell helpers of scripts/lib.sh (minisign),
// makes a release of each bundle shape with the real scripts (bundlegen,
// stamp-installer.sh, sign-release.sh), signs the key list with two roots and
// the component set with the component key, and verifies the result with this
// package: the roots file, the key list, the release key, the manifest, the
// tarball and the set signature (ADR 0013).
//
// It is skipped unless OARFISH_RELVERIFY_PRODUCER=1, because it needs bash,
// minisign and a Go build of another module. The signing job of CI sets it
// (make test-relverify-producer), so it runs on every change there; when it is
// set, a missing tool is a failure, not a skip.
func TestProducerCompatibility(t *testing.T) {
	if os.Getenv("OARFISH_RELVERIFY_PRODUCER") != "1" {
		t.Skip("set OARFISH_RELVERIFY_PRODUCER=1 (make test-relverify-producer; the signing job of CI does)")
	}
	for _, tool := range []string{"bash", "minisign"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("%s is required when OARFISH_RELVERIFY_PRODUCER=1: %v", tool, err)
		}
	}
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	bundlegen := filepath.Join(tmp, "bundlegen")
	run(t, filepath.Join(repo, "scripts", "bundlegen"), goBinary(), "build", "-trimpath", "-o", bundlegen, ".")
	keys := filepath.Join(tmp, "keys")
	lib := filepath.Join(repo, "scripts", "lib.sh")
	run(t, repo, "bash", "-c", `source "$1"; throwaway_trust "$2"`, "-", lib, keys)
	rootsFile, err := os.ReadFile(filepath.Join(keys, "roots.pub"))
	if err != nil {
		t.Fatal(err)
	}
	roots, err := trustkey.ParseRoots(rootsFile)
	if err != nil {
		t.Fatalf("the roots file of the shell helpers: %v", err)
	}

	// Real ELF headers for the programs; the bytes after them are text.
	set := filepath.Join(tmp, "set")
	if err := os.Mkdir(set, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"oarfish-update-helper", "oarfish-broker"} {
		if err := os.WriteFile(filepath.Join(set, n), elfStub(n+" producer test"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"oarfish-update-helper.service", "oarfish-update-helper.socket", "oarfish-update-recover.service",
		"oarfish-broker.service", "oarfish-broker.socket"} {
		b, err := os.ReadFile(filepath.Join(repo, "install", u))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(set, u), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, "oarfish"), elfStub("oarfish producer test"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := strings.Split(strings.TrimSpace(run(t, repo, bundlegen, "sethash", "-dir", set)), "\n")
	setHash := out[len(out)-1] // the file lines go to standard error, the hash is the last line
	line := filepath.Join(tmp, "set-line")
	if err := os.WriteFile(line, []byte("component-set 7 "+setHash+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	setSig := filepath.Join(tmp, "7.sig")
	run(t, repo, "bash", "-c", `source "$1"; throwaway_sign "$2" "$3" "$4"`, "-", lib, filepath.Join(keys, "component.key"), line, setSig)
	compID := strings.ToLower(strings.TrimSpace(run(t, repo, "bash", "-c", `source "$1"; pub_id "$2"`, "-", lib, filepath.Join(keys, "component.pub"))))

	const commit = "0123456789abcdef0123456789abcdef01234567"
	shapes := []struct {
		name       string
		version    string
		components bool
	}{
		{"legacy", "0.1.0-test.1", false},
		{"components", "0.1.0-test.2", true},
	}
	sawShape := map[bool]bool{}
	for _, sh := range shapes {
		t.Run(sh.name, func(t *testing.T) {
			dir := filepath.Join(tmp, sh.name)
			args := []string{"bundle",
				"-binary", filepath.Join(tmp, "oarfish"), "-license", filepath.Join(repo, "LICENSE"),
				"-notices", filepath.Join(repo, "THIRD_PARTY_NOTICES.txt"), "-unit", filepath.Join(repo, "install", "oarfish.service"),
				"-version", sh.version, "-commit", commit, "-epoch", "1700000000", "-out", dir}
			if sh.components {
				args = append(args, "-components-dir", set, "-components-protocol", "2", "-roots-version", "1",
					"-set-number", "7", "-set-sig", setSig, "-components-key-id", compID,
					"-min-installed-version", "0.1.0-test.0", "-requires-helper-protocol", "1")
			}
			run(t, repo, bundlegen, args...)
			if err := os.WriteFile(filepath.Join(dir, "sbom.json"), []byte("{\"fixture\":true}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			run(t, repo, "bash", filepath.Join(repo, "scripts", "stamp-installer.sh"), sh.version, filepath.Join(dir, "install.sh"))
			run(t, repo, "bash", "-c", `source "$1"; throwaway_list "$2" "$3" 4 release:release:valid component:components:valid "root1 root3"`,
				"-", lib, keys, dir)
			bundle := "oarfish_" + sh.version + "_linux_arm64.tar.gz"
			run(t, repo, bundlegen, "checksums", "-dir", dir, bundle, "install.sh", "manifest.json", "sbom.json", KeyListName)
			relKey, err := os.ReadFile(filepath.Join(keys, "release.key"))
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", filepath.Join(repo, "scripts", "sign-release.sh"), dir)
			cmd.Env = append(os.Environ(), "OARFISH_RELEASE_SIGNING_KEY="+string(relKey))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("sign-release.sh: %v\n%s", err, out)
			}
			// The producer's own check agrees that the release is well formed.
			run(t, repo, bundlegen, "check", "-dir", dir, "-roots", filepath.Join(keys, "roots.pub"))

			read := func(n string) []byte {
				b, err := os.ReadFile(filepath.Join(dir, n))
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			var sigs [][]byte
			matches, _ := filepath.Glob(filepath.Join(dir, KeyListName+SigSuffix+"*"))
			for _, m := range matches {
				b, _ := os.ReadFile(m)
				sigs = append(sigs, b)
			}
			list, err := VerifyKeyList(read(KeyListName), sigs, roots)
			if err != nil {
				t.Fatalf("VerifyKeyList: %v (%s)", err, detail(err))
			}
			if list.ListVersion != 4 || len(sigs) != 2 {
				t.Fatalf("list %d, %d signatures", list.ListVersion, len(sigs))
			}
			md := Metadata{Keys: list, Version: sh.version, Architecture: "arm64",
				Checksums: read("checksums.txt"), Signature: read("checksums.txt.sig"), Manifest: read("manifest.json")}
			rel, err := VerifyMetadata(md)
			if err != nil {
				t.Fatalf("VerifyMetadata: %v (%s)", err, detail(err))
			}
			if (rel.Manifest.Components != nil) != sh.components {
				t.Fatal("shape")
			}
			sawShape[sh.components] = true
			if sh.components {
				c := rel.Manifest.Components
				if c.KeyID != compID || c.Protocol != 2 || c.RootsVersion != 1 || c.SetNumber != 7 || len(c.Files) != 7 ||
					rel.Manifest.Requirements.MinInstalledVersion != "0.1.0-test.0" || rel.Manifest.Requirements.HelperProtocol != 1 {
					t.Fatalf("optional fields: %+v %+v", rel.Manifest.Requirements, c)
				}
				if err := CheckUpgrade(mustVersion(t, "0.1.0-test.1"), rel.Manifest, 1); err != nil {
					t.Fatal(err)
				}
				h, err := rel.Manifest.SetHash()
				if err != nil || h != setHash {
					t.Fatalf("the set hash of relverify %s, of bundlegen %s (%v)", h, setHash, err)
				}
			}
			for _, n := range []string{"install.sh", "sbom.json"} {
				if _, ok := rel.Checksums.Hash(n); !ok {
					t.Errorf("%s not exposed", n)
				}
			}
			bundleBytes := read(bundle)
			if err := rel.CheckBundle(SumHex(bundleBytes), int64(len(bundleBytes))); err != nil {
				t.Fatal(err)
			}
			sink := newMemSink()
			if err := Inspect(bytes.NewReader(bundleBytes), rel.Manifest, nil); err != nil {
				t.Fatalf("Inspect (verify only): %v (%s)", err, detail(err))
			}
			if err := Inspect(bytes.NewReader(bundleBytes), rel.Manifest, sink); err != nil {
				t.Fatalf("Inspect: %v (%s)", err, detail(err))
			}
			want := 4
			if sh.components {
				want = 12
				id, err := VerifySet(rel.Manifest.Components.SetNumber, setHash, sink.files[SetSignatureName], list)
				if err != nil || id != compID {
					t.Fatalf("VerifySet: %v (%s), id %s", err, detail(err), id)
				}
			}
			if len(sink.finished) != want {
				t.Fatalf("%d files finished, want %d", len(sink.finished), want)
			}

			// And the producer's output is refused when it is changed.
			flipped := append([]byte(nil), bundleBytes...)
			flipped[len(flipped)/2] ^= 0xff
			wantCode(t, rel.CheckBundle(SumHex(flipped), int64(len(flipped))), CodeChecksumMismatch)
			md.Checksums = append(append([]byte(nil), md.Checksums...), ' ')
			_, err = VerifyMetadata(md)
			wantCode(t, err, CodeSignatureInvalid)
		})
	}
	if !sawShape[true] || !sawShape[false] {
		t.Fatal("both bundle shapes must be exercised")
	}
}
