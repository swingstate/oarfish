package pluginhost

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// proc is one running plugin process: the one stream the core accepted from
// it after plugin.run. The protocol has one exchange at a time on it (busy).
type proc struct {
	id    string
	c     conn
	lines chan []byte   // lines read, one at a time
	eof   chan struct{} // closed when the stream broke or the plugin exited
	quit  chan struct{} // closed by close
	busy  sync.Mutex
	once  sync.Once

	// under Host.mu
	lastUse time.Time
	inUse   int
}

// startFlight is a start in progress; other requests for the same plugin
// wait for it instead of starting a second process.
type startFlight struct {
	done chan struct{}
	p    *proc
	err  error
}

func (p *proc) alive() bool {
	select {
	case <-p.eof:
		return false
	default:
		return true
	}
}

func (p *proc) close() {
	p.once.Do(func() {
		close(p.quit)
		_ = p.c.Close()
	})
}

// readLoop reads the plugin's lines. A line longer than MaxResultLine, a line
// without its newline and every read error end the stream.
func (p *proc) readLoop() {
	defer close(p.eof)
	r := bufio.NewReaderSize(p.c, 4096)
	for {
		b, err := readLine(r, MaxResultLine)
		if err != nil {
			p.close()
			return
		}
		select {
		case p.lines <- b:
		case <-p.quit:
			return
		}
	}
}

var errLine = errors.New("pluginhost: line invalid")

func readLine(r *bufio.Reader, max int) ([]byte, error) {
	var buf []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(buf)+len(chunk) > max+1 {
			return nil, errLine
		}
		buf = append(buf, chunk...)
		if err == nil {
			return buf[:len(buf)-1], nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) && len(buf) > 0 {
			return nil, errLine
		}
		return nil, err
	}
}

// Errors of the host's requests. None carries anything a plugin wrote.
var (
	ErrUnknown      = errors.New("pluginhost: no such plugin")
	ErrSystem       = errors.New("pluginhost: plugins are switched off or the broker cannot be reached")
	ErrNotRunnable  = errors.New("pluginhost: the plugin is not active")
	ErrContribution = errors.New("pluginhost: the plugin has no such contribution")
	ErrBadRequest   = errors.New("pluginhost: the request is not valid")
	ErrBusy         = errors.New("pluginhost: two plugins are at work")
	ErrRateLimited  = errors.New("pluginhost: the broker asks to wait")
	ErrPlugin       = errors.New("pluginhost: the plugin did not answer as it must")
	ErrRefused      = errors.New("pluginhost: the plugin could not answer")
)

// get returns the running process of the plugin or starts it.
func (h *Host) get(ctx context.Context, id string) (*proc, error) {
	for {
		h.mu.Lock()
		if p := h.procs[id]; p != nil {
			if p.alive() {
				p.inUse++
				h.mu.Unlock()
				return p, nil
			}
			delete(h.procs, id) // exited after its idle time
		}
		if f := h.starting[id]; f != nil {
			h.mu.Unlock()
			select {
			case <-f.done:
			case <-ctx.Done():
				return nil, ErrPlugin
			}
			if f.err != nil {
				return nil, f.err
			}
			continue
		}
		victim, err := h.makeRoomLocked(id)
		if err != nil {
			h.mu.Unlock()
			return nil, err
		}
		f := &startFlight{done: make(chan struct{})}
		h.starting[id] = f
		h.mu.Unlock()

		if victim != nil {
			h.stopProc(victim, false)
		}
		p, err := h.start(ctx, id)
		h.mu.Lock()
		delete(h.starting, id)
		if err == nil {
			h.procs[id] = p
			p.lastUse = h.cfg.Clock.Now()
			p.inUse++
		}
		h.mu.Unlock()
		f.p, f.err = p, err
		close(f.done)
		return p, err
	}
}

// makeRoomLocked keeps at most MaxRunning processes (P6): a third start stops
// the one idle longest. When every running process is at work, the request is
// refused.
func (h *Host) makeRoomLocked(id string) (*proc, error) {
	n := len(h.starting)
	var victim *proc
	for pid, p := range h.procs {
		if pid == id || !p.alive() {
			continue
		}
		n++
		if p.inUse == 0 && (victim == nil || p.lastUse.Before(victim.lastUse)) {
			victim = p
		}
	}
	if n < MaxRunning {
		return nil, nil
	}
	if victim == nil {
		return nil, ErrBusy
	}
	delete(h.procs, victim.id)
	return victim, nil
}

// release ends one use of a process.
func (h *Host) release(p *proc) {
	h.mu.Lock()
	p.inUse--
	p.lastUse = h.cfg.Clock.Now()
	h.mu.Unlock()
}

// stopProc closes the stream and asks the broker to stop the unit. failed
// counts a failure of the plugin.
func (h *Host) stopProc(p *proc, failed bool) {
	p.close()
	h.mu.Lock()
	if h.procs[p.id] == p {
		delete(h.procs, p.id)
	}
	h.mu.Unlock()
	if h.cfg.Broker != nil {
		ctx, cancel := context.WithTimeout(context.Background(), brokerclient.PluginDeadline)
		h.cfg.Broker.PluginDo(ctx, brokerclient.PluginStop, p.id, nil, "", h.cfg.NewCID())
		cancel()
	}
	if failed {
		h.fail(p.id, audit.Failed)
	}
}

// stopAllLocal closes every stream (the emergency switch: the broker stops the
// units itself, ADR 0015 P6).
func (h *Host) stopAllLocal() {
	h.mu.Lock()
	ps := make([]*proc, 0, len(h.procs))
	for id, p := range h.procs {
		ps = append(ps, p)
		delete(h.procs, id)
	}
	h.mu.Unlock()
	for _, p := range ps {
		p.close()
	}
}

// start starts the plugin through the broker and checks the stream it gets:
// the socket of this start, the peer (uid 0, the pid the unit's MainPID,
// ADR 0015 A2 finding 1 and D-C124 item 1a), and the hello line within the
// start deadline. Every failure stops the unit and counts once.
func (h *Host) start(ctx context.Context, id string) (*proc, error) {
	if err := ensureDir(h.cfg.SocketDir); err != nil {
		return nil, ErrSystem
	}
	l, err := h.cfg.listen(filepath.Join(h.cfg.SocketDir, id+".sock"))
	if err != nil {
		return nil, ErrSystem
	}
	defer l.Close() // the socket is removed: one connection per start
	rctx, cancel := context.WithTimeout(ctx, RunDeadline)
	a := h.cfg.Broker.PluginDo(rctx, brokerclient.PluginRun, id, nil, "", h.cfg.NewCID())
	if a.Code == brokerclient.CodeAlreadyInState {
		// a unit of a former stream runs on: stop it, start once more
		h.cfg.Broker.PluginDo(rctx, brokerclient.PluginStop, id, nil, "", h.cfg.NewCID())
		a = h.cfg.Broker.PluginDo(rctx, brokerclient.PluginRun, id, nil, "", h.cfg.NewCID())
	}
	cancel()
	switch a.Code {
	case brokerclient.CodeSuccess:
	case brokerclient.CodePluginsDisabled:
		h.setSystem(SystemDisabled)
		return nil, ErrSystem
	case brokerclient.CodePluginInactive, brokerclient.CodePluginUnknown, brokerclient.CodePlatformNotAllowed:
		return nil, ErrNotRunnable
	case brokerclient.CodeRateLimited:
		return nil, ErrRateLimited
	default:
		h.fail(id, audit.PluginResult(string(a.Code)))
		return nil, ErrPlugin
	}
	deadline := time.Now().Add(h.cfg.startDeadline)
	c, err := l.Accept(deadline)
	if err != nil {
		h.stopUnitAndFail(id)
		return nil, ErrPlugin
	}
	if !h.peerIsPlugin(c, id) {
		_ = c.Close()
		h.stopUnitAndFail(id)
		return nil, ErrPlugin
	}
	p := &proc{id: id, c: c, lines: make(chan []byte), eof: make(chan struct{}), quit: make(chan struct{})}
	go p.readLoop()
	line, ok := p.next(deadline)
	if !ok || !validHello(line, id) {
		h.stopProc(p, true)
		return nil, ErrPlugin
	}
	return p, nil
}

func (h *Host) stopUnitAndFail(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), brokerclient.PluginDeadline)
	h.cfg.Broker.PluginDo(ctx, brokerclient.PluginStop, id, nil, "", h.cfg.NewCID())
	cancel()
	h.fail(id, audit.Failed)
}

// peerIsPlugin: uid 0 (systemd opened the stream for the unit before it
// dropped to the dynamic user) and the pid the unit's MainPID.
func (h *Host) peerIsPlugin(c conn, id string) bool {
	uid, pid, err := h.cfg.peer(c)
	if err != nil || uid != 0 || pid <= 1 || h.cfg.MainPID == nil {
		return false
	}
	main, err := h.cfg.MainPID("oarfish-plugin-" + id + ".service")
	return err == nil && main == pid
}

// next waits for the next line until deadline.
func (p *proc) next(deadline time.Time) ([]byte, bool) {
	t := time.NewTimer(time.Until(deadline))
	defer t.Stop()
	select {
	case b := <-p.lines:
		return b, true
	case <-p.eof:
		return nil, false
	case <-t.C:
		return nil, false
	}
}

// validHello is the first line, exactly (protocol 1).
func validHello(line []byte, id string) bool {
	if len(line) > MaxLine {
		return false
	}
	v, err := strictjson.Parse(line, 2)
	if err != nil {
		return false
	}
	names := []string{"type", "plugin", "protocol"}
	f, err := v.Fields("", names, names)
	if err != nil {
		return false
	}
	typ, e1 := f["type"].Text("")
	plg, e2 := f["plugin"].Text("")
	n, e3 := f["protocol"].Int("", 1, 1)
	return e1 == nil && e2 == nil && e3 == nil && typ == "hello" && plg == id && n == contract.PluginProtocol
}

// Call is one read or operation a plugin may ask the core for (contract
// section 7). The host checks the capability before Run and never sends a
// call to the broker whose capability is not granted.
type Call struct {
	// Capability names the capability the call needs with these arguments;
	// false: the arguments are not valid.
	Capability func(args map[string]string) (string, bool)
	// Family is the capability family (service.control), for the page's
	// question whether an action needs admin mode.
	Family string
	// Privileged: the call reads through the broker (at most MaxPrivileged per
	// exchange).
	Privileged bool
	// Changing: the call changes something; only inside an action.
	Changing bool
	// Run answers the call: data is a JSON object, code a refusal.
	Run func(ctx context.Context, env CallEnv, args map[string]string) (data any, code string)
}

// CallEnv is what a call knows of its exchange.
type CallEnv struct {
	Plugin string
	// Grant is the admin grant of the person's action, or "" in a view.
	Grant string
	CID   string
}

// The codes of a refused call (sent to the plugin, contract section 7).
const (
	CallUnknown       = "unknown_call"
	CallBadRequest    = "bad_request"
	CallNotGranted    = "capability_not_granted"
	CallNotInAction   = "not_in_action"
	CallLimit         = "call_limit"
	CallFailed        = "failed"
	CallAnswerTooLong = "answer_too_large"
)

// exchange is one request to its result. kind is view, action or provider.
type exchange struct {
	kind    string
	cid     string
	request map[string]any
	point   string // the rules of the answer (view and action)
	granted []string
	grant   string
	timeout time.Duration
}

// outcome is the plugin's result.
type outcome struct {
	elements []contract.Elem
	data     *strictjson.Value
}

var reCode = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

// run speaks one exchange. A break of the protocol, a deadline or a limit
// closes the stream, stops the unit and counts one failure; a refusal by the
// plugin (ok false) does not.
func (h *Host) run(ctx context.Context, p *proc, x exchange, rules contract.AnswerRules) (outcome, error) {
	p.busy.Lock()
	defer p.busy.Unlock()
	deadline := time.Now().Add(x.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	broken := func() (outcome, error) {
		h.stopProc(p, true)
		return outcome{}, ErrPlugin
	}
	if !p.alive() {
		return outcome{}, ErrPlugin
	}
	b, err := json.Marshal(x.request)
	if err != nil {
		return outcome{}, ErrBadRequest
	}
	_ = p.c.SetWriteDeadline(deadline)
	if _, err := p.c.Write(append(b, '\n')); err != nil {
		return broken()
	}
	calls, privileged := 0, 0
	for {
		line, ok := p.next(deadline)
		if !ok {
			return broken()
		}
		typ, f, ok := decodeLine(line)
		if !ok {
			return broken()
		}
		switch typ {
		case "call":
			calls++
			name, args, seq, ok := decodeCall(f, x.cid)
			if !ok || seq != calls || calls > MaxCalls {
				return broken()
			}
			answer := h.answerCall(ctx, deadline, p.id, x, name, args, &privileged)
			answer["type"], answer["cid"], answer["seq"] = "answer", x.cid, seq
			ab, err := json.Marshal(answer)
			if err != nil {
				return broken()
			}
			_ = p.c.SetWriteDeadline(deadline)
			if _, err := p.c.Write(append(ab, '\n')); err != nil {
				return broken()
			}
		case "result":
			if c, err := f["cid"].Text(""); err != nil || c != x.cid {
				return broken() // out of step
			}
			out, err := h.result(f, x, rules, len(line))
			if errors.Is(err, ErrPlugin) {
				h.fail(p.id, audit.Failed) // the stream is still in step
			}
			return out, err
		default:
			return broken()
		}
	}
}

// decodeLine parses one line of the plugin. Lines other than a result are at
// most MaxLine bytes.
func decodeLine(line []byte) (string, map[string]*strictjson.Value, bool) {
	v, err := strictjson.Parse(line, 14)
	if err != nil || v.Kind != strictjson.Object {
		return "", nil, false
	}
	var typ string
	for _, m := range v.Members {
		if m.Name == "type" && m.Value.Kind == strictjson.String {
			typ = m.Value.Str
		}
	}
	var names, required []string
	switch typ {
	case "call":
		if len(line) > MaxLine {
			return "", nil, false
		}
		names = []string{"type", "cid", "seq", "name", "args"}
		required = names
	case "result":
		names = []string{"type", "cid", "ok", "elements", "data", "code"}
		required = []string{"type", "cid", "ok"}
	default:
		return "", nil, false
	}
	f, err := v.Fields("", names, required)
	if err != nil {
		return "", nil, false
	}
	return typ, f, true
}

var reArgName = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

func decodeCall(f map[string]*strictjson.Value, cid string) (string, map[string]string, int, bool) {
	c, err := f["cid"].Text("")
	if err != nil || c != cid {
		return "", nil, 0, false
	}
	seq, err := f["seq"].Int("", 1, MaxCalls+1)
	if err != nil {
		return "", nil, 0, false
	}
	name, err := f["name"].Text("")
	if err != nil || !reArgName.MatchString(name) {
		return "", nil, 0, false
	}
	args, ok := decodeArgs(f["args"])
	return name, args, int(seq), ok
}

func decodeArgs(v *strictjson.Value) (map[string]string, bool) {
	if v.Kind != strictjson.Object || len(v.Members) > contract.MaxArgs {
		return nil, false
	}
	out := map[string]string{}
	for _, m := range v.Members {
		if !reArgName.MatchString(m.Name) || m.Value.Kind != strictjson.String || !contract.Plain(m.Value.Str, contract.MaxArgChars) {
			return nil, false
		}
		out[m.Name] = m.Value.Str
	}
	return out, true
}

// answerCall checks and runs one call. The capability check comes first: a
// call whose capability is not granted never reaches Run, nor the broker.
func (h *Host) answerCall(ctx context.Context, deadline time.Time, id string, x exchange, name string, args map[string]string, privileged *int) map[string]any {
	refuse := func(code string) map[string]any { return map[string]any{"ok": false, "code": code} }
	c, ok := h.cfg.Calls[name]
	if !ok || c.Run == nil || c.Capability == nil {
		return refuse(CallUnknown)
	}
	if c.Changing && x.kind != "action" {
		return refuse(CallNotInAction)
	}
	capability, ok := c.Capability(args)
	if !ok {
		return refuse(CallBadRequest)
	}
	if !slices.Contains(x.granted, capability) {
		return refuse(CallNotGranted)
	}
	if c.Privileged {
		*privileged++
		if *privileged > MaxPrivileged {
			return refuse(CallLimit)
		}
	}
	cctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	data, code := c.Run(cctx, CallEnv{Plugin: id, Grant: x.grant, CID: x.cid}, args)
	if code != "" {
		if !reCode.MatchString(code) {
			code = CallFailed
		}
		return refuse(code)
	}
	b, err := json.Marshal(data)
	if err != nil || len(b) > MaxCallData || !bytes.HasPrefix(b, []byte("{")) {
		return refuse(CallAnswerTooLong)
	}
	return map[string]any{"ok": true, "data": json.RawMessage(b)}
}

// result checks the plugin's result line.
func (h *Host) result(f map[string]*strictjson.Value, x exchange, rules contract.AnswerRules, size int) (outcome, error) {
	c, err := f["cid"].Text("")
	if err != nil || c != x.cid {
		return outcome{}, ErrPlugin
	}
	ok, err := f["ok"].Flag("")
	if err != nil {
		return outcome{}, ErrPlugin
	}
	if !ok {
		code, has := f["code"]
		if !has || f["elements"] != nil || f["data"] != nil {
			return outcome{}, ErrPlugin
		}
		if s, err := code.Text(""); err != nil || !reCode.MatchString(s) {
			return outcome{}, ErrPlugin
		}
		return outcome{}, ErrRefused // its code stays here: nothing of it reaches the page
	}
	if f["code"] != nil {
		return outcome{}, ErrPlugin
	}
	if x.kind == "provider" {
		d, has := f["data"]
		if !has || f["elements"] != nil || d.Kind != strictjson.Object || size > maxProviderData+512 {
			return outcome{}, ErrPlugin
		}
		return outcome{data: d}, nil
	}
	el, has := f["elements"]
	if !has || f["data"] != nil || size > contract.AnswerLimit(x.point)+512 {
		return outcome{}, ErrPlugin
	}
	elems, err := contract.DecodeElements(el, rules)
	if err != nil {
		return outcome{}, ErrPlugin
	}
	return outcome{elements: elems}, nil
}
