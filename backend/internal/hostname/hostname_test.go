package hostname

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type vector struct {
	Valid   []string `json:"valid"`
	Invalid []string `json:"invalid"`
}

func loadVector(t testing.TB) vector {
	t.Helper()
	data, err := os.ReadFile("testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vector
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Valid) < 5 || len(v.Invalid) < 20 {
		t.Fatal("the vector lost its cases")
	}
	return v
}

func TestValidFollowsTheVector(t *testing.T) {
	v := loadVector(t)
	for _, n := range v.Valid {
		if !Valid(n) {
			t.Errorf("%q must be valid", n)
		}
	}
	for _, n := range v.Invalid {
		if Valid(n) {
			t.Errorf("%q must be invalid", n)
		}
	}
}

func TestReadStatic(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if got, err := ReadStatic(write("ok", "oarfish-test\n")); err != nil || got != "oarfish-test" {
		t.Errorf("got %q, %v", got, err)
	}
	if got, err := ReadStatic(write("bare", "oarfish-test")); err != nil || got != "oarfish-test" {
		t.Errorf("without a line end: %q, %v", got, err)
	}
	for name, content := range map[string]string{
		"empty": "", "two": "a\nb\n", "upper": "Oarfish\n", "dot": "oarfish.example\n", "space": "oarfish \n",
		"long": string(make([]byte, 300)),
	} {
		if _, err := ReadStatic(write(name, content)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ReadStatic(filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing file was accepted")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(filepath.Join(dir, "ok"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStatic(link); err == nil {
		t.Error("a link was followed")
	}
	if _, err := ReadStatic(dir); err == nil {
		t.Error("a directory was accepted")
	}
}

// FuzzValid: a name that passes holds nothing but the 37 characters, and the
// rule never panics.
func FuzzValid(f *testing.F) {
	v := loadVector(f)
	for _, n := range append(v.Valid, v.Invalid...) {
		f.Add(n)
	}
	f.Fuzz(func(t *testing.T, name string) {
		if !Valid(name) {
			return
		}
		if len(name) < 1 || len(name) > MaxLen {
			t.Fatalf("length %d passed", len(name))
		}
		for i := 0; i < len(name); i++ {
			c := name[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				t.Fatalf("%q passed with %q", name, c)
			}
		}
	})
}
