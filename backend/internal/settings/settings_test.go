package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		lan      bool
		bad      bool
	}{
		{"on", `{"schema_version":1,"lan":"on"}`, true, false},
		{"off", `{"schema_version":1,"lan":"off"}`, false, false},
		{"space and order", ` { "lan" : "on" , "schema_version" : 1 } `, true, false},
		{"unknown key", `{"schema_version":1,"lan":"on","extra":1}`, false, true},
		{"unknown version", `{"schema_version":2,"lan":"on"}`, false, true},
		{"no version", `{"lan":"on"}`, false, true},
		{"no lan", `{"schema_version":1}`, false, true},
		{"bad value", `{"schema_version":1,"lan":"yes"}`, false, true},
		{"upper case", `{"schema_version":1,"lan":"ON"}`, false, true},
		{"bool", `{"schema_version":1,"lan":true}`, false, true},
		{"trailing", `{"schema_version":1,"lan":"on"} {}`, false, true},
		{"empty", ``, false, true},
		{"not json", `lan=on`, false, true},
		{"too large", `{"schema_version":1,"lan":"on","x":"` + strings.Repeat("a", maxSize) + `"}`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Decode([]byte(tc.in))
			if (err != nil) != tc.bad {
				t.Fatalf("err = %v, want bad=%v", err, tc.bad)
			}
			if got.LAN != tc.lan {
				t.Fatalf("LAN = %v, want %v", got.LAN, tc.lan)
			}
		})
	}
}

func TestLoadAbsentIsOff(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil || s.LAN {
		t.Fatalf("absent file: %+v, %v; want off and no error", s, err)
	}
}

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, Settings{LAN: true}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v; want 0600", fi.Mode().Perm(), err)
	}
	if s, err := Load(dir); err != nil || !s.LAN {
		t.Fatalf("Load = %+v, %v", s, err)
	}
	if err := Save(dir, Settings{}); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(dir); err != nil || s.LAN {
		t.Fatalf("Load after off = %+v, %v", s, err)
	}
}

func TestLoadRefusedFileIsOffWithError(t *testing.T) {
	dir := t.TempDir()
	for _, content := range []string{`{"schema_version":1,"lan":"on","x":1}`, `garbage`, ``} {
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load(dir)
		if err == nil || s.LAN {
			t.Fatalf("%q: %+v, %v; want off and an error", content, s, err)
		}
	}
}

func TestLoadRefusesALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "elsewhere")
	if err := os.WriteFile(target, Encode(Settings{LAN: true}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, FileName)); err != nil {
		t.Skip("no symlinks here")
	}
	if s, err := Load(dir); err == nil || s.LAN {
		t.Fatalf("a link must be refused: %+v, %v", s, err)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte(`{"schema_version":1,"lan":"on"}`))
	f.Add([]byte(`{"schema_version":1,"lan":"off"}`))
	f.Add([]byte(`{"lan":null}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := Decode(data)
		if err != nil && s.LAN {
			t.Fatal("a refused file must never switch LAN on")
		}
		if err == nil {
			// Whatever decodes must survive its own encoding.
			again, err := Decode(Encode(s))
			if err != nil || again != s {
				t.Fatalf("round trip: %+v, %v", again, err)
			}
		}
	})
}
