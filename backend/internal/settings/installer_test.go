package settings

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The installer writes settings.json itself (install/install.sh,
// write_lan_setting). The function is run as it stands there, and what it writes
// is read by Decode.
func TestTheServiceReadsWhatTheInstallerWrites(t *testing.T) {
	script, err := os.ReadFile("../../../install/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(script), "\nwrite_lan_setting() {\n")
	body, _, closed := strings.Cut(rest, "\n}\n")
	if !found || !closed {
		t.Fatal("write_lan_setting is not in install.sh")
	}
	run := func(dir, option string) Settings {
		t.Helper()
		sh := "set -eu\nas_service() { \"$@\"; }\nsay() { :; }\ndie() { echo \"$1\" >&2; exit 1; }\n" +
			"write_lan_setting() {\n" + body + "\n}\nwrite_lan_setting\n"
		cmd := exec.Command("/bin/sh", "-c", sh)
		cmd.Env = append(os.Environ(), "STATE_DIR="+dir, "LAN_OPT="+option, "SERVICE_USER=oarfish")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("installer: %v: %s", err, out)
		}
		data, err := os.ReadFile(filepath.Join(dir, FileName))
		if err != nil {
			t.Fatal(err)
		}
		s, err := Decode(data)
		if err != nil {
			t.Fatalf("Decode(%s): %v", data, err)
		}
		return s
	}

	if s := run(t.TempDir(), ""); !s.LAN || s.UpdateNoticeOff {
		t.Fatalf("new file = %+v", s)
	}
	for _, tc := range []struct {
		file      string
		noticeOff bool
	}{
		{`{"schema_version":1,"lan":"on"}` + "\n", false},
		{`{"schema_version":2,"lan":"on","pending":{"kind":"lan_on","previous":"off"}}` + "\n", false},
		{string(Encode(Settings{LAN: true, UpdateNoticeOff: true, Pending: &Pending{Kind: KindLANOn},
			Notice: &Notice{Kind: KindCertificate}})), true},
		{string(Encode(Settings{LAN: true})), false},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(tc.file), 0o600); err != nil {
			t.Fatal(err)
		}
		s := run(dir, "off")
		if s.LAN || s.UpdateNoticeOff != tc.noticeOff || s.Pending != nil || s.Notice != nil {
			t.Errorf("over %s = %+v", tc.file, s)
		}
	}

	// An equal file is not written again: the same file stays.
	dir := t.TempDir()
	if err := Save(dir, Settings{LAN: true, UpdateNoticeOff: true}); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	run(dir, "on")
	after, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("an equal file was written again")
	}
}
