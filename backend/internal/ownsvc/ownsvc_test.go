package ownsvc

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

type worker struct {
	dir, answer string
	code        brokerclient.Code
	got         chan string
}

func (w *worker) OwnStart(context.Context, string, string, string) brokerclient.Code {
	if w.code == brokerclient.CodeAccepted {
		go func() {
			c, err := net.Dial("unix", filepath.Join(w.dir, "stream.sock"))
			if err != nil {
				return
			}
			defer c.Close()
			b, _ := io.ReadAll(c)
			w.got <- string(b)
			_, _ = c.Write([]byte(w.answer))
		}()
	}
	return w.code
}

func TestAsk(t *testing.T) {
	dir, err := os.MkdirTemp("", "ow") // a socket path has a small limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	plan := `{"code":"success","plan":{"id":"` + strings.Repeat("a", 64) + `","registry":"ghcr.io","image":"x","arch":"arm64"}}` + "\n"
	for name, c := range map[string]struct {
		op, answer string
		start      brokerclient.Code
		pid        int
		want       brokerclient.Code
	}{
		"plan":          {brokerclient.OwnPlan, plan, brokerclient.CodeAccepted, 7, brokerclient.CodeSuccess},
		"refused":       {brokerclient.OwnPlan, `{"code":"image_not_found"}` + "\n", brokerclient.CodeAccepted, 7, "image_not_found"},
		"not started":   {brokerclient.OwnPlan, "", brokerclient.CodeAdminRequired, 7, brokerclient.CodeAdminRequired},
		"other process": {brokerclient.OwnPlan, plan, brokerclient.CodeAccepted, 8, brokerclient.CodeInternal},
		"unknown code":  {brokerclient.OwnPlan, `{"code":"<b>"}` + "\n", brokerclient.CodeAccepted, 7, brokerclient.CodeInternal},
		"no plan":       {brokerclient.OwnPlan, `{"code":"success"}` + "\n", brokerclient.CodeAccepted, 7, brokerclient.CodeInternal},
		"cut off":       {brokerclient.OwnFolders, `{"code":"succ`, brokerclient.CodeAccepted, 7, brokerclient.CodeInternal},
		"folders":       {brokerclient.OwnFolders, `{"code":"success","names":["a"]}` + "\n", brokerclient.CodeAccepted, 7, brokerclient.CodeSuccess},
	} {
		w := &worker{dir: filepath.Join(dir, "s"), answer: c.answer, code: c.start, got: make(chan string, 1)}
		s := New(Config{Broker: w, Dir: w.dir, MainPID: func(string) (int, error) { return 7, nil },
			Peer: func(net.Conn) (int, int, error) { return 0, c.pid, nil }})
		a := s.Ask(context.Background(), c.op, []byte("input"), "grant", "0123456789abcdef")
		if a.Code != c.want {
			t.Errorf("%s: %q, want %q", name, a.Code, c.want)
		}
		if c.want == brokerclient.CodeSuccess {
			if in := <-w.got; in != "input" {
				t.Errorf("%s: input %q", name, in)
			}
		}
	}
}
