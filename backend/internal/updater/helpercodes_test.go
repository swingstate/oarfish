package updater

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The closed error set of the helper is the list of ADR 0010 section 8 (the
// helper's own test compares it with the helper). helperCodes must hold every
// code of it, or the service turns that answer into internal: the TR1a codes
// were missing once. A code added to the ADR without a line in helperCodes, or
// without a text, fails here.
func TestHelperCodesHoldTheWholeClosedSet(t *testing.T) {
	adr, err := os.ReadFile("../../../docs/adr/0010-current.md")
	if err != nil {
		t.Fatal(err)
	}
	var line string
	for _, l := range strings.Split(string(adr), "\n") {
		if strings.HasPrefix(l, "`bad_request`, `busy`,") {
			line = l
		}
	}
	if line == "" {
		t.Fatal("the list of the error codes is not in 0010-current.md")
	}
	want := map[Code]bool{}
	for _, m := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(line, -1) {
		want[Code(m[1])] = true
	}
	if len(want) < 28 {
		t.Fatalf("read %d codes from the ADR, want at least 28", len(want))
	}
	for c := range want {
		if !helperCodes[c] {
			t.Errorf("code %s of the helper's closed set is not in helperCodes", c)
		}
		if Text(c) == Text(CodeInternal) && c != CodeInternal {
			t.Errorf("code %s has no text of its own", c)
		}
	}
	for c := range helperCodes {
		if !want[c] {
			t.Errorf("helperCodes holds %s, which the ADR does not list", c)
		}
	}
}
