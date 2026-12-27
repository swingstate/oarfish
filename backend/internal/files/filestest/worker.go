// Package filestest plays the broker and the worker of Files for tests.
package filestest

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net"
	"path/filepath"
	"sync"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/files"
)

// Pid is the process id the worker connects with.
const Pid = 4711

// Call is one request the broker got.
type Call struct {
	Op  brokerclient.FilesOp
	Q   brokerclient.FilesRequest
	CID string
}

// Broker answers each request with Answer (accepted when it is nil or returns
// an empty code) and then runs Worker on a connection to the socket.
type Broker struct {
	Dir        string
	Operations []string
	Answer     func(Call) brokerclient.FilesAnswer
	Worker     func(Call, *Conn)
	// Used is what the answer to a listing says of the containers.
	Used []brokerclient.FilesUsed

	mu      sync.Mutex
	calls   []Call
	writes  []WriteCall
	workers sync.WaitGroup
}

// Service is a service with this broker, whose peer is the worker.
func (b *Broker) Service() *files.Service {
	return files.New(files.Config{Broker: b, Writer: b, Dir: b.Dir, BusyPause: 1,
		MainPID: func(string) (int, error) { return Pid, nil },
		Peer:    func(net.Conn) (int, int, error) { return 0, Pid, nil }})
}

func (b *Broker) Available() bool { return true }

func (b *Broker) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	return brokerclient.Status{Operations: b.Operations}, brokerclient.CodeSuccess
}

func (b *Broker) Files(_ context.Context, op brokerclient.FilesOp, q brokerclient.FilesRequest, cid string) brokerclient.FilesAnswer {
	c := Call{op, q, cid}
	b.mu.Lock()
	b.calls = append(b.calls, c)
	b.mu.Unlock()
	if b.Answer != nil {
		if a := b.Answer(c); a.Code != "" {
			return a
		}
	}
	if b.Worker != nil {
		b.workers.Add(1)
		go func() {
			defer b.workers.Done()
			nc, err := net.Dial("unix", filepath.Join(b.Dir, "stream.sock"))
			if err != nil {
				return
			}
			defer nc.Close()
			b.Worker(c, &Conn{Conn: nc, call: c})
		}()
	}
	return brokerclient.FilesAnswer{Code: brokerclient.CodeAccepted, Used: b.Used}
}

// WriteCall is one write the broker got.
type WriteCall struct {
	Op    brokerclient.FilesOp
	Q     brokerclient.FilesChange
	Grant string
	CID   string
}

// FilesWrite answers a write like Files does a read, and runs Worker.
func (b *Broker) FilesWrite(_ context.Context, op brokerclient.FilesOp, q brokerclient.FilesChange, grant, cid string) brokerclient.FilesAnswer {
	b.mu.Lock()
	b.writes = append(b.writes, WriteCall{op, q, grant, cid})
	b.mu.Unlock()
	c := Call{Op: op, CID: cid}
	if b.Answer != nil {
		if a := b.Answer(c); a.Code != "" {
			return a
		}
	}
	if b.Worker != nil {
		b.workers.Add(1)
		go func() {
			defer b.workers.Done()
			nc, err := net.Dial("unix", filepath.Join(b.Dir, "stream.sock"))
			if err != nil {
				return
			}
			defer nc.Close()
			b.Worker(c, &Conn{Conn: nc, call: c})
		}()
	}
	return brokerclient.FilesAnswer{Code: brokerclient.CodeAccepted}
}

// Writes are the writes so far.
func (b *Broker) Writes() []WriteCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]WriteCall(nil), b.writes...)
}

// Calls are the requests so far.
func (b *Broker) Calls() []Call {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Call(nil), b.calls...)
}

// Wait returns when every worker has ended.
func (b *Broker) Wait() { b.workers.Wait() }

// Conn is the worker's end of the stream.
type Conn struct {
	net.Conn
	call Call
}

// Frame writes one frame.
func (c *Conn) Frame(kind byte, body []byte) error {
	h := [5]byte{kind}
	binary.BigEndian.PutUint32(h[1:], uint32(len(body)))
	if _, err := c.Write(append(h[:], body...)); err != nil {
		return err
	}
	return nil
}

// JSON writes a header or an end; m is added to the members every header has.
func (c *Conn) JSON(kind byte, m map[string]any) error {
	if kind == 'H' {
		h := map[string]any{"v": 1, "correlation_id": c.call.CID, "op": string(c.call.Op), "code": "success"}
		for k, v := range m {
			h[k] = v
		}
		m = h
	}
	b, _ := json.Marshal(m)
	return c.Frame(kind, b)
}

// Closed waits until the service has closed its side.
func (c *Conn) Closed() {
	var b [1]byte
	_, _ = c.Read(b[:])
}

// File answers with a file.
func (c *Conn) File(kind, content string) {
	_ = c.JSON('H', map[string]any{"kind": kind, "size": len(content)})
	for len(content) > 0 {
		n := min(len(content), 64<<10)
		if c.Frame('D', []byte(content[:n])) != nil {
			return
		}
		content = content[n:]
	}
	_ = c.JSON('E', map[string]any{"code": "success"})
	c.Closed()
}

// List answers with the lines of a listing.
func (c *Conn) List(lines string, end map[string]any) {
	_ = c.JSON('H', map[string]any{"kind": "list"})
	if lines != "" {
		_ = c.Frame('D', []byte(lines))
	}
	end["code"] = "success"
	_ = c.JSON('E', end)
	c.Closed()
}

// Refuse answers with a code.
func (c *Conn) Refuse(code string) {
	_ = c.JSON('H', map[string]any{"code": code})
	c.Closed()
}
