package main

// The operations of the class tailscale (ADR 0016 T2 to T4, T8): status and use
// (G9.1), login, up, down and logout (G9.2). This is the one file that runs the
// vendor's program: by its absolute path, with a fixed argument list and an
// empty environment. No shell, and nothing of a request is in a list.
//
// Everything the program prints is untrusted input: bounded, decoded into the
// fields of T4 by exact member name, cleaned, and everything else is left in
// this process. Peers, users, e-mail addresses and tailnet domain names never
// leave it. Its standard error is discarded and its exit text is not read.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	tailscaleProgram = "/usr/bin/tailscale"
	tailscaleSocket  = "/run/tailscale/tailscaled.sock"

	// statusTimeout is below the broker's wait for the result.
	statusTimeout = 8 * time.Second

	maxStatusOutput = 1 << 20
	maxVendorString = 4 << 10 // a longer string is not the form of the answer
	maxVendorIPs    = 16
	maxVendorHealth = 64

	maxTailnetRunes = 128
	maxNodeRunes    = 63
	maxAddresses    = 4
	maxHealth       = 4
	maxHealthRunes  = 200

	// controlTimeout bounds down, logout and up; loginWait is how long the
	// vendor's program waits in login_start before it gives up on its own. The
	// daemon keeps the login address after that.
	controlTimeout = 12 * time.Second
	upTimeout      = "--timeout=10s"
	loginTimeout   = "--timeout=5s"

	// The answers of refusal.
	refusalNone          = "none"
	refusalNotInstalled  = "tailscale_not_installed"
	refusalUnreachable   = "tailscale_daemon_unreachable"
	refusalOutputInvalid = "tailscale_output_invalid"
	refusalCLIFailed     = "tailscale_cli_failed"
	refusalState         = "tailscale_state"
	refusalLoginURL      = "tailscale_login_url_invalid"
)

// loginURLForm is the only login address that leaves the worker: the vendor's
// host over https, the path of a login, and nothing else (ADR 0016 T3). The
// broker and the core check the same form.
var loginURLForm = regexp.MustCompile(`^https://login\.tailscale\.com/a/[A-Za-z0-9]{12,32}$`)

// The two values of the kept shield (ADR 0012 A6 T-7). up is the default of
// ADR 0016 T8: nothing on the tailnet reaches the device. down holds only while
// the person switched the setting tailnet_access on.
const (
	shieldsUp   = "up"
	shieldsDown = "down"
)

// ownSettings is the fixed list of ADR 0016 T8 for a daemon Oarfish set up: it
// takes no name resolution, no routes and no firewall rules from the network,
// makes no one an operator and, unless the kept shield is down, lets nothing on
// the network reach the device. There are exactly two forms of it.
func ownSettings(open bool) []string {
	shields := "--shields-up=true"
	if open {
		shields = "--shields-up=false"
	}
	return []string{"--reset", "--accept-dns=false", "--accept-routes=false", "--netfilter-mode=off",
		shields, "--ssh=false", "--advertise-routes=", "--advertise-exit-node=false", "--exit-node=", "--operator="}
}

// shieldsSetting is the fixed vector of tailscale.shields for a running daemon:
// it changes this one preference and no other.
func shieldsSetting(open bool) []string {
	if open {
		return []string{"set", "--shields-up=false"}
	}
	return []string{"set", "--shields-up=true"}
}

// backendStates is the closed set of the daemon's state words.
var backendStates = []string{"NoState", "InUseOtherUser", "NeedsLogin", "NeedsMachineAuth", "Stopped", "Starting", "Running"}

// tailscaleStatus is the answer: the fields of T4.
type tailscaleStatus struct {
	State     string   `json:"state"`
	Tailnet   string   `json:"tailnet"`
	Node      string   `json:"node"`
	Addresses []string `json:"addresses"`
	Version   string   `json:"version"`
	Health    []string `json:"health"`
	// LoginURL is the address of an open login, empty without one. It is
	// Offline: the daemon runs, but the tailnet does not see the node. Left out
	// when false, so that an older service still reads the answer.
	Offline bool `json:"offline,omitempty"`
	// sensitive: whoever completes it decides the network the device joins.
	LoginURL string `json:"login_url"`
	// badLoginURL: the daemon gave an address of another form.
	badLoginURL bool
}

// vendor is how the worker reaches the vendor's program and daemon. The
// production value is made of the constants; the tests use temporary files.
type vendor struct {
	program, socket string
	timeout         time.Duration
	packageList     string
}

var productionVendor = vendor{program: tailscaleProgram, socket: tailscaleSocket, timeout: statusTimeout, packageList: packageList}

// programFact is present, absent or unknown.
func programFact(path string) string {
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "absent"
	case err != nil:
		return "unknown"
	case !fi.Mode().IsRegular():
		return "absent"
	}
	return "present"
}

// reachable connects to the daemon's socket and closes again.
func reachable(path string) bool {
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return false
	}
	defer syscall.Close(fd)
	syscall.CloseOnExec(fd)
	return syscall.Connect(fd, &syscall.SockaddrUnix{Name: path}) == nil
}

// boundedOutput keeps at most max bytes and remembers that there was more. It
// never refuses a write, so the program ends on its own.
type boundedOutput struct {
	data []byte
	max  int
	over bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	if room := b.max - len(b.data); len(p) > room {
		b.over = true
		b.data = append(b.data, p[:room]...)
	} else {
		b.data = append(b.data, p...)
	}
	return len(p), nil
}

// status reads the daemon's state through the vendor's program. The refusal is
// "none" and st is set, or st is nil.
func (v vendor) status() (refusal string, st *tailscaleStatus) {
	switch programFact(v.program) {
	case "absent":
		return refusalNotInstalled, nil
	case "unknown":
		return refusalCLIFailed, nil
	}
	if !reachable(v.socket) {
		return refusalUnreachable, nil
	}
	out := &boundedOutput{max: maxStatusOutput}
	err := v.run(v.timeout, out, "status", "--json", "--peers=false")
	switch {
	case out.over:
		return refusalOutputInvalid, nil
	case err != nil:
		return refusalCLIFailed, nil
	}
	s, ok := parseStatus(out.data)
	if !ok {
		return refusalOutputInvalid, nil
	}
	return refusalNone, &s
}

// run runs the vendor's program once. Standard error is discarded; standard
// output only goes to out.
func (v vendor) run(timeout time.Duration, out io.Writer, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, v.program, append([]string{"--socket=" + v.socket}, args...)...)
	cmd.Env = []string{}
	cmd.Dir = "/"
	cmd.Stdout = out
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

// control runs login_start, up, down, logout, shields_down or shields_up.
// managed says that Oarfish set the daemon up; the broker takes it from its
// ledger. open is the kept shield (down) for login_start and up, which the
// broker keeps too. A daemon Oarfish only uses
// gets the bare up and down, so that none of its settings change, and is never
// signed in or out, nor its shield changed. Each operation first reads the
// daemon's state and refuses one in which it makes no sense; a shield
// operation on a daemon that does not run changes nothing here, because its next up carries
// the kept value.
func (v vendor) control(op string, managed, open bool) (refusal string) {
	if !managed && op != "tailscale.up" && op != "tailscale.down" {
		return "host_not_managed"
	}
	refusal, st := v.status()
	if refusal != refusalNone {
		return refusal
	}
	var states []string
	var args []string
	switch op {
	case "tailscale.login_start":
		states, args = []string{"NeedsLogin"}, append(append([]string{"up"}, ownSettings(open)...), loginTimeout)
	case "tailscale.up":
		states, args = []string{"Stopped"}, []string{"up"}
		if managed {
			args = append(append(args, ownSettings(open)...), upTimeout)
		}
	case "tailscale.shields_down", "tailscale.shields_up":
		if !slices.Contains([]string{"Running", "Starting", "NeedsMachineAuth"}, st.State) {
			return refusalNone
		}
		states, args = []string{"Running", "Starting", "NeedsMachineAuth"}, shieldsSetting(op == "tailscale.shields_down")
	case "tailscale.down":
		states, args = []string{"Running", "Starting", "NeedsMachineAuth"}, []string{"down"}
	case "tailscale.logout":
		states, args = []string{"Running", "Stopped", "Starting", "NeedsMachineAuth"}, []string{"logout"}
	default:
		return refusalCLIFailed
	}
	if !slices.Contains(states, st.State) {
		return refusalState
	}
	err := v.run(controlTimeout, io.Discard, args...)
	if op != "tailscale.login_start" {
		if err != nil {
			return refusalCLIFailed
		}
		return refusalNone
	}
	// The program ends with an error while the login is open: what counts is
	// the address the daemon holds.
	switch refusal, st = v.status(); {
	case refusal != refusalNone:
		return refusal
	case st.LoginURL != "":
		return refusalNone
	case st.badLoginURL:
		return refusalLoginURL
	}
	return refusalCLIFailed
}

// member decodes the member name of obj into dst. A missing or null member
// leaves dst as it is; a wrong type is false.
func member[T any](obj map[string]json.RawMessage, name string, dst *T) bool {
	raw, has := obj[name]
	if !has || string(raw) == "null" {
		return true
	}
	return json.Unmarshal(raw, dst) == nil
}

var (
	versionForm = regexp.MustCompile(`^[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}`)
	ipv4Form    = regexp.MustCompile(`[0-9]{1,3}(\.[0-9]{1,3}){3}`)
	ipv6Form    = regexp.MustCompile(`(?i)[0-9a-f]{0,4}(:[0-9a-f]{0,4}){3,}|[0-9a-f]{1,4}::|::[0-9a-f]{1,4}`)
)

// parseStatus decodes the vendor's JSON. Members it does not name are
// ignored, because the vendor adds members; a named one with a wrong type, a
// bad length or an unknown state word refuses the whole answer. The members
// Peer and User are never read.
func parseStatus(data []byte) (tailscaleStatus, bool) {
	var bad tailscaleStatus
	var top map[string]json.RawMessage
	if json.Unmarshal(data, &top) != nil || top == nil {
		return bad, false
	}
	var state, version, suffix, loginURL string
	var self, tailnet map[string]json.RawMessage
	var ips, health []string
	if !member(top, "BackendState", &state) || !member(top, "Version", &version) || !member(top, "MagicDNSSuffix", &suffix) ||
		!member(top, "Self", &self) || !member(top, "CurrentTailnet", &tailnet) ||
		!member(top, "TailscaleIPs", &ips) || !member(top, "Health", &health) || !member(top, "AuthURL", &loginURL) {
		return bad, false
	}
	var node, name string
	online := true // a missing member says nothing
	if !member(self, "Online", &online) || !member(self, "HostName", &node) || !member(tailnet, "Name", &name) {
		return bad, false
	}
	for _, s := range append([]string{state, version, suffix, node, name, loginURL}, health...) {
		if len(s) > maxVendorString {
			return bad, false
		}
	}
	short := versionForm.FindString(version)
	if !slices.Contains(backendStates, state) || short == "" || len(ips) > maxVendorIPs || len(health) > maxVendorHealth {
		return bad, false
	}
	st := tailscaleStatus{State: state, Version: short, Node: clean(node, maxNodeRunes), Addresses: []string{}, Health: []string{}}
	for _, s := range ips {
		ip, err := netip.ParseAddr(s)
		if err != nil || ip.Zone() != "" {
			return bad, false
		}
		if len(st.Addresses) < maxAddresses {
			st.Addresses = append(st.Addresses, ip.String())
		}
	}
	// A daemon whose node the tailnet no longer reaches (deleted there, or no
	// network) still says Running.
	st.Offline = state == "Running" && !online
	suffix = strings.ToLower(strings.Trim(clean(suffix, maxVendorString), "."))
	// The tailnet's name of a personal account is an e-mail address, and the
	// default name of another is its domain suffix: neither is passed on.
	full := clean(name, maxVendorString)
	if low := strings.ToLower(full); !strings.Contains(low, "@") && !strings.HasSuffix(low, ".ts.net") && low != suffix {
		st.Tailnet = clean(name, maxTailnetRunes)
	}
	for _, h := range health {
		text := clean(h, maxVendorString)
		if text == "" || private(text, suffix, full) || len(st.Health) == maxHealth {
			continue
		}
		st.Health = append(st.Health, clean(text, maxHealthRunes))
	}
	// An address of another form is left out, not an error: the rest of the
	// status is still true.
	switch {
	case state != "NeedsLogin" || loginURL == "":
	case loginURLForm.MatchString(loginURL):
		st.LoginURL = loginURL
	default:
		st.badLoginURL = true
	}
	return st, true
}

// private: a notice that could name a person, a tailnet, an address or a login
// link is dropped as a whole.
func private(text, suffix, tailnet string) bool {
	low := strings.ToLower(text)
	switch {
	case strings.Contains(low, "@"), strings.Contains(low, "://"), strings.Contains(low, ".ts.net"),
		suffix != "" && strings.Contains(low, suffix),
		tailnet != "" && strings.Contains(low, strings.ToLower(tailnet)),
		ipv4Form.MatchString(text), ipv6Form.MatchString(text):
		return true
	}
	return false
}

// clean removes control and other non-graphic characters and cuts to max runes.
func clean(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range strings.ToValidUTF8(s, "") {
		if n >= max {
			break
		}
		if r == '\t' || r == '\n' {
			r = ' '
		}
		if r != ' ' && (!unicode.IsPrint(r) || unicode.IsControl(r)) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// packageList exists while dpkg has the vendor's package on the system.
const packageList = "/var/lib/dpkg/info/tailscale.list"

// adopt answers tailscale.adopt: Oarfish takes a foreign Tailscale over. Only
// one installed as a package can be taken over, because Oarfish must be able to
// remove what it manages. The confirmation was made on a foreign object or on
// one in use.
func (v vendor) adopt(preflight string) (refusal string) {
	switch programFact(v.program) {
	case "absent":
		return refusalNotInstalled
	case "unknown":
		return "host_unknown"
	}
	switch _, err := os.Lstat(v.packageList); {
	case errors.Is(err, fs.ErrNotExist):
		return "host_foreign_present"
	case err != nil:
		return "host_unknown"
	}
	if preflightID("package", "tailscale", "foreign") != preflight && preflightID("package", "tailscale", "in_use") != preflight {
		return "host_changed"
	}
	return refusalNone
}

// use answers tailscale.use: the worker reads the host fact itself and accepts
// the confirmation only when it was made on the state the host has. The broker
// holds the ledger and calls this only when it has no entry of Tailscale, so
// the state of a present program is foreign.
func (v vendor) use(preflight string) (refusal string) {
	switch programFact(v.program) {
	case "absent":
		return refusalNotInstalled
	case "unknown":
		return "host_unknown"
	}
	if preflightID("package", "tailscale", "foreign") != preflight {
		return "host_changed"
	}
	return refusalNone
}
