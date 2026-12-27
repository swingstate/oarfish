package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/backup"
)

type pipe struct {
	io.Reader
	out bytes.Buffer
}

func (p *pipe) Write(b []byte) (int, error) { return p.out.Write(b) }

func TestBackupCreate(t *testing.T) {
	const password, secret, id = "korrekt-pferd-batterie", "unique-share-secret", "0123456789abcdef0123456789abcdef"
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("shares.json", `[{"id":"`+id+`","name":"nas","kind":"smb","host":"nas.local","share":"media","user":"u"}]`)
	write("shares/"+id+".cred", "username=u\npassword="+secret+"\n")
	run := func(input string) (string, []byte) {
		t.Helper()
		p := &pipe{Reader: strings.NewReader(input)}
		backupCreate(dir, p, "test-hardware", time.Unix(1_800_000_000, 0), backup.Params{MemoryKiB: 8 * 1024, Time: 1, Threads: 1})
		head, file, ok := bytes.Cut(p.out.Bytes(), []byte("\n"))
		var h struct {
			Code string
			Size int
		}
		if !ok || json.Unmarshal(head, &h) != nil || h.Size != len(file) {
			t.Fatalf("answer: %q", p.out.Bytes())
		}
		return h.Code, file
	}
	input := func(pw string) string {
		return `{"password":"` + pw + `","release":"v0","account":{"username":"a"},"settings":{"schema_version":3,"lan":"on"}}`
	}
	code, file := run(input(password))
	if code != backupOK || bytes.Contains(file, []byte(secret)) {
		t.Fatalf("code %q, or the share password is in clear", code)
	}
	d, err := backup.Open(file, password)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(d.Sections[backup.SectionShares].Data); !strings.Contains(got, secret) || strings.Contains(got, id) {
		t.Errorf("shares: %s", got)
	}
	for in, want := range map[string]string{
		input("short"):                        backupWeakPassword,
		"{":                                   backupBadRequest,
		`{"password":"` + password + `"}`:     backupBadRequest,
		strings.Repeat(" ", maxBackupInput+1): backupBadRequest,
	} {
		if code, file := run(in); code != want || len(file) != 0 {
			t.Errorf("%.40q: %q, want %q", in, code, want)
		}
	}
	// A share whose credential is gone fails the backup; nothing is left out.
	if err := os.Remove(filepath.Join(dir, "shares", id+".cred")); err != nil {
		t.Fatal(err)
	}
	if code, _ := run(input(password)); code != backupFailed {
		t.Errorf("missing credential: %q", code)
	}
	// A part that was not chosen is neither read nor written: the missing
	// credential does not matter then.
	only := strings.TrimSuffix(input(password), "}") + `,"sections":["settings"]}`
	code, file = run(only)
	if code != backupOK {
		t.Fatalf("settings only: %q", code)
	}
	if d, err := backup.Open(file, password); err != nil || len(d.Sections) != 1 || d.Sections[backup.SectionSettings].Schema != 1 {
		t.Errorf("settings only: %v %v", err, d.Sections)
	}
	for _, bad := range []string{`[]`, `["apps"]`, `["account","account"]`} {
		if code, _ := run(strings.TrimSuffix(input(password), "}") + `,"sections":` + bad + `}`); code != backupBadRequest {
			t.Errorf("%s: %q", bad, code)
		}
	}
}
