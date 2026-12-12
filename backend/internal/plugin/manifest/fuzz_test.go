package manifest

import (
	"testing"
)

// FuzzDecode: the decoder never panics, is deterministic, and what it accepts
// has the properties the rules promise.
func FuzzDecode(f *testing.F) {
	base, texts := probeFiles(f)
	f.Add(base)
	for _, c := range refusalCases {
		if c.data != nil && c.texts == nil && c.vocab == nil && c.supported == nil {
			f.Add(c.data(f, base))
		}
	}
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"manifest_schema":1}`))
	v := product(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		m1, err1 := Decode(data, texts, v, Product)
		m2, err2 := Decode(data, texts, v, Product)
		if (err1 == nil) != (err2 == nil) || CodeOf(err1) != CodeOf(err2) {
			t.Fatalf("not deterministic: %v / %v", err1, err2)
		}
		if err1 != nil {
			if CodeOf(err1) == "" {
				t.Fatalf("error without a code: %v", err1)
			}
			_ = err1.Error()
			return
		}
		if m1 == nil || m2 == nil || m1.ID != m2.ID {
			t.Fatal("accepted without a manifest")
		}
		if len(data) > 16<<10 || !reID.MatchString(m1.ID) || m1.Schema != Schema || m1.Publisher != "first_party" {
			t.Fatalf("accepted a manifest that breaks a rule: %+v", m1)
		}
		if len(m1.Contributions) == 0 || m1.StateMaxBytes > 1<<20 || !m1.KeepsPackages {
			t.Fatalf("accepted a manifest that breaks a rule: %+v", m1)
		}
		if len(m1.Texts["de"]) != len(m1.Texts["en"]) {
			t.Fatal("locale keys differ")
		}
	})
}
