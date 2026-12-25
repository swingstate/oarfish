package relverify

import "testing"

func TestVerifyAppList(t *testing.T) {
	r := newRelease(t, "0.1.0-test.1", true)
	apps := newTestKey(t, "apps")
	l := testList(t, r.key, r.comp)
	l.Keys = append(l.Keys, ListedKey{ID: apps.key.PrintedID(), Key: apps.key, Scope: ScopeApps})
	list := []byte(`{"list_number":3}`)
	sig := apps.sign(AppListLine(3, SumHex(list)))
	if err := VerifyAppList(3, list, sig, l); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"another number": VerifyAppList(4, list, sig, l),
		"other bytes":    VerifyAppList(3, []byte(`{"list_number":3 }`), sig, l),
		"unsigned":       VerifyAppList(3, list, nil, l),
		"component key":  VerifyAppList(3, list, r.comp.sign(AppListLine(3, SumHex(list))), l),
		"set line":       VerifyAppList(3, list, apps.sign(SetLine(3, SumHex(list))), l),
		"no key list":    VerifyAppList(3, list, sig, nil),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	l.Keys[len(l.Keys)-1].Revoked = true
	if VerifyAppList(3, list, sig, l) == nil {
		t.Error("revoked key: accepted")
	}
}
