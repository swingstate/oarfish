package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
		{"schema 2", `{"schema_version":2,"lan":"on"}`, true, false},
		{"unknown version", `{"schema_version":3,"lan":"on"}`, false, true},
		{"schema 1 has no pending", `{"schema_version":1,"lan":"on","pending":{"kind":"lan_on","previous":"off"}}`, false, true},
		{"pending lan on", `{"schema_version":2,"lan":"on","pending":{"kind":"lan_on","previous":"off"}}`, true, false},
		{"pending lan off", `{"schema_version":2,"lan":"off","pending":{"kind":"lan_off","previous":"on"}}`, false, false},
		{"pending certificate", `{"schema_version":2,"lan":"on","pending":{"kind":"certificate","previous":"on"}}`, true, false},
		{"pending disagrees", `{"schema_version":2,"lan":"on","pending":{"kind":"lan_off","previous":"on"}}`, false, true},
		{"pending certificate disagrees", `{"schema_version":2,"lan":"on","pending":{"kind":"certificate","previous":"off"}}`, false, true},
		{"pending unknown kind", `{"schema_version":2,"lan":"on","pending":{"kind":"x","previous":"off"}}`, false, true},
		{"pending extra key", `{"schema_version":2,"lan":"on","pending":{"kind":"lan_on","previous":"off","x":1}}`, false, true},
		{"pending no previous", `{"schema_version":2,"lan":"on","pending":{"kind":"lan_on"}}`, false, true},
		{"notice", `{"schema_version":2,"lan":"off","notice":{"kind":"lan_on","at":"2026-11-30T12:00:00Z"}}`, false, false},
		{"notice bad time", `{"schema_version":2,"lan":"off","notice":{"kind":"lan_on","at":"yesterday"}}`, false, true},
		{"notice unknown kind", `{"schema_version":2,"lan":"off","notice":{"kind":"x","at":"2026-11-30T12:00:00Z"}}`, false, true},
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

func same(a, b Settings) bool {
	if a.LAN != b.LAN || (a.Pending == nil) != (b.Pending == nil) || (a.Notice == nil) != (b.Notice == nil) {
		return false
	}
	if a.Pending != nil && *a.Pending != *b.Pending {
		return false
	}
	return a.Notice == nil || a.Notice.Kind == b.Notice.Kind && a.Notice.At.Equal(b.Notice.At)
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte(`{"schema_version":1,"lan":"on"}`))
	f.Add([]byte(`{"schema_version":1,"lan":"off"}`))
	f.Add([]byte(`{"lan":null}`))
	f.Add([]byte(`{"schema_version":2,"lan":"on","pending":{"kind":"lan_on","previous":"off"},"notice":{"kind":"certificate","at":"2026-11-30T12:00:00Z"}}`))
	f.Add([]byte(`{"schema_version":2,"lan":"off","pending":{"kind":"lan_off","previous":"on"}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := Decode(data)
		if err != nil && s.LAN {
			t.Fatal("a refused file must never switch LAN on")
		}
		if err == nil {
			// Whatever decodes must survive its own encoding.
			again, err := Decode(Encode(s))
			if err != nil || !same(again, s) {
				t.Fatalf("round trip: %+v, %v", again, err)
			}
		}
	})
}

func TestPendingAndNoticeRoundTrip(t *testing.T) {
	at := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for _, in := range []Settings{
		{LAN: true},
		{LAN: true, Pending: &Pending{Kind: KindLANOn, Previous: false}},
		{LAN: false, Pending: &Pending{Kind: KindLANOff, Previous: true}, Notice: &Notice{Kind: KindCertificate, At: at}},
		{LAN: true, Pending: &Pending{Kind: KindCertificate, Previous: true}},
	} {
		got, err := Decode(Encode(in))
		if err != nil {
			t.Fatalf("Decode(Encode(%+v)): %v", in, err)
		}
		if got.LAN != in.LAN || (got.Pending == nil) != (in.Pending == nil) || (got.Notice == nil) != (in.Notice == nil) {
			t.Fatalf("round trip: got %+v, want %+v", got, in)
		}
		if in.Pending != nil && *got.Pending != *in.Pending {
			t.Fatalf("pending: got %+v, want %+v", *got.Pending, *in.Pending)
		}
		if in.Notice != nil && !got.Notice.At.Equal(in.Notice.At) {
			t.Fatalf("notice: got %+v, want %+v", *got.Notice, *in.Notice)
		}
	}
}

// SET1 (D-C119): schema 3 adds update_notice; schemas 1 and 2 are still read
// and mean "on".
func TestUpdateNoticeKey(t *testing.T) {
	for _, old := range []string{
		`{"schema_version":1,"lan":"on"}`,
		`{"schema_version":2,"lan":"on","notice":{"kind":"lan_off","at":"2027-01-02T03:04:05Z"}}`,
	} {
		s, err := Decode([]byte(old))
		if err != nil || !s.LAN || s.UpdateNoticeOff {
			t.Errorf("%s: %+v %v", old, s, err)
		}
	}
	for _, off := range []bool{false, true} {
		in := Settings{LAN: true, UpdateNoticeOff: off}
		got, err := Decode(Encode(in))
		if err != nil || got != in {
			t.Errorf("round trip %v: %+v %v", off, got, err)
		}
	}
	if got := string(Encode(Settings{UpdateNoticeOff: true})); got != `{"schema_version":3,"lan":"off","update_notice":"off"}`+"\n" {
		t.Errorf("file form %q", got)
	}
	for _, bad := range []string{
		`{"schema_version":1,"lan":"on","update_notice":"on"}`,
		`{"schema_version":2,"lan":"on","update_notice":"off"}`,
		`{"schema_version":3,"lan":"on"}`,
		`{"schema_version":3,"lan":"on","update_notice":""}`,
		`{"schema_version":3,"lan":"on","update_notice":false}`,
		`{"schema_version":3,"lan":"on","update_notice":"on","more":1}`,
		`{"schema_version":4,"lan":"on","update_notice":"on"}`,
		`{"schema_version":0,"lan":"on"}`,
	} {
		if s, err := Decode([]byte(bad)); err == nil || s != (Settings{}) {
			t.Errorf("%s was read: %+v", bad, s)
		}
	}
}

// Schema 4 (ADR 0012 A6 T-5): tailnet is written only while something of it
// is in the file; otherwise the file stays schema 3, which a release before
// G9.4 still reads.
func TestTailnetSchema(t *testing.T) {
	if got := string(Encode(Settings{LAN: true})); got != `{"schema_version":3,"lan":"on","update_notice":"on"}`+"\n" {
		t.Errorf("without tailnet: %s", got)
	}
	on := Settings{LAN: true, Tailnet: true}
	if got := string(Encode(on)); got != `{"schema_version":4,"lan":"on","update_notice":"on","tailnet":"on"}`+"\n" {
		t.Errorf("with tailnet: %s", got)
	}
	back := Settings{LAN: true, Notice: &Notice{Kind: KindTailnetOn, At: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}}
	if got := string(Encode(back)); got != `{"schema_version":4,"lan":"on","notice":{"kind":"tailnet_on","at":"2026-12-20T10:00:00Z"},"update_notice":"on","tailnet":"off"}`+"\n" {
		t.Errorf("a notice of tailnet: %s", got)
	}
	for _, s := range []Settings{on, back,
		{LAN: true, Tailnet: true, Pending: &Pending{Kind: KindTailnetOn, Previous: false}},
	} {
		got, err := Decode(Encode(s))
		if err != nil || got.Tailnet != s.Tailnet || (got.Pending == nil) != (s.Pending == nil) {
			t.Errorf("%+v: %+v %v", s, got, err)
		}
	}
	for _, bad := range []string{
		`{"schema_version":3,"lan":"on","update_notice":"on","tailnet":"on"}`,
		`{"schema_version":4,"lan":"on","update_notice":"on"}`,
		`{"schema_version":4,"lan":"on","update_notice":"on","tailnet":"yes"}`,
		`{"schema_version":3,"lan":"on","pending":{"kind":"tailnet_on","previous":"off"},"update_notice":"on"}`,
		`{"schema_version":4,"lan":"on","pending":{"kind":"tailnet_on","previous":"off"},"update_notice":"on","tailnet":"off"}`,
		`{"schema_version":4,"lan":"on","pending":{"kind":"tailnet_off","previous":"on"},"update_notice":"on","tailnet":"off"}`,
		`{"schema_version":6,"lan":"on","update_notice":"on","tailnet":"off"}`,
	} {
		if _, err := Decode([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// Schema 5 (ADR 0012 A7 H-2): written only while a change of the device name
// or its notice is in the file, and it never carries a name.
func TestHostnameSchema(t *testing.T) {
	at := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	for want, s := range map[string]Settings{
		`{"schema_version":5,"lan":"on","pending":{"kind":"hostname","previous":"on"},"update_notice":"on","tailnet":"off"}`:                 {LAN: true, Pending: &Pending{Kind: KindHostname, Previous: true}},
		`{"schema_version":5,"lan":"off","pending":{"kind":"hostname","previous":"off"},"update_notice":"on","tailnet":"off"}`:               {Pending: &Pending{Kind: KindHostname}},
		`{"schema_version":5,"lan":"on","notice":{"kind":"hostname","at":"2026-12-22T10:00:00Z"},"update_notice":"on","tailnet":"on"}`:       {LAN: true, Tailnet: true, Notice: &Notice{Kind: KindHostname, At: at}},
		`{"schema_version":5,"lan":"on","notice":{"kind":"hostname_kept","at":"2026-12-22T10:00:00Z"},"update_notice":"on","tailnet":"off"}`: {LAN: true, Notice: &Notice{Kind: KindHostnameKept, At: at}},
	} {
		if got := string(Encode(s)); got != want+"\n" {
			t.Errorf("encoded %s\nwant    %s", got, want)
		}
		got, err := Decode([]byte(want))
		if err != nil || !same(got, s) {
			t.Errorf("%s: %+v %v", want, got, err)
		}
	}
	// Once the change and its notice are gone, the file is the one an earlier
	// release reads.
	if got := string(Encode(Settings{LAN: true})); got != `{"schema_version":3,"lan":"on","update_notice":"on"}`+"\n" {
		t.Errorf("afterwards: %s", got)
	}
	for _, bad := range []string{
		`{"schema_version":4,"lan":"on","pending":{"kind":"hostname","previous":"on"},"update_notice":"on","tailnet":"off"}`,
		`{"schema_version":3,"lan":"on","notice":{"kind":"hostname","at":"2026-12-22T10:00:00Z"},"update_notice":"on"}`,
		`{"schema_version":5,"lan":"on","pending":{"kind":"hostname","previous":"off"},"update_notice":"on","tailnet":"off"}`,
		`{"schema_version":5,"lan":"on","pending":{"kind":"hostname_kept","previous":"on"},"update_notice":"on","tailnet":"off"}`,
		`{"schema_version":5,"lan":"on","pending":{"kind":"hostname","previous":"on","name":"x"},"update_notice":"on","tailnet":"off"}`,
		`{"schema_version":5,"lan":"on","pending":{"kind":"hostname","previous":"on"},"update_notice":"on"}`,
	} {
		if _, err := Decode([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
