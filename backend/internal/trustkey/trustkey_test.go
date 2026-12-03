package trustkey

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

const (
	repoRoots    = "../../../release/oarfish-roots.pub"
	alphaKey     = "../../../release/oarfish-release.pub"
	throwawayKey = "../../../scripts/bundlegen/testdata/throwaway.pub"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The embedded copy must equal the committed roots file. The same rule is
// enforced for CI by scripts/check-helper-key.sh.
func TestEmbeddedCopyEqualsRootsFile(t *testing.T) {
	if !bytes.Equal(rootsFile, read(t, repoRoots)) {
		t.Fatal("embedded roots differ from release/oarfish-roots.pub")
	}
}

// The three roots of D-C116: version 1, threshold 2, the ids the owner noted.
func TestEmbeddedRoots(t *testing.T) {
	r, err := EmbeddedRoots()
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != 1 || r.Threshold != 2 || len(r.Keys) != 3 {
		t.Fatalf("roots version %d, threshold %d, %d keys", r.Version, r.Threshold, len(r.Keys))
	}
	for i, want := range []string{"532CADCF1012F6C8", "2CA59375C4BAAEEA", "7B0C6CB921CAB341"} {
		if r.Keys[i].PrintedID() != want {
			t.Fatalf("root %d is %s, want %s", i+1, r.Keys[i].PrintedID(), want)
		}
		if _, ok := r.Find(strings.ToLower(want)); !ok {
			t.Fatalf("Find(%s) failed", want)
		}
	}
	if _, ok := r.Find("0000000000000000"); ok {
		t.Fatal("Find accepted an unknown id")
	}
}

// The convention: ID() is the upper-case id of the comment line, lower-cased.
// The comment line is where minisign prints it. The throwaway key of the
// bundlegen fixtures has the opposite byte pattern in the file, so a missing
// reversal would show.
func TestIDFollowsTheCommentLineConvention(t *testing.T) {
	tests := []struct {
		name, path, want string
	}{
		{"alpha release key", alphaKey, "11f1c52777090bfc"},
		{"bundlegen throwaway fixture", throwawayKey, "82ae01312ca8ea61"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := read(t, tt.path)
			k, err := Parse(file)
			if err != nil {
				t.Fatal(err)
			}
			if got := k.ID(); got != tt.want {
				t.Fatalf("ID() = %s, want %s", got, tt.want)
			}
			comment := strings.SplitN(string(file), "\n", 2)[0]
			if !strings.HasSuffix(comment, " "+k.PrintedID()) {
				t.Fatalf("comment line %q does not end in the upper-case id", comment)
			}
		})
	}
}

func TestParseRefuses(t *testing.T) {
	good := string(read(t, alphaKey))
	payload := func(mutate func([]byte) []byte) string {
		p, _ := base64.StdEncoding.DecodeString(strings.Split(good, "\n")[1])
		return "untrusted comment: x\n" + base64.StdEncoding.EncodeToString(mutate(p)) + "\n"
	}
	tests := map[string]string{
		"empty":             "",
		"one line":          "untrusted comment: x\n",
		"no comment":        strings.SplitN(good, "\n", 2)[1],
		"three lines":       good + "extra\n",
		"wrong comment":     "comment: x\n" + strings.Split(good, "\n")[1] + "\n",
		"not base64":        "untrusted comment: x\n!!!!\n",
		"prehashed ED":      payload(func(p []byte) []byte { p[1] = 'D'; return p }),
		"unknown algorithm": payload(func(p []byte) []byte { p[0] = 'X'; return p }),
		"short payload":     payload(func(p []byte) []byte { return p[:len(p)-1] }),
		"long payload":      payload(func(p []byte) []byte { return append(p, 0) }),
		"oversized file":    good + strings.Repeat("a", 600),
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(in)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestParseAcceptsMissingFinalNewline(t *testing.T) {
	if _, err := Parse(bytes.TrimSuffix(read(t, alphaKey), []byte("\n"))); err != nil {
		t.Fatal(err)
	}
}

// testLine is the key line of a throwaway key made from label, with the id
// bytes taken from the seed. Nothing here is a real key.
func testLine(label string) (string, string) {
	seed := sha256.Sum256([]byte("trustkey test " + label))
	pub := ed25519.NewKeyFromSeed(seed[:]).Public().(ed25519.PublicKey)
	payload := append(append([]byte("Ed"), seed[24:32]...), pub...)
	line := base64.StdEncoding.EncodeToString(payload)
	k, err := ParseLine(line)
	if err != nil {
		panic(err)
	}
	return k.PrintedID(), line
}

func rootsText(version, threshold string, labels ...string) string {
	var b strings.Builder
	b.WriteString("oarfish-roots 1\nroots_version " + version + "\nthreshold " + threshold + "\n")
	for _, l := range labels {
		id, line := testLine(l)
		b.WriteString("root " + id + " " + line + "\n")
	}
	return b.String()
}

func TestParseRoots(t *testing.T) {
	r, err := ParseRoots([]byte(rootsText("7", "3", "a", "b", "c", "d")))
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != 7 || r.Threshold != 3 || len(r.Keys) != 4 {
		t.Fatalf("parsed %+v", r)
	}
	idA, lineA := testLine("a")
	_, lineB := testLine("b")
	good := rootsText("1", "2", "a", "b", "c")
	tests := map[string]string{
		"empty":                 "",
		"no final line feed":    strings.TrimSuffix(good, "\n"),
		"carriage return":       strings.ReplaceAll(good, "\n", "\r\n"),
		"other header":          strings.Replace(good, "oarfish-roots 1", "oarfish-roots 2", 1),
		"version zero":          rootsText("0", "2", "a", "b", "c"),
		"version leading zero":  rootsText("01", "2", "a", "b", "c"),
		"version not a number":  rootsText("x", "2", "a", "b", "c"),
		"version negative":      rootsText("-1", "2", "a", "b", "c"),
		"threshold one":         rootsText("1", "1", "a", "b", "c"),
		"threshold above count": rootsText("1", "4", "a", "b", "c"),
		"one root":              rootsText("1", "2", "a"),
		"nine roots":            rootsText("1", "2", "a", "b", "c", "d", "e", "f", "g", "h", "i"),
		"root twice":            rootsText("1", "2", "a", "a", "c"),
		"id lower case":         strings.Replace(good, idA, strings.ToLower(idA), 1),
		"id of another key":     strings.Replace(good, lineA, lineB, 1),
		"extra field":           strings.Replace(good, lineA, lineA+" x", 1),
		"double space":          strings.Replace(good, "root "+idA, "root  "+idA, 1),
		"comment line":          good + "# comment\n",
		"blank line":            good + "\n",
		"order swapped":         strings.Replace(good, "roots_version 1\nthreshold 2", "threshold 2\nroots_version 1", 1),
		"oversized":             good + strings.Repeat("x", 2048),
	}
	for name, in := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseRoots([]byte(in)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestFloor(t *testing.T) {
	// The embedded list 1 and its two signatures (relverify verifies them).
	if list, sigs, ok := Floor(); !ok || len(list) == 0 || len(sigs) != 2 {
		t.Fatalf("Floor: ok %v, %d bytes, %d signatures", ok, len(list), len(sigs))
	}
	fsys := fstest.MapFS{
		"floor/.keep":             {Data: []byte("x")},
		"floor/release-keys.json": {Data: []byte("{}")},
		"floor/release-keys.json.sig.10D92EDB5C1AEA1A": {Data: []byte("sig1")},
		"floor/release-keys.json.sig.2C7310B6ED516135": {Data: []byte("sig2")},
		"floor/other": {Data: []byte("ignored")},
	}
	list, sigs, ok := floorFrom(fsys)
	if !ok || string(list) != "{}" || len(sigs) != 2 || string(sigs["2C7310B6ED516135"]) != "sig2" {
		t.Fatalf("floorFrom: ok %v, list %q, sigs %v", ok, list, sigs)
	}
	delete(fsys, "floor/release-keys.json")
	if _, _, ok := floorFrom(fsys); ok {
		t.Fatal("signatures without a list are no floor")
	}
}

func FuzzParseRoots(f *testing.F) {
	f.Add([]byte(rootsText("1", "2", "a", "b", "c")))
	f.Add(rootsFile)
	f.Fuzz(func(t *testing.T, b []byte) {
		r, err := ParseRoots(b)
		if err != nil {
			return
		}
		if r.Version < 1 || r.Threshold < 2 || r.Threshold > len(r.Keys) || len(r.Keys) > 8 {
			t.Fatalf("accepted %+v", r)
		}
	})
}
