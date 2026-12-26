package backupsvc

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// worker stands in for the broker and the worker: it connects to the socket
// and answers with the given bytes.
type worker struct {
	dir, answer string
	code        brokerclient.Code
	got         chan string
}

func (w *worker) BackupCreate(context.Context, string, string) brokerclient.Code {
	if w.code != brokerclient.CodeAccepted {
		return w.code
	}
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: filepath.Join(w.dir, "stream.sock"), Net: "unix"})
	if err != nil {
		return brokerclient.CodeInternal
	}
	go func() {
		defer c.Close()
		in, _ := io.ReadAll(c)
		w.got <- string(in)
		_, _ = c.Write([]byte(w.answer))
	}()
	return brokerclient.CodeAccepted
}

func TestCreate(t *testing.T) {
	state := t.TempDir()
	if err := os.MkdirAll(filepath.Join(state, "auth"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "auth", "account.json"), []byte(`{"username":"a"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	const file = "OARFISHBAK-test"
	ok := `{"code":"success","size":` + strconv.Itoa(len(file)) + "}\n" + file
	// A short folder: a socket path has a small limit.
	dir, err := os.MkdirTemp("", "bk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	run := func(w *worker, password string, peerPID int) ([]byte, brokerclient.Code) {
		w.dir, w.got = filepath.Join(dir, "s"), make(chan string, 1)
		s := New(Config{Broker: w, StateDir: state, Release: "v0", Dir: w.dir,
			Extra: func() (backup.Profile, backup.Settings) {
				return backup.Profile{DisplayName: "A"}, backup.Settings{TrashPercent: 5}
			},
			MainPID: func(string) (int, error) { return 7, nil },
			Peer:    func(net.Conn) (int, int, error) { return 0, peerPID, nil }})
		return s.Create(context.Background(), password, []string{"account"}, "grant", "0123456789abcdef")
	}
	const password = "korrekt-pferd-batterie"
	w := &worker{code: brokerclient.CodeAccepted, answer: ok}
	got, code := run(w, password, 7)
	if code != brokerclient.CodeSuccess || string(got) != file {
		t.Fatalf("%q %q", code, got)
	}
	if in := <-w.got; !strings.Contains(in, `"account":{"account":{"username":"a"},"profile":{"display_name":"A"`) || !strings.Contains(in, `"lan":"off"`) || !strings.Contains(in, `"sections":["account"]`) {
		t.Errorf("input %s", in)
	}
	for name, c := range map[string]struct {
		w        *worker
		password string
		pid      int
		want     brokerclient.Code
	}{
		"short password": {&worker{code: brokerclient.CodeAccepted, answer: ok}, "short", 7, CodeWeakPassword},
		"not the unit":   {&worker{code: brokerclient.CodeAccepted, answer: ok}, password, 8, brokerclient.CodeInternal},
		"refused":        {&worker{code: brokerclient.CodeAdminRequired}, password, 7, brokerclient.CodeAdminRequired},
		"worker failed":  {&worker{code: brokerclient.CodeAccepted, answer: `{"code":"backup_failed","size":0}` + "\n"}, password, 7, CodeFailed},
		"cut off":        {&worker{code: brokerclient.CodeAccepted, answer: `{"code":"success","size":99}` + "\nabc"}, password, 7, brokerclient.CodeInternal},
	} {
		if got, code := run(c.w, c.password, c.pid); code != c.want || got != nil {
			t.Errorf("%s: %q, want %q", name, code, c.want)
		}
	}
}
