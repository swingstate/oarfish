package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func readRepo(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The broker's units are the ones install/ ships; the exact text is also held
// by scripts/check-units.sh and the helper's accepted forms (the helper's own
// TestInstallUnitsAreTheFirstForms). What the code relies on is in them: the
// socket path, the grants directory that outlives the broker, the writable
// paths named one by one under ReadOnlyPaths=/run (P-SPK1-1, P-SPK1-2), and
// the memory limits that the Argon2id hash needs (ADR 0014 S3).
func TestUnitFilesCarryWhatTheCodeRelies(t *testing.T) {
	service := readRepo(t, "install/oarfish-broker.service")
	socket := readRepo(t, "install/oarfish-broker.socket")
	for _, line := range []string{
		"ExecStart=/usr/libexec/oarfish-broker serve\n",
		"ReadOnlyPaths=/run\n",
		"StateDirectory=oarfish-broker\n",
		"StateDirectoryMode=0700\n",
		"RuntimeDirectory=oarfish-broker/grants\n",
		"RuntimeDirectoryMode=0700\n",
		"RuntimeDirectoryPreserve=yes\n",
		"MemoryMax=64M\n",
	} {
		if !strings.Contains(service, line) {
			t.Errorf("oarfish-broker.service lacks %q", strings.TrimSuffix(line, "\n"))
		}
	}
	if !strings.Contains(socket, "ListenStream=/run/oarfish-broker/broker.sock\n") {
		t.Error("ListenStream changed")
	}
	if want := "RuntimeDirectory=" + strings.TrimPrefix(grantsDir, "/run/") + "\n"; !strings.Contains(service, want) {
		t.Errorf("the unit's RuntimeDirectory= does not make %s", grantsDir)
	}
	if want := "StateDirectory=" + strings.TrimPrefix(stateDir, "/var/lib/") + "\n"; !strings.Contains(service, want) {
		t.Errorf("the unit does not make %s writable", stateDir)
	}
}

// The broker's codes are the closed set of section 8 of 0011-current.md (the
// bullets of the closed set, as built on main), plus nothing and minus nothing.
func TestCodesMatchTheDocument(t *testing.T) {
	doc := readRepo(t, "docs/adr/0011-current.md")
	_, sec, ok := strings.Cut(doc, "\n## 8. Error codes\n")
	if !ok {
		t.Fatal("section 8 not found")
	}
	sec, _, _ = strings.Cut(sec, "\nThe client's own")
	re := regexp.MustCompile("`([a-z_]+)`")
	var fromDoc []string
	for _, line := range strings.Split(sec, "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		// Only the words before the first colon-free explanation of the
		// `internal` bullet are codes; the bullets list codes in backticks only.
		for _, m := range re.FindAllStringSubmatch(line, -1) {
			if !slices.Contains(fromDoc, m[1]) {
				fromDoc = append(fromDoc, m[1])
			}
		}
	}
	var ours []string
	for _, c := range allCodes {
		ours = append(ours, string(c))
	}
	slices.Sort(fromDoc)
	slices.Sort(ours)
	if !slices.Equal(fromDoc, ours) {
		t.Fatalf("codes of 0011-current.md section 8: %v\nbroker: %v", fromDoc, ours)
	}
}
