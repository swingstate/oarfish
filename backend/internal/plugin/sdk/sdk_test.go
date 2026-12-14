package sdk

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
)

// pair returns the two ends of a Unix stream socket pair: the plugin's and
// the fake host's.
func pair(t *testing.T) (plugin, host net.Conn) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	conv := func(fd int, name string) net.Conn {
		f := os.NewFile(uintptr(fd), name)
		c, err := net.FileConn(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	plugin, host = conv(fds[0], "plugin"), conv(fds[1], "host")
	t.Cleanup(func() { plugin.Close(); host.Close() })
	return plugin, host
}

// fakeHost is the core side of the tests.
type fakeHost struct {
	t *testing.T
	c net.Conn
	r *bufio.Reader
}

func newHost(t *testing.T, c net.Conn) *fakeHost {
	return &fakeHost{t: t, c: c, r: bufio.NewReaderSize(c, 1<<20)}
}

func (h *fakeHost) send(line string) {
	h.t.Helper()
	if _, err := h.c.Write([]byte(line + "\n")); err != nil {
		h.t.Fatal(err)
	}
}

func (h *fakeHost) recv() map[string]any {
	h.t.Helper()
	_ = h.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := h.r.ReadBytes('\n')
	if err != nil {
		h.t.Fatalf("host read: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(line, &m); err != nil {
		h.t.Fatal(err)
	}
	return m
}

// expectClosed: the plugin closed the stream.
func (h *fakeHost) expectClosed() {
	h.t.Helper()
	_ = h.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := h.r.ReadBytes('\n'); err == nil {
		h.t.Fatal("the stream is still open")
	}
}

func testPlugin() Plugin {
	return Plugin{
		ID: "demo",
		Views: map[string]ViewHandler{
			"page/start": func(context.Context, *Exchange) ([]Element, error) {
				return []Element{Status("success", "plg.demo.ok"), KeyValue(Row{LabelKey: "plg.demo.k", Value: "v"})}, nil
			},
			"page/calls": func(ctx context.Context, x *Exchange) ([]Element, error) {
				var vals []string
				for {
					d, err := x.Call(ctx, "system.read", map[string]string{"what": "uptime"})
					if errors.Is(err, ErrCallLimit) {
						break
					}
					if err != nil {
						return nil, err
					}
					vals = append(vals, d.Members[0].Value.Str)
				}
				return []Element{TextData(strings.Join(vals, ","))}, nil
			},
			"page/big": func(context.Context, *Exchange) ([]Element, error) {
				var e []Element
				for i := 0; i < 30; i++ {
					e = append(e, TextData(strings.Repeat("x", 500)))
				}
				return e, nil
			},
			"dashboard.card/card": func(context.Context, *Exchange) ([]Element, error) {
				rows := []Row{}
				for i := 0; i < 4; i++ {
					rows = append(rows, Row{LabelKey: "plg.demo.k", Value: strings.Repeat("€", 200)})
				}
				return []Element{KeyValue(rows...), Status("neutral", "plg.demo.ok"), Status("neutral", "plg.demo.ok"), Status("neutral", "plg.demo.ok"), Status("neutral", "plg.demo.ok")}, nil
			},
			"page/foreignkey": func(context.Context, *Exchange) ([]Element, error) {
				return []Element{Text("nav.dashboard")}, nil
			},
			"page/error": func(context.Context, *Exchange) ([]Element, error) {
				return nil, errors.New("boom")
			},
		},
		Actions: map[string]ActionHandler{
			"echo": func(_ context.Context, _ *Exchange, args map[string]string) ([]Element, error) {
				return []Element{TextData(args["msg"])}, nil
			},
		},
	}
}

func serve(t *testing.T, p Plugin, o Options) (*fakeHost, chan error) {
	pc, hc := pair(t)
	done := make(chan error, 1)
	go func() { done <- Serve(pc, p, o) }()
	h := newHost(t, hc)
	hello := h.recv()
	if hello["type"] != "hello" || hello["plugin"] != p.ID || hello["protocol"] != float64(1) || len(hello) != 3 {
		t.Fatalf("hello %v", hello)
	}
	return h, done
}

func wait(t *testing.T, done chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return")
	}
	return nil
}

func TestViewAndAction(t *testing.T) {
	h, done := serve(t, testPlugin(), Options{})
	h.send(`{"type":"view","cid":"c1","point":"page","view":"start","args":{}}`)
	r := h.recv()
	if r["type"] != "result" || r["cid"] != "c1" || r["ok"] != true || len(r["elements"].([]any)) != 2 {
		t.Fatalf("result %v", r)
	}
	h.send(`{"type":"action","cid":"c2","point":"page","name":"echo","args":{"msg":"hallo"}}`)
	r = h.recv()
	if r["ok"] != true || r["elements"].([]any)[0].(map[string]any)["data"] != "hallo" {
		t.Fatalf("result %v", r)
	}
	h.send(`{"type":"view","cid":"c3","point":"page","view":"nothing","args":{}}`)
	if r = h.recv(); r["ok"] != false || r["code"] != CodeUnknownView {
		t.Fatalf("result %v", r)
	}
	h.send(`{"type":"view","cid":"c4","point":"page","view":"error","args":{}}`)
	if r = h.recv(); r["code"] != CodeFailed {
		t.Fatalf("result %v", r)
	}
	h.c.Close() // the core closes: the plugin ends without an error
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
}

// The calls of one exchange: answered in order, bounded by C-7.
func TestCallsAndTheirLimit(t *testing.T) {
	h, done := serve(t, testPlugin(), Options{})
	h.send(`{"type":"view","cid":"c1","point":"page","view":"calls","args":{}}`)
	for i := 1; i <= contract.Limits.CallsPerView; i++ {
		c := h.recv()
		if c["type"] != "call" || c["cid"] != "c1" || c["seq"] != float64(i) || c["name"] != "system.read" {
			t.Fatalf("call %v", c)
		}
		h.send(`{"type":"answer","cid":"c1","seq":` + itoa(i) + `,"ok":true,"data":{"v":"` + itoa(i) + `"}}`)
	}
	r := h.recv()
	if r["type"] != "result" || r["elements"].([]any)[0].(map[string]any)["data"] != "1,2,3,4" {
		t.Fatalf("after %d calls: %v", contract.Limits.CallsPerView, r)
	}
	h.c.Close()
	if err := wait(t, done); err != nil {
		t.Fatal(err)
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestRefusedCall(t *testing.T) {
	p := testPlugin()
	p.Views["page/one"] = func(ctx context.Context, x *Exchange) ([]Element, error) {
		_, err := x.Call(ctx, "service.control", nil)
		if !errors.Is(err, ErrCallRefused) {
			return nil, err
		}
		return []Element{Notice("warning", "plg.demo.refused")}, nil
	}
	h, done := serve(t, p, Options{})
	h.send(`{"type":"view","cid":"c1","point":"page","view":"one","args":{}}`)
	h.recv()
	h.send(`{"type":"answer","cid":"c1","seq":1,"ok":false,"code":"not_in_action"}`)
	if r := h.recv(); r["ok"] != true {
		t.Fatalf("%v", r)
	}
	h.c.Close()
	wait(t, done)
}

// Lines that break the protocol end the session and close the stream.
func TestProtocolViolations(t *testing.T) {
	for name, line := range map[string]string{
		"unknown member":    `{"type":"view","cid":"c1","point":"page","view":"start","args":{},"extra":1}`,
		"wrong case":        `{"type":"view","CID":"c1","point":"page","view":"start","args":{}}`,
		"duplicate member":  `{"type":"view","cid":"c1","cid":"c2","point":"page","view":"start","args":{}}`,
		"null":              `{"type":"view","cid":null,"point":"page","view":"start","args":{}}`,
		"trailing data":     `{"type":"view","cid":"c1","point":"page","view":"start","args":{}} {}`,
		"unknown type":      `{"type":"shell","cid":"c1"}`,
		"bad cid":           `{"type":"view","cid":"c 1","point":"page","view":"start","args":{}}`,
		"not json":          `hello`,
		"answer unasked":    `{"type":"answer","cid":"c1","seq":1,"ok":true,"data":{}}`,
		"arg not a string":  `{"type":"action","cid":"c1","name":"echo","args":{"msg":1}}`,
		"control character": `{"type":"action","cid":"c1","name":"echo","args":{"msg":"a\u0000b"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			h, done := serve(t, testPlugin(), Options{})
			h.send(line)
			if err := wait(t, done); !errors.Is(err, ErrProtocol) {
				t.Fatalf("got %v", err)
			}
			h.expectClosed()
		})
	}
}

func TestOversizedLine(t *testing.T) {
	h, done := serve(t, testPlugin(), Options{})
	go h.c.Write([]byte(`{"type":"view","cid":"` + strings.Repeat("a", MaxLine) + `"}` + "\n"))
	if err := wait(t, done); !errors.Is(err, ErrLineTooLong) {
		t.Fatalf("got %v", err)
	}
}

// A line of exactly MaxLine bytes is read (and refused for its content).
func TestLineAtTheLimit(t *testing.T) {
	h, done := serve(t, testPlugin(), Options{})
	line := `{"type":"view","cid":"c1","point":"page","view":"start","pad":"`
	line += strings.Repeat("a", MaxLine-len(line)-2) + `"}`
	if len(line) != MaxLine {
		t.Fatal(len(line))
	}
	h.send(line)
	if err := wait(t, done); !errors.Is(err, ErrProtocol) {
		t.Fatalf("got %v", err)
	}
}

// A second request while the plugin waits for an answer breaks the rule of
// one exchange at a time.
func TestRequestDuringACall(t *testing.T) {
	h, done := serve(t, testPlugin(), Options{})
	h.send(`{"type":"view","cid":"c1","point":"page","view":"calls","args":{}}`)
	h.recv()
	h.send(`{"type":"view","cid":"c2","point":"page","view":"start","args":{}}`)
	if err := wait(t, done); !errors.Is(err, ErrProtocol) {
		t.Fatalf("got %v", err)
	}
	h.expectClosed()
}

// A hung core: the call is not answered within the view's deadline.
func TestHungPeerOnACall(t *testing.T) {
	h, done := serve(t, testPlugin(), Options{ViewDeadline: 300 * time.Millisecond})
	start := time.Now()
	h.send(`{"type":"view","cid":"c1","point":"page","view":"calls","args":{}}`)
	h.recv() // the call; no answer
	if err := wait(t, done); !errors.Is(err, ErrPeerTimeout) {
		t.Fatalf("got %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v", d)
	}
	h.expectClosed()
}

// A core that does not read: the write deadline ends the session.
func TestHungPeerOnAWrite(t *testing.T) {
	p := testPlugin()
	p.Views["page/huge"] = func(context.Context, *Exchange) ([]Element, error) {
		var e []Element
		for i := 0; i < 39; i++ {
			e = append(e, TextData(strings.Repeat("ü", 500)))
		}
		return e, nil
	}
	pc, hc := pair(t)
	done := make(chan error, 1)
	go func() { done <- Serve(pc, p, Options{WriteTimeout: 300 * time.Millisecond}) }()
	h := newHost(t, hc)
	h.recv()
	// Fill the socket buffers with requests the plugin answers but the host
	// never reads.
	for i := 0; i < 200; i++ {
		if _, err := hc.Write([]byte(`{"type":"view","cid":"c1","point":"page","view":"huge","args":{}}` + "\n")); err != nil {
			break
		}
		select {
		case err := <-done:
			if !errors.Is(err, ErrWriteTimeout) {
				t.Fatalf("got %v", err)
			}
			return
		default:
		}
	}
	if err := wait(t, done); !errors.Is(err, ErrWriteTimeout) {
		t.Fatalf("got %v", err)
	}
}

func TestIdleExit(t *testing.T) {
	_, done := serve(t, testPlugin(), Options{Idle: 200 * time.Millisecond})
	start := time.Now()
	if err := wait(t, done); err != nil {
		t.Fatalf("idle exit must be a success, got %v", err)
	}
	if d := time.Since(start); d < 150*time.Millisecond || d > 3*time.Second {
		t.Fatalf("idle exit after %v", d)
	}
}

// An answer that breaks the contract is not sent; the core gets a code.
func TestInvalidAnswersAreNotSent(t *testing.T) {
	h, done := serve(t, testPlugin(), Options{})
	for view, code := range map[string]string{
		"card":       CodeAnswerInvalid, // allowed elements, but 4 rows of 200 three-byte characters are more than 2 KiB
		"foreignkey": CodeAnswerInvalid,
	} {
		point := "page"
		if view == "card" {
			point = "dashboard.card"
		}
		h.send(`{"type":"view","cid":"c1","point":"` + point + `","view":"` + view + `","args":{}}`)
		r := h.recv()
		if view == "card" {
			code = CodeAnswerTooLarge
		}
		if r["ok"] != false || r["code"] != code {
			t.Errorf("%s: %v", view, r)
		}
	}
	h.c.Close()
	wait(t, done)
}

func TestValidate(t *testing.T) {
	ok := func(point string, e ...Element) error { return Validate("demo", point, e) }
	f := 0.5
	cases := []struct {
		name  string
		point string
		elems []Element
		valid bool
	}{
		{"status", "page", []Element{Status("success", "plg.demo.a")}, true},
		{"meter", "dashboard.card", []Element{Meter(f, "plg.demo.a", "ok", "50 %")}, true},
		{"group", "page", []Element{Group("plg.demo.g", Text("plg.demo.a"), Group("plg.demo.h", Text("plg.demo.b")))}, true},
		{"group too deep", "page", []Element{Group("plg.demo.g", Group("plg.demo.h", Group("plg.demo.i", Text("plg.demo.b"))))}, false},
		{"unknown tone", "page", []Element{Status("red", "plg.demo.a")}, false},
		{"text not allowed on a card", "dashboard.card", []Element{Text("plg.demo.a")}, false},
		{"five rows on a card", "dashboard.card", []Element{KeyValue(Row{LabelKey: "plg.demo.a", Value: "1"}, Row{LabelKey: "plg.demo.a", Value: "2"}, Row{LabelKey: "plg.demo.a", Value: "3"}, Row{LabelKey: "plg.demo.a", Value: "4"}, Row{LabelKey: "plg.demo.a", Value: "5"})}, false},
		{"two links on a card", "dashboard.card", []Element{LinkView("plg.demo.a", "start"), LinkView("plg.demo.a", "start")}, false},
		{"text too long", "page", []Element{TextData(strings.Repeat("a", 501))}, false},
		{"text with control", "page", []Element{TextData("a\x1b[31m")}, false},
		{"text key and data", "page", []Element{{Type: "text", TextKey: "plg.demo.a", Data: "x"}}, false},
		{"foreign field", "page", []Element{{Type: "status", Tone: "success", LabelKey: "plg.demo.a", Data: "x"}}, false},
		{"unknown element", "page", []Element{{Type: "html", Data: "<b>"}}, false},
		{"table without columns", "page", []Element{{Type: "table"}}, false},
		{"table", "page", []Element{Table([]string{"plg.demo.a"}, TableRow{Cells: []Cell{{Data: "x"}}, Actions: []Element{Action("go", "plg.demo.b", "default", nil)}})}, true},
		{"table cell count", "page", []Element{Table([]string{"plg.demo.a", "plg.demo.b"}, TableRow{Cells: []Cell{{Data: "x"}}})}, false},
		{"form", "settings.section", []Element{Form("save", "plg.demo.s", Field{Name: "n", Kind: "text", LabelKey: "plg.demo.a", MaxLength: 8, PatternID: "simple_name"})}, true},
		{"form on a card", "dashboard.card", []Element{Form("save", "plg.demo.s", Field{Name: "n", Kind: "text", LabelKey: "plg.demo.a"})}, false},
		{"secret with a value", "page", []Element{Form("save", "plg.demo.s", Field{Name: "k", Kind: "secret", LabelKey: "plg.demo.a", Value: "x"})}, false},
		{"free pattern", "page", []Element{Form("save", "plg.demo.s", Field{Name: "n", Kind: "text", LabelKey: "plg.demo.a", PatternID: "^.*$"})}, false},
		{"plan", "page", []Element{Plan(PlanLine{Kind: "data", TextKey: "plg.demo.a", Data: "x"})}, true},
		{"plan in a section", "section", []Element{Plan(PlanLine{Kind: "data", TextKey: "plg.demo.a", Data: "x"})}, false},
		{"output", "page", []Element{Output("line 1\nline 2")}, true},
		{"value_copy", "page", []Element{ValueCopy("plg.demo.a", "ABCD-1234")}, true},
		{"external link without a host list", "page", []Element{LinkExternal("plg.demo.a", "https://example.org/")}, false},
		{"progress", "page", []Element{Progress("0123456789abcdef", "plg.demo.a")}, true},
		{"progress without a correlation id", "page", []Element{Progress("x", "plg.demo.a")}, false},
		{"action tone", "page", []Element{Action("go", "plg.demo.a", "loud", nil)}, false},
		{"link with a path", "page", []Element{LinkPage("plg.demo.a", "../admin")}, false},
		{"meter out of range", "page", []Element{Meter(1.5, "plg.demo.a", "ok", "150 %")}, false},
		{"no elements", "page", nil, false},
		{"provider point", "provider", []Element{Status("success", "plg.demo.a")}, false},
		{"key of the core", "page", []Element{Notice("warning", "admin.mode")}, false},
	}
	for _, c := range cases {
		if err := ok(c.point, c.elems...); (err == nil) != c.valid {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	var many []Element
	for i := 0; i < contract.Limits.ElementsPerAnswer+1; i++ {
		many = append(many, Text("plg.demo.a"))
	}
	if ok("page", many...) == nil {
		t.Error("41 elements accepted")
	}
	if ok("page", many[1:]...) != nil {
		t.Error("40 elements refused")
	}
}

func TestInheritedNeedsListenFDs(t *testing.T) {
	t.Setenv("LISTEN_FDS", "")
	if _, err := Inherited(); err == nil {
		t.Fatal("no inherited stream without LISTEN_FDS=1")
	}
}
