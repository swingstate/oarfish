package host

import (
	"slices"
	"strings"
	"testing"
)

func FuzzParseSockets(f *testing.F) {
	for _, s := range []string{
		"h\n 0: 0100007F:2124 00000000:0000 0A 0:0 0:0 0 998 0 1\n",
		"h\n 0: 00000000000000000000000000000000:0016 00000000000000000000000000000000:0000 0A 0:0 0:0 0 0 0 5\n",
		"h\n 0: 00000000:14E9 00000000:0000 07 0:0 0:0 0 105 0 6\n", "", "\n\n", "h\n 0: zz:zz zz:zz 0A a b c d e\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, fam := range []string{FamilyTCP4, FamilyTCP6, FamilyUDP4, FamilyUDP6} {
			for _, fact := range parseSockets(data, fam, 998) {
				if fact.Family != fam || fact.Port < 1 || fact.Port > 65535 || fact.State != StateListening ||
					!slices.Contains([]string{ScopeAll, ScopeLoopback, ScopeSpecific}, fact.Scope) ||
					!slices.Contains([]string{OwnerRoot, OwnerOarfish, OwnerOther}, fact.Owner) || strings.ContainsAny(fact.Ref, " \n") {
					t.Fatalf("%q gave %+v", data, fact)
				}
			}
		}
	})
}

func FuzzParseDpkgStatus(f *testing.F) {
	for _, s := range []string{
		"Package: demo-fake\nStatus: install ok installed\nVersion: 1.2-3\n\n",
		"Package: demo-fake\nVersion: 1\n", "Package:\n", "", ":\n:\n", "Package: demo-fake\nStatus: install ok installed\nVersion: a b\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		for name, v := range parseDpkgStatus(data, map[string]bool{"demo-fake": true}) {
			if name != "demo-fake" || (v != "" && !versionPattern.MatchString(v)) {
				t.Fatalf("%q gave %s=%q", data, name, v)
			}
		}
	})
}
