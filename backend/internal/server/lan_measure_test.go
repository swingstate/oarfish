package server

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/tlscert"
)

// TestLANMeasure measures the memory of 64 idle TLS connections and the CPU
// time of a handshake of the LAN listener, in a child process that runs only
// the gate, the TLS listener and an HTTP server. It runs only with
// OARFISH_MEASURE=1 and says what it measured; the numbers are those of the
// machine it runs on, not of the device (TR1d measures the device).
//
//	OARFISH_MEASURE=1 go test -run '^TestLANMeasure$' -v ./internal/server
func TestLANMeasure(t *testing.T) {
	if os.Getenv("OARFISH_MEASURE_CHILD") == "1" {
		measureChild()
		return
	}
	if os.Getenv("OARFISH_MEASURE") != "1" {
		t.Skip("set OARFISH_MEASURE=1 to measure")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLANMeasure$")
	cmd.Env = append(os.Environ(), "OARFISH_MEASURE_CHILD=1")
	in, _ := cmd.StdinPipe()
	outPipe, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = fmt.Fprintln(in, "quit"); _ = cmd.Wait() }()
	out := bufio.NewScanner(outPipe)
	read := func(prefix string) string {
		for out.Scan() {
			if rest, ok := strings.CutPrefix(out.Text(), prefix); ok {
				return rest
			}
		}
		t.Fatalf("the child said nothing for %q", prefix)
		return ""
	}
	addr := read("ADDR ")
	stat := func() (rssKB int, cpu time.Duration) {
		_, _ = fmt.Fprintln(in, "stat")
		f := strings.Fields(read("STAT "))
		rss, _ := strconv.Atoi(f[0])
		us, _ := strconv.Atoi(f[1])
		return rss, time.Duration(us) * time.Microsecond
	}
	dial := func() *tls.Conn {
		c, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}

	rss0, _ := stat()
	var conns []*tls.Conn
	t.Logf("machine: %s/%s, %s; server in a child process; TLS 1.3, ECDSA P-256; NOT the device", runtime.GOOS, runtime.GOARCH, runtime.Version())
	t.Logf("RSS of the new server process, 0 connections: %d kB", rss0)
	for _, n := range []int{16, 64} {
		for len(conns) < n {
			c := dial()
			if _, err := fmt.Fprint(c, "GET /healthz HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			conns = append(conns, c)
		}
		time.Sleep(300 * time.Millisecond)
		rss, _ := stat()
		t.Logf("RSS with %2d idle TLS connections: %d kB (+%d kB)", n, rss, rss-rss0)
	}
	for _, c := range conns {
		c.Close()
	}
	time.Sleep(300 * time.Millisecond)
	rssAfter, cpu0 := stat()
	t.Logf("RSS after the connections closed: %d kB", rssAfter)

	const n = 300
	for i := 0; i < n; i++ {
		dial().Close()
	}
	time.Sleep(200 * time.Millisecond)
	_, cpu1 := stat()
	t.Logf("server CPU time per full handshake (%d one after another, loopback, no resumption, accept and HTTP layer included): %.2f ms", n, float64(cpu1-cpu0)/float64(n)/1e6)
}

// measureChild is the server of the measurement.
func measureChild() {
	dir, _ := os.MkdirTemp("", "oarfish-measure")
	defer os.RemoveAll(dir)
	certs, err := tlscert.Open(tlscert.Config{Dir: dir + "/tls", Floor: time.Now().Add(-time.Hour)})
	if err != nil {
		panic(err)
	}
	if _, err := certs.Check(tlscert.Names{Host: "measure", Addrs: []netip.Addr{netip.MustParseAddr("192.168.0.7")}}); err != nil {
		panic(err)
	}
	lim := DefaultGateLimits
	lim.Reserve = 200 // the clients are on loopback and count against the reserve; the place per connection is the same
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	ln := TLSListener(raw, certs.TLSConfig(), NewGate(lim))
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})}
	go func() { _ = srv.Serve(ln) }()
	fmt.Println("ADDR", raw.Addr().String())
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		switch sc.Text() {
		case "stat":
			var ru syscall.Rusage
			_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
			cpu := time.Duration(ru.Utime.Nano()) + time.Duration(ru.Stime.Nano())
			fmt.Printf("STAT %d %d\n", rssKB(), cpu.Microseconds())
		case "quit":
			return
		}
	}
}

func rssKB() int {
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if rest, ok := strings.CutPrefix(l, "VmRSS:"); ok {
				n, _ := strconv.Atoi(strings.Fields(rest)[0])
				return n
			}
		}
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}
