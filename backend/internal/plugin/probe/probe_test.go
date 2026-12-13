package probe

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"regexp"
	"syscall"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/sdk"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
)

func decoded(t *testing.T) *manifest.Manifest {
	t.Helper()
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Decode(Manifest(), Texts(), v, manifest.Product)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The embedded manifest decodes with the product vocabulary and names this
// package's id, version and handlers.
func TestManifestMatchesTheHandlers(t *testing.T) {
	m := decoded(t)
	if m.ID != ID || m.Version != Version {
		t.Fatalf("manifest %s %s, code %s %s", m.ID, m.Version, ID, Version)
	}
	p := Plugin()
	for _, c := range m.Contributions {
		if _, ok := p.Views[c.Point+"/"+c.View]; !ok {
			t.Errorf("no handler for %s/%s", c.Point, c.View)
		}
	}
	if len(p.Views) != len(m.Contributions) {
		t.Error("a handler without a contribution")
	}
}

// Each view over a socket pair with a fake host: a valid answer within the
// limits of its point, and every key it uses is in both locale files.
func TestViewsAnswerInBothLanguages(t *testing.T) {
	m := decoded(t)
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	conn := func(fd int) net.Conn {
		f := os.NewFile(uintptr(fd), "s")
		defer f.Close()
		c, err := net.FileConn(f)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	pc, hc := conn(fds[0]), conn(fds[1])
	defer hc.Close()
	done := make(chan error, 1)
	go func() { done <- sdk.Serve(pc, Plugin(), sdk.Options{}) }()
	r := bufio.NewReader(hc)
	read := func() []byte {
		_ = hc.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, err := r.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	read() // hello
	keyRe := regexp.MustCompile(`"(plg\.[a-z0-9_.]+)"`)
	for _, c := range m.Contributions {
		hc.Write([]byte(`{"type":"view","cid":"t1","point":"` + c.Point + `","view":"` + c.View + `"}` + "\n"))
		line := read()
		var res struct {
			Type     string            `json:"type"`
			OK       bool              `json:"ok"`
			Code     string            `json:"code"`
			Elements []json.RawMessage `json:"elements"`
		}
		if err := json.Unmarshal(line, &res); err != nil || res.Type != "result" || !res.OK {
			t.Fatalf("%s: %s", c.Point, line)
		}
		for _, k := range keyRe.FindAllStringSubmatch(string(line), -1) {
			for _, lang := range []string{"de", "en"} {
				if m.Texts[lang][k[1]] == "" {
					t.Errorf("%s: key %s missing in %s", c.Point, k[1], lang)
				}
			}
		}
	}
	hc.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
