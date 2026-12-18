package pluginhost

import (
	"testing"

	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// FuzzDecodeLine: the host's reading of a plugin line (hello, call, result)
// never panics, and what it accepts has the members of protocol 1 only.
func FuzzDecodeLine(f *testing.F) {
	for _, s := range []string{
		`{"type":"hello","plugin":"probe","protocol":1}`,
		`{"type":"call","cid":"0123456789abcdef","seq":1,"name":"system.summary","args":{}}`,
		`{"type":"call","cid":"0123456789abcdef","seq":5,"name":"x","args":{"a":"b"}}`,
		`{"type":"result","cid":"0123456789abcdef","ok":true,"elements":[]}`,
		`{"type":"result","cid":"0123456789abcdef","ok":false,"code":"failed"}`,
		`{"type":"result","cid":"0123456789abcdef","ok":true,"data":{"state":"ready","version":"0.2.0"}}`,
		`{"type":"event"}`, `[]`, ``,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		_ = validHello(line, "probe")
		typ, fields, ok := decodeLine(line)
		if !ok {
			return
		}
		switch typ {
		case "call":
			if len(line) > MaxLine {
				t.Fatal("a long call line was accepted")
			}
			name, args, seq, ok := decodeCall(fields, "0123456789abcdef")
			if ok && (name == "" || seq < 1 || seq > MaxCalls+1 || len(args) > 16) {
				t.Fatalf("accepted %q %v %d", name, args, seq)
			}
		case "result":
			if fields["type"] == nil || fields["cid"] == nil || fields["ok"] == nil {
				t.Fatal("a result without its members")
			}
		default:
			t.Fatalf("type %q accepted", typ)
		}
	})
}

// FuzzProviderAnswer: the decoder of diagnostic.probe accepts only its two
// members with their closed forms.
func FuzzProviderAnswer(f *testing.F) {
	f.Add([]byte(`{"state":"ready","version":"0.2.0"}`))
	f.Add([]byte(`{"state":"degraded","version":"1.0.0-alpha.1"}`))
	f.Add([]byte(`{"state":"ready","version":"0.2.0","x":1}`))
	f.Add([]byte(`{"state":"connected","object_state":"in_use","addresses":["100.64.0.1"],"interface":"tailscale0","network":"example-net"}`))
	f.Add([]byte(`{"interface":"tailscale0","prefixes":["100.64.0.1/32"],"default_route":"no","dns":"no","firewall":"no"}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		v, err := strictjson.Parse(raw, 4)
		if err != nil {
			return
		}
		if d, ok := checkConnectivityState(v); ok {
			s := d.(ConnectivityState)
			if len(s.Addresses) > maxConnectivityAddresses || !plainLine(s.Network) || !isInterface(s.Interface) || len(v.Members) != 5 {
				t.Fatalf("accepted %+v", s)
			}
		}
		if d, ok := checkConnectivityClaims(v); ok {
			c := d.(ConnectivityClaims)
			if len(c.Prefixes) > maxConnectivityPrefixes || !isInterface(c.Interface) || len(v.Members) != 5 {
				t.Fatalf("accepted %+v", c)
			}
		}
		d, ok := checkDiagnosticState(v)
		if !ok {
			return
		}
		s := d.(DiagnosticState)
		if s.State != "ready" && s.State != "degraded" || !reVersion.MatchString(s.Version) || len(v.Members) != 2 {
			t.Fatalf("accepted %+v", s)
		}
	})
}
