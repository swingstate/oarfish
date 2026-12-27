package journalsvc

import (
	"context"
	"io"
	"net"
	"path/filepath"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

type fakeBroker struct {
	dir    string
	answer string
	busy   int
	asked  chan string
}

// JournalRead stands for the broker and the worker it starts.
func (f *fakeBroker) JournalRead(context.Context, brokerclient.JournalQuery, string) brokerclient.Code {
	if f.busy > 0 {
		f.busy--
		return brokerclient.CodeBusy
	}
	if f.answer == "" {
		return brokerclient.CodeBadRequest
	}
	go func() {
		conn, err := net.Dial("unix", filepath.Join(f.dir, "stream.sock"))
		if err != nil {
			return
		}
		defer conn.Close()
		in, _ := io.ReadAll(conn)
		f.asked <- string(in)
		_, _ = io.WriteString(conn, f.answer)
	}()
	return brokerclient.CodeAccepted
}

func service(t *testing.T, f *fakeBroker) *Service {
	f.dir, f.asked = filepath.Join(t.TempDir(), "s"), make(chan string, 1)
	return New(Config{Broker: f, Dir: f.dir, MainPID: func(string) (int, error) { return 42, nil },
		Peer: func(net.Conn) (int, int, error) { return 0, 42, nil }})
}

func TestRead(t *testing.T) {
	f := &fakeBroker{busy: 1, answer: `{"code":"success","entries":[{"time":1,"priority":3,"unit":"ssh.service","message":"m","masked":true}],"next":"c"}`}
	res, code := service(t, f).Read(context.Background(), Query{Search: `a"b`}, "cid")
	if code != brokerclient.CodeSuccess || len(res.Entries) != 1 || res.Next != "c" || !res.Entries[0].Masked {
		t.Fatalf("%+v %q", res, code)
	}
	if got := <-f.asked; got != `{"search":"a\"b"}` {
		t.Errorf("asked %s", got)
	}
}

func TestReadRefused(t *testing.T) {
	if _, code := service(t, &fakeBroker{}).Read(context.Background(), Query{}, "cid"); code != brokerclient.CodeBadRequest {
		t.Errorf("an older broker: %q", code)
	}
	f := &fakeBroker{answer: `{"code":"read_failed","entries":[]}`}
	if _, code := service(t, f).Read(context.Background(), Query{}, "cid"); code != brokerclient.CodeInternal {
		t.Errorf("a failed read: %q", code)
	}
}
