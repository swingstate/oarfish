// Package sdk is the plugin side of plugin protocol 1 (ADR 0015 P1): JSON
// lines on the one connected stream that the plugin gets from the core,
// strict decoding, one exchange at a time, a bound on the calls per exchange,
// bounds on lines and answers, and the exit after an idle time. A plugin is a
// set of handler functions; the SDK does the rest.
//
// Protocol 1 is fixed as built by G8.3 (D-C124 item 5; ADR 0015 A5): the
// plugin's first line hello, the requests view, action and provider of the
// core, up to 4 call lines of the plugin, each answered by the core, and one
// result. Only the plugin process imports this package; the running service
// does not (architecture_test.go).
package sdk

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"regexp"
	"time"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// ProtocolVersion is the protocol this SDK speaks.
const ProtocolVersion = contract.PluginProtocol

// Bounds of the protocol (ADR 0015 P1, P6; contract C-7).
const (
	// MaxLine is the longest line in either direction, except a result.
	MaxLine = 64 << 10
	// MaxCallArgs and MaxArgChars bound the arguments of a request or a call.
	MaxCallArgs = 16
	MaxArgChars = 1024
	// DefaultIdle is the idle time after which the plugin exits (P6).
	DefaultIdle = 120 * time.Second
)

// Errors of Serve and of Exchange.Call.
var (
	ErrLineTooLong  = errors.New("sdk: line too long")
	ErrProtocol     = errors.New("sdk: protocol violation")
	ErrPeerTimeout  = errors.New("sdk: the core did not answer in time")
	ErrCallLimit    = errors.New("sdk: call limit of the exchange reached")
	ErrCallRefused  = errors.New("sdk: the core refused the call")
	ErrWriteTimeout = errors.New("sdk: the core does not read")
)

// Result codes the SDK sends when a handler cannot answer.
const (
	CodeUnknownView    = "unknown_view"
	CodeUnknownAction  = "unknown_action"
	CodeUnknownRequest = "unknown_request"
	CodeAnswerInvalid  = "answer_invalid"
	CodeAnswerTooLarge = "answer_too_large"
	CodeFailed         = "failed"
)

// ViewHandler answers a view request with elements.
type ViewHandler func(ctx context.Context, x *Exchange) ([]Element, error)

// ActionHandler runs an action the person started and answers with elements.
type ActionHandler func(ctx context.Context, x *Exchange, args map[string]string) ([]Element, error)

// ProviderHandler answers one request of a provider contract with the typed
// data of that contract (contract section 11).
type ProviderHandler func(ctx context.Context, x *Exchange) (map[string]any, error)

// Plugin is the set of handlers of one plugin. Views are keyed by point and
// view, "page/start"; actions by name; provider requests by contract and
// request, "diagnostic.probe/state". LinkHosts are the hosts its
// link_external elements may name (the core checks its own list).
type Plugin struct {
	ID        string
	Views     map[string]ViewHandler
	Actions   map[string]ActionHandler
	Providers map[string]ProviderHandler
	LinkHosts []string
}

// Options are the timing of Serve. A zero field takes the default.
type Options struct {
	Idle           time.Duration // DefaultIdle
	ViewDeadline   time.Duration // contract C-7: page 5 s
	ActionDeadline time.Duration // ADR 0015 P6: 10 s
	WriteTimeout   time.Duration // 5 s
}

func (o Options) withDefaults() Options {
	if o.Idle <= 0 {
		o.Idle = DefaultIdle
	}
	if o.ViewDeadline <= 0 {
		o.ViewDeadline = contract.Limits.BudgetPage
	}
	if o.ActionDeadline <= 0 {
		o.ActionDeadline = 10 * time.Second
	}
	if o.WriteTimeout <= 0 {
		o.WriteTimeout = 5 * time.Second
	}
	return o
}

// Conn is the stream to the core.
type Conn interface {
	io.ReadWriteCloser
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
}

// Inherited returns the stream that systemd handed over with OpenFile= (fd
// 3, $LISTEN_FDS=1), as observed in the spike of G8.1.
func Inherited() (net.Conn, error) {
	if os.Getenv("LISTEN_FDS") != "1" {
		return nil, ErrProtocol
	}
	return net.FileConn(os.NewFile(3, "core"))
}

// Request is one request of the core.
type Request struct {
	Type     string // view, action, provider
	CID      string
	Point    string // view
	View     string // view
	Name     string // action; Point is where the person started it
	Contract string // provider
	Request  string // provider
	// Args: the action's arguments, a provider request's arguments, or for a
	// view the reference of an object action (object, ref).
	Args map[string]string
}

// Exchange is the running exchange; a handler makes its calls through it.
type Exchange struct {
	Request Request
	s       *session
	calls   int
	seq     int
}

var reCID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var reName = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

type session struct {
	c   Conn
	r   *bufio.Reader
	p   Plugin
	o   Options
	err error // a fatal error: the stream is closed
}

// Serve speaks the protocol on c until the core closes the stream (nil), the
// plugin was idle for Options.Idle (nil, the plugin exits with success), or a
// protocol violation or a timeout ends it (an error; the stream is closed in
// every case). It writes the hello line first.
func Serve(c Conn, p Plugin, o Options) error {
	s := &session{c: c, r: bufio.NewReaderSize(c, 4096), p: p, o: o.withDefaults()}
	defer c.Close()
	if err := s.write(map[string]any{"type": "hello", "plugin": p.ID, "protocol": ProtocolVersion}); err != nil {
		return err
	}
	for {
		_ = c.SetReadDeadline(time.Now().Add(s.o.Idle))
		line, err := s.readLine()
		if err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return nil // idle exit
			}
			if errors.Is(err, io.EOF) {
				return nil // the core closed the stream
			}
			return err
		}
		req, err := decodeRequest(line)
		if err != nil {
			return err
		}
		if err := s.exchange(req); err != nil {
			return err
		}
	}
}

// readLine reads one line of at most MaxLine bytes, without the newline.
func (s *session) readLine() ([]byte, error) {
	var buf []byte
	for {
		chunk, err := s.r.ReadSlice('\n')
		if len(buf)+len(chunk) > MaxLine+1 {
			return nil, ErrLineTooLong
		}
		buf = append(buf, chunk...)
		if err == nil {
			return buf[:len(buf)-1], nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) && len(buf) > 0 {
			return nil, ErrProtocol // a line without its newline
		}
		return nil, err
	}
}

func (s *session) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_ = s.c.SetWriteDeadline(time.Now().Add(s.o.WriteTimeout))
	if _, err := s.c.Write(b); err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return ErrWriteTimeout
		}
		return err
	}
	return nil
}

func decodeRequest(line []byte) (Request, error) {
	v, err := strictjson.Parse(line, 4)
	if err != nil || v.Kind != strictjson.Object {
		return Request{}, ErrProtocol
	}
	var typ string
	for _, m := range v.Members {
		if m.Name == "type" && m.Value.Kind == strictjson.String {
			typ = m.Value.Str
		}
	}
	var names []string
	switch typ {
	case "view":
		names = []string{"type", "cid", "point", "view", "args"}
	case "action":
		names = []string{"type", "cid", "point", "name", "args"}
	case "provider":
		names = []string{"type", "cid", "contract", "request", "args"}
	default:
		return Request{}, ErrProtocol
	}
	f, err := v.Fields("", names, names)
	if err != nil {
		return Request{}, ErrProtocol
	}
	r := Request{Type: typ}
	str := func(k string, re *regexp.Regexp) (string, bool) {
		s, err := f[k].Text("")
		return s, err == nil && re.MatchString(s)
	}
	var ok bool
	if r.CID, ok = str("cid", reCID); !ok {
		return Request{}, ErrProtocol
	}
	switch typ {
	case "view":
		if r.Point, ok = str("point", reName); !ok {
			return Request{}, ErrProtocol
		}
		if r.View, ok = str("view", reName); !ok {
			return Request{}, ErrProtocol
		}
	case "action":
		if r.Point, ok = str("point", reName); !ok {
			return Request{}, ErrProtocol
		}
		if r.Name, ok = str("name", reName); !ok {
			return Request{}, ErrProtocol
		}
	case "provider":
		if r.Contract, ok = str("contract", reName); !ok {
			return Request{}, ErrProtocol
		}
		if r.Request, ok = str("request", reName); !ok {
			return Request{}, ErrProtocol
		}
	}
	if r.Args, ok = decodeArgs(f["args"]); !ok {
		return Request{}, ErrProtocol
	}
	return r, nil
}

func decodeArgs(v *strictjson.Value) (map[string]string, bool) {
	if v.Kind != strictjson.Object || len(v.Members) > MaxCallArgs {
		return nil, false
	}
	out := map[string]string{}
	for _, m := range v.Members {
		if !reName.MatchString(m.Name) || m.Value.Kind != strictjson.String || !plain(m.Value.Str, MaxArgChars) {
			return nil, false
		}
		out[m.Name] = m.Value.Str
	}
	return out, true
}

// exchange runs one request to its result. An error ends the session.
func (s *session) exchange(req Request) error {
	x := &Exchange{Request: req, s: s}
	deadline := s.o.ViewDeadline
	point := req.Point
	var run func(ctx context.Context) ([]Element, error)
	switch req.Type {
	case "provider":
		h, ok := s.p.Providers[req.Contract+"/"+req.Request]
		if !ok {
			return s.fail(req.CID, CodeUnknownRequest)
		}
		return s.provider(req, x, h)
	case "view":
		h, ok := s.p.Views[req.Point+"/"+req.View]
		if !ok {
			return s.fail(req.CID, CodeUnknownView)
		}
		run = func(ctx context.Context) ([]Element, error) { return h(ctx, x) }
	case "action":
		h, ok := s.p.Actions[req.Name]
		if !ok {
			return s.fail(req.CID, CodeUnknownAction)
		}
		deadline = s.o.ActionDeadline
		run = func(ctx context.Context) ([]Element, error) { return h(ctx, x, req.Args) }
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	elems, err := run(ctx)
	if s.err != nil {
		return s.err // the stream broke during a call
	}
	if err != nil {
		return s.fail(req.CID, CodeFailed)
	}
	b, _ := json.Marshal(elems)
	if len(b) > contract.AnswerLimit(point) {
		return s.fail(req.CID, CodeAnswerTooLarge)
	}
	if validate(s.p, point, elems) != nil {
		return s.fail(req.CID, CodeAnswerInvalid)
	}
	return s.write(map[string]any{"type": "result", "cid": req.CID, "ok": true, "elements": elems})
}

// MaxProviderAnswer bounds the data of one provider answer.
const MaxProviderAnswer = 16 << 10

func (s *session) provider(req Request, x *Exchange, h ProviderHandler) error {
	ctx, cancel := context.WithTimeout(context.Background(), contract.Limits.BudgetOther)
	defer cancel()
	data, err := h(ctx, x)
	if s.err != nil {
		return s.err
	}
	if err != nil || data == nil {
		return s.fail(req.CID, CodeFailed)
	}
	b, err := json.Marshal(data)
	if err != nil || len(b) > MaxProviderAnswer {
		return s.fail(req.CID, CodeAnswerTooLarge)
	}
	return s.write(map[string]any{"type": "result", "cid": req.CID, "ok": true, "data": data})
}

func (s *session) fail(cid, code string) error {
	return s.write(map[string]any{"type": "result", "cid": cid, "ok": false, "code": code})
}

// Call asks the core for a read or an operation by name, with typed
// arguments, and waits for its answer. At most contract C-7 calls per
// exchange. A call that the core does not answer in time ends the session:
// the stream is no longer in step.
func (x *Exchange) Call(ctx context.Context, name string, args map[string]string) (*strictjson.Value, error) {
	s := x.s
	if s.err != nil {
		return nil, s.err
	}
	if x.calls >= contract.Limits.CallsPerView {
		return nil, ErrCallLimit
	}
	if !reName.MatchString(name) || len(args) > MaxCallArgs {
		return nil, ErrProtocol
	}
	for k, v := range args {
		if !reName.MatchString(k) || !plain(v, MaxArgChars) {
			return nil, ErrProtocol
		}
	}
	if args == nil {
		args = map[string]string{}
	}
	x.calls++
	x.seq++
	if err := s.write(map[string]any{"type": "call", "cid": x.Request.CID, "seq": x.seq, "name": name, "args": args}); err != nil {
		s.err = err
		return nil, err
	}
	deadline, has := ctx.Deadline()
	if !has {
		deadline = time.Now().Add(s.o.ViewDeadline)
	}
	_ = s.c.SetReadDeadline(deadline)
	line, err := s.readLine()
	if err != nil {
		if errors.Is(err, os.ErrDeadlineExceeded) {
			err = ErrPeerTimeout
		}
		s.err = err
		return nil, err
	}
	v, ok, code := decodeAnswer(line, x.Request.CID, x.seq)
	if v == nil && code == "" {
		s.err = ErrProtocol // anything else than the answer, also a new request
		return nil, s.err
	}
	if !ok {
		return nil, ErrCallRefused
	}
	return v, nil
}

var answerMembers = []string{"type", "cid", "seq", "ok", "data", "code"}

// decodeAnswer returns the data of an answer, or its code when the core
// refused the call. A line that is not the expected answer returns nil, "".
func decodeAnswer(line []byte, cid string, seq int) (data *strictjson.Value, ok bool, code string) {
	v, err := strictjson.Parse(line, 8)
	if err != nil {
		return nil, false, ""
	}
	f, err := v.Fields("", answerMembers, []string{"type", "cid", "seq", "ok"})
	if err != nil {
		return nil, false, ""
	}
	typ, _ := f["type"].Text("")
	c, _ := f["cid"].Text("")
	n, err := f["seq"].Int("", 1, 1<<20)
	okv, err2 := f["ok"].Flag("")
	if typ != "answer" || c != cid || err != nil || int(n) != seq || err2 != nil {
		return nil, false, ""
	}
	if okv {
		d, has := f["data"]
		if !has || d.Kind != strictjson.Object || f["code"] != nil {
			return nil, false, ""
		}
		return d, true, ""
	}
	cv, has := f["code"]
	if !has || f["data"] != nil {
		return nil, false, ""
	}
	s, err := cv.Text("")
	if err != nil || !reName.MatchString(s) {
		return nil, false, ""
	}
	return &strictjson.Value{Kind: strictjson.Object}, false, s
}
