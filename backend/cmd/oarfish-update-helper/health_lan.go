package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The LAN criteria of the health check (ADR 0012 N9, TR1c-3). When the loopback
// /healthz lists LAN addresses, the helper also asks for the page, the session
// status, the typed refusal of an empty sign-in and /readyz over the first LAN
// address, over TLS pinned to the certificate that /healthz names. crypto/tls
// only: net/http stays out of the helper (ADR 0010 U1).

// lanVerdict is what the LAN criteria found.
type lanVerdict int

const (
	lanNA       lanVerdict = iota // /healthz lists no address the helper may probe
	lanPass                       // every criterion held
	lanFail                       // the address exists and a criterion failed
	lanUntested                   // the address is gone: the loopback criteria decide
)

// lanMode says what a health poll does with the LAN criteria.
type lanMode int

const (
	lanSkip   lanMode = iota // not asked (the rollback target is checked over loopback only)
	lanDecide                // a failed criterion fails the poll (the check after a restart)
	lanInform                // the verdict is recorded and does not decide (the pre-check)
)

// The result codes of the LAN criteria (ADR 0010 U15 rule 6: additive values of
// reason_code and of the rollback reason).
const (
	reasonLANFailed       = "lan_failed"        // rolled back: the LAN path of the new version failed
	reasonLANUntested     = "lan_untested"      // success: the address was gone, loopback decided
	reasonLANBrokenBefore = "lan_broken_before" // success: the LAN path failed before the update and after it
)

// lanReport is the `lan` member of the loopback /healthz.
type lanReport struct {
	Addresses []string `json:"addresses"`
	Cert      string   `json:"cert_sha256"`
}

// parseLANReport reads the member `lan` of a /healthz body. A body without it,
// or with something other than the two known members, has no report: an older
// service lists nothing and is checked over loopback only.
func parseLANReport(body []byte) (lanReport, bool) {
	var top struct {
		LAN json.RawMessage `json:"lan"`
	}
	if json.Unmarshal(body, &top) != nil || len(top.LAN) == 0 || string(top.LAN) == "null" {
		return lanReport{}, false
	}
	dec := json.NewDecoder(bytes.NewReader(top.LAN))
	dec.DisallowUnknownFields()
	var rep lanReport
	if dec.Decode(&rep) != nil || len(rep.Addresses) > 64 {
		return lanReport{}, false
	}
	return rep, true
}

// privateLAN is the probe target rule (N1 ranges): IPv4 in 10.0.0.0/8,
// 172.16.0.0/12 or 192.168.0.0/16, IPv6 in fc00::/7; no zone, no mapped form.
func privateLAN(a netip.Addr) bool {
	if !a.IsValid() || a.Zone() != "" || a.Is4In6() {
		return false
	}
	for _, p := range lanRanges {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

var lanRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("fc00::/7"),
}

// lanProber holds what a production helper fixes: the port and the ranges. Tests
// replace it to reach a test server on loopback.
type lanProber struct {
	port    string
	allowed func(netip.Addr) bool
	timeout time.Duration
}

var productionProber = lanProber{port: "8484", allowed: privateLAN, timeout: httpTimeout}

func (h *handler) prober() lanProber {
	if h.lanProbe != nil {
		return *h.lanProbe
	}
	return productionProber
}

// target is the first listed address the helper may probe; every other
// address in the list is ignored.
func (p lanProber) target(rep lanReport) (netip.Addr, bool) {
	for _, s := range rep.Addresses {
		a, err := netip.ParseAddr(s)
		if err == nil && p.allowed(a) {
			return a, true
		}
	}
	return netip.Addr{}, false
}

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// probe runs the four criteria. get is the loopback client (for /readyz).
func (p lanProber) probe(rep lanReport, loopback string, get func(addr, path string) (int, []byte, error)) lanVerdict {
	ip, ok := p.target(rep)
	if !ok {
		return lanNA
	}
	// The address must be one the helper can bind as a source address. An
	// address that is gone cannot be, and then the LAN is not testable.
	pc, err := net.ListenPacket("udp", net.JoinHostPort(ip.String(), "0"))
	if err != nil {
		if errors.Is(err, syscall.EADDRNOTAVAIL) {
			return lanUntested
		}
		return lanFail
	}
	pc.Close()
	if !hex64.MatchString(rep.Cert) {
		return lanFail // nothing to pin to
	}
	c := &lanConn{p: p, ip: ip, pin: rep.Cert}

	// 1. GET / is 200 and names a script, and that script is 200 with a
	// JavaScript type.
	code, _, body, err := c.do("GET", "/", "")
	if err != nil {
		if errors.Is(err, syscall.EADDRNOTAVAIL) {
			return lanUntested
		}
		return lanFail
	}
	if code != 200 {
		return lanFail
	}
	src, ok := scriptSource(body)
	if !ok {
		return lanFail
	}
	code, hdr, _, err := c.do("GET", src, "")
	if err != nil || code != 200 || !javascriptType(hdr["content-type"]) {
		return lanFail
	}

	// 2. GET /api/v1/session is 200 with login_required or setup_required.
	code, _, body, err = c.do("GET", "/api/v1/session", "")
	if err != nil || code != 200 {
		return lanFail
	}
	var st struct {
		State string `json:"state"`
	}
	if json.Unmarshal(body, &st) != nil || (st.State != "login_required" && st.State != "setup_required") {
		return lanFail
	}

	// 3. The empty-object POST is the typed refusal that shows the Host,
	// Origin, content-type, body and route layers: 400 invalid_request, or in
	// setup mode, where the route answers before the body is read, 401
	// setup_required.
	wantCode, wantErr := 400, "invalid_request"
	if st.State == "setup_required" {
		wantCode, wantErr = 401, "setup_required"
	}
	code, _, body, err = c.do("POST", "/api/v1/session", "{}")
	if err != nil || code != wantCode || errorCodeOf(body) != wantErr {
		return lanFail
	}

	// 4. /readyz over loopback reports the account file and the hash.
	code, body, err = get(loopback, readyPath)
	if err != nil || code != 200 {
		return lanFail
	}
	var rd struct {
		Status      *string `json:"status"`
		AccountFile *bool   `json:"account_file"`
		Argon2      *bool   `json:"argon2"`
	}
	if json.Unmarshal(body, &rd) != nil || rd.Status == nil || *rd.Status != "ok" ||
		rd.AccountFile == nil || !*rd.AccountFile || rd.Argon2 == nil || !*rd.Argon2 {
		return lanFail
	}
	return lanPass
}

func errorCodeOf(body []byte) string {
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	return e.Error.Code
}

var scriptTag = regexp.MustCompile(`(?i)<script\b[^>]*?\bsrc\s*=\s*["']([^"']+)["']`)
var scriptPath = regexp.MustCompile(`^/[A-Za-z0-9._~/_-]{1,200}$`)

// scriptSource is the path of the first script a page names. Only a path on the
// same origin counts.
func scriptSource(page []byte) (string, bool) {
	m := scriptTag.FindSubmatch(page)
	if m == nil {
		return "", false
	}
	src := string(m[1])
	if strings.HasPrefix(src, "//") || strings.Contains(src, "..") || !scriptPath.MatchString(src) {
		return "", false
	}
	return src, true
}

func javascriptType(ct string) bool {
	mt, _, _ := strings.Cut(ct, ";")
	switch strings.ToLower(strings.TrimSpace(mt)) {
	case "text/javascript", "application/javascript":
		return true
	}
	return false
}

// lanConn makes one request per connection to the LAN address, with that
// address as the source, over TLS pinned to the SHA-256 of the certificate.
type lanConn struct {
	p   lanProber
	ip  netip.Addr
	pin string
}

var errPin = errors.New("the certificate is not the pinned one")

func (c *lanConn) do(method, path, body string) (int, map[string]string, []byte, error) {
	hostport := net.JoinHostPort(c.ip.String(), c.p.port)
	d := net.Dialer{Timeout: c.p.timeout, LocalAddr: &net.TCPAddr{IP: c.ip.AsSlice()}}
	raw, err := d.Dial("tcp", hostport)
	if err != nil {
		return 0, nil, nil, err
	}
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(c.p.timeout))
	pin := c.pin
	conn := tls.Client(raw, &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The certificate is self-signed; what is checked is the pin.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errPin
			}
			sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
			if hex.EncodeToString(sum[:]) != pin {
				return errPin
			}
			return nil
		},
	})
	if err := conn.Handshake(); err != nil {
		return 0, nil, nil, err
	}
	req := method + " " + path + " HTTP/1.0\r\nHost: " + hostport + "\r\nConnection: close\r\n"
	if method == "POST" {
		req += "Origin: https://" + hostport + "\r\nContent-Type: application/json\r\nContent-Length: " + strconv.Itoa(len(body)) + "\r\n"
	}
	req += "\r\n" + body
	if _, err := conn.Write([]byte(req)); err != nil {
		return 0, nil, nil, err
	}
	raw2, err := io.ReadAll(io.LimitReader(conn, maxHTTPBytes))
	if err != nil && len(raw2) == 0 {
		return 0, nil, nil, err
	}
	return parseHTTPHeaders(raw2)
}

// parseHTTPHeaders is parseHTTP with the header lines (names in lower case, the
// first value of a name).
func parseHTTPHeaders(raw []byte) (int, map[string]string, []byte, error) {
	head, _, ok := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !ok {
		return 0, nil, nil, errHTTP
	}
	code, body, err := parseHTTP(raw)
	if err != nil {
		return 0, nil, nil, err
	}
	hdr := map[string]string{}
	lines := strings.Split(string(head), "\r\n")
	for _, l := range lines[1:] {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if _, seen := hdr[k]; !seen {
			hdr[k] = strings.TrimSpace(v)
		}
	}
	return code, hdr, body, nil
}
