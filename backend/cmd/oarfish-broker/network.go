package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/netip"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Network settings (ADR 0028 W2, W3, W5): DNS servers and IPv4 address of one
// interface, "Wi-Fi off with cable" and further Wi-Fi networks.
//
//	network.state    what the interfaces use, and whether a change waits
//	network.dns_set  sets a timer of systemd that takes the change back, then
//	                 applies the change so that a reboot takes it back too
//	network.confirm  stops the timer and makes the change permanent
//	network.revert   stops the timer and takes the change back
//	network.ipv4_set, .cable_only_set on: as dns_set
//	network.wifi_add, .wifi_forget, .cable_only_set off: at once
//
// The timer does not depend on the broker, the service or the browser. No
// answer about a change, no record and no journal line carries an address.
const (
	classNetwork       = "network"
	classNetworkRevert = "network-revert"
	classNetworkRadio  = "network-radio" // the repeated timer of W5

	opNetworkState   = "network.state"
	opNetworkDNSSet  = "network.dns_set"
	opNetworkConfirm = "network.confirm"
	opNetworkRevert  = "network.revert"
	opNetworkIPv4Set = "network.ipv4_set"
	opNetworkCable   = "network.cable_only_set"
	opNetworkWifiAdd = "network.wifi_add"
	opNetworkForget  = "network.wifi_forget"

	kindDNS   = "dns"
	kindIPv4  = "ipv4"
	kindCable = "cable"

	cableFileName  = "network-cable-only" // there: the choice of W5 is made
	radioTimerUnit = "oarfish-op-network-radio.timer"
	radioEverySecs = "15"
	maxSavedWifi   = 8

	networkFileName  = "network.json"
	networkWindow    = 180 * time.Second
	networkGrace     = 15 * time.Second // the timer and its worker may still be on the way
	networkTimerUnit = "oarfish-op-network-revert.timer"
	maxDNSServers    = 3
	maxNetworkOut    = 8 << 10
	networkTarget    = "worker/network"
)

var networkRate = map[string]int{opNetworkState: 120, opNetworkDNSSet: 6, opNetworkConfirm: 12, opNetworkRevert: 12,
	opNetworkIPv4Set: 6, opNetworkCable: 6, opNetworkWifiAdd: 6, opNetworkForget: 6}

func isNetworkSettingsOp(op string) bool { _, ok := networkRate[op]; return ok }

var networkRefusals = []code{codeNetworkUnsupported, codeNetworkInterface, codeNetworkAddress, codeNetworkOverridden, codeNetworkFailed,
	codeNetworkForeign, codeNetworkDNSNeeded, codeNetworkNoWifi, codeNetworkNoCable, codeWifiExists, codeWifiFull, codeWifiUnknown, codeWifiActive}

var interfaceForm = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,14}$`)

// usableServer: an address a resolver can have, in its usual writing.
func usableServer(s string) bool {
	a, err := netip.ParseAddr(s)
	return err == nil && a.Zone() == "" && a.String() == s && !a.IsUnspecified() && !a.IsMulticast() && !a.IsLoopback()
}

// validServers: none (automatic) or one to three different addresses.
func validServers(list []string) bool {
	if len(list) > maxDNSServers {
		return false
	}
	for i, s := range list {
		if !usableServer(s) || slices.Contains(list[:i], s) {
			return false
		}
	}
	return true
}

// networkWork is the member network of the worker's request.
type networkWork struct {
	Kind      string   `json:"kind,omitempty"`
	Interface string   `json:"interface,omitempty"`
	Servers   []string `json:"servers,omitempty"`
	Address   string   `json:"address,omitempty"`
	Router    string   `json:"router,omitempty"`
	On        bool     `json:"on,omitempty"`
	ID        string   `json:"id,omitempty"`
	Name      string   `json:"name,omitempty"`
	Password  string   `json:"password,omitempty"`
}

// networkFacts is the member network of a result of network.state.
type networkFacts struct {
	Backend    string        `json:"backend"`
	Links      []networkLink `json:"links"`
	Wifi       []savedWifi   `json:"wifi"`
	HasWifi    bool          `json:"has_wifi"`
	CableReady bool          `json:"cable_ready"`
}

type networkLink struct {
	Name    string   `json:"name"`
	Wifi    bool     `json:"wifi"`
	Own     bool     `json:"own"`
	DNS     []string `json:"dns"`
	Address string   `json:"address,omitempty"`
	Router  string   `json:"router,omitempty"`
	Fixed   bool     `json:"fixed,omitempty"`
	Locked  bool     `json:"locked,omitempty"`
}

type savedWifi struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// networkPending is the change that waits for its confirmation.
type networkPending struct {
	Kind             string   `json:"kind"`
	Interface        string   `json:"interface,omitempty"`
	Servers          []string `json:"servers"`
	Address          string   `json:"address,omitempty"`
	RemainingSeconds int      `json:"remaining_seconds"`
}

// networkAnswer is the member network of an answer. Expired: a change was not
// confirmed in time and has been taken back; told once.
type networkAnswer struct {
	Backend    string          `json:"backend"`
	Links      []networkLink   `json:"links"`
	Wifi       []savedWifi     `json:"wifi"`
	HasWifi    bool            `json:"has_wifi"`
	CableReady bool            `json:"cable_ready"`
	CableOnly  bool            `json:"cable_only"`
	Pending    *networkPending `json:"pending,omitempty"`
	Expired    bool            `json:"expired,omitempty"`
}

// networkChange is network.json. Armed is the time since boot just after the
// timer was set, CID the request of the timer's worker.
type networkChange struct {
	CID       string   `json:"cid"`
	Kind      string   `json:"kind"`
	Interface string   `json:"interface,omitempty"`
	Servers   []string `json:"servers,omitempty"`
	Address   string   `json:"address,omitempty"`
	Router    string   `json:"router,omitempty"`
	Armed     int64    `json:"armed_ms"`
}

func (c *networkChange) work() networkWork {
	return networkWork{Kind: c.Kind, Interface: c.Interface, Servers: c.Servers, Address: c.Address, Router: c.Router}
}

func (c *networkChange) valid() bool {
	link := interfaceForm.MatchString(c.Interface) && validServers(c.Servers)
	switch c.Kind {
	case kindCable:
		return c.Interface == ""
	case kindDNS:
		return link
	case kindIPv4:
		return link && (c.Address == "" || usableAddress(c.Address, c.Router))
	}
	return false
}

// usableAddress: a private IPv4 address with its prefix and a router in the
// same network.
func usableAddress(address, router string) bool {
	p, err := netip.ParsePrefix(address)
	r, rerr := netip.ParseAddr(router)
	if err != nil || rerr != nil || p.String() != address || r.String() != router {
		return false
	}
	a := p.Addr()
	if !a.Is4() || !r.Is4() || !a.IsPrivate() || p.Bits() < 8 || p.Bits() > 30 || !p.Contains(r) || a == r {
		return false
	}
	all := uint32(1)<<(32-p.Bits()) - 1
	host := func(x netip.Addr) uint32 {
		b := x.As4()
		return binary.BigEndian.Uint32(b[:]) & all
	}
	return host(a) != 0 && host(a) != all && host(r) != 0 && host(r) != all
}

func usableWifiName(s string) bool {
	return len(s) >= 1 && len(s) <= 32 && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

func usableWifiPassword(s string) bool {
	return len(s) >= 8 && len(s) <= 63 && !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r > '~' })
}

var wifiIDForm = regexp.MustCompile(`^[0-9a-f]{8}$`)

func decodeNetworkFacts(raw []byte) (*networkFacts, error) {
	var f networkFacts
	if !decodeInto(raw, &f) || f.Backend != "" && f.Backend != "networkmanager" && f.Backend != "networkd" || f.Links == nil || len(f.Links) > 8 || f.Wifi == nil || len(f.Wifi) > maxSavedWifi {
		return nil, errResult
	}
	for _, l := range f.Links {
		if !interfaceForm.MatchString(l.Name) || l.DNS == nil || len(l.DNS) > 8 || slices.ContainsFunc(l.DNS, func(s string) bool { return !usableServer(s) }) {
			return nil, errResult
		}
		if _, err := netip.ParsePrefix(l.Address); l.Address != "" && err != nil {
			return nil, errResult
		}
		if _, err := netip.ParseAddr(l.Router); l.Router != "" && err != nil {
			return nil, errResult
		}
	}
	for _, w := range f.Wifi {
		if !wifiIDForm.MatchString(w.ID) || !usableWifiName(w.Name) {
			return nil, errResult
		}
	}
	return &f, nil
}

func (b *broker) readChange() *networkChange {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, networkFileName), 1<<10)
	var c networkChange
	if err != nil || !decodeInto(data, &c) || len(c.CID) != cidLength || !isLowerHex(c.CID) || !c.valid() {
		return nil
	}
	return &c
}

// remaining is the time the change still waits; 0 or less: the timer is due,
// or the hardware was restarted.
func (b *broker) remaining(c *networkChange) time.Duration {
	now, err := b.admin.boot()
	armed := time.Duration(c.Armed) * time.Millisecond
	if err != nil || now < armed {
		return -networkWindow
	}
	return networkWindow - (now - armed)
}

// takenBack reports whether the worker of the timer took the change back.
func (b *broker) takenBack(c *networkChange) bool {
	data, found, err := b.readResult(c.CID)
	if !found || err != nil {
		return false
	}
	res, err := decodeResult(data, c.CID, opNetworkRevert, classNetworkRevert)
	return err == nil && res.Code == resultSuccess && res.Refusal == refusalNone
}

// takeBack runs the way back now and reports whether it worked.
func (b *broker) takeBack(c *networkChange) bool {
	back := request{Op: opNetworkRevert, CorrelationID: newCID()}
	_, refusal := b.runNetwork(back, back.CorrelationID, c.work())
	if refusal == "" {
		refusal = codeSuccess
	}
	b.recordWorker(back, networkTarget, refusal)
	return refusal == codeSuccess
}

// expire ends a change whose time is over. It is forgotten only when it is known
// to be taken back: by the worker of the timer, or else by one started here (the
// timer was lost, the hardware restarted, or the way back failed). Otherwise the
// change keeps waiting and the request of the timer's worker stays.
func (b *broker) expire(req request, c *networkChange) bool {
	// The timer is gone once it has fired; stopping it then fails, which is fine.
	b.stopRevertTimer()
	if running, ok := b.unitRunning(workerUnit(classNetworkRevert)); !ok || running {
		return false
	}
	if !b.takenBack(c) && !b.takeBack(c) {
		return false
	}
	b.recordWorker(request{Op: opNetworkRevert, CorrelationID: c.CID}, "worker/"+classNetworkRevert, codeNetworkExpired)
	b.forgetChange(req, c)
	return true
}

// forgetChange removes the marker and the request of the timer's worker.
func (b *broker) forgetChange(req request, c *networkChange) {
	b.recordFailed(req, removeFile(b.o.stateDir, networkFileName))
	b.dropRun(c.CID)
}

// stopRevertTimer reports whether the timer was stopped before it ran.
func (b *broker) stopRevertTimer() bool {
	r, err := b.systemctl(b.o.opDeadline, shapeUnitJob(verbStop, networkTimerUnit))
	if err != nil || r.TimedOut || r.Exit != 0 {
		return false
	}
	running, ok := b.unitRunning(workerUnit(classNetworkRevert))
	return ok && !running
}

// networkOp runs an operation on the network settings.
func (b *broker) networkOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	counted := func(a answer) answer {
		b.recordFailed(req, b.rec.reject(req.Op, networkTarget, "-", a.Code))
		return a
	}
	refuse := func(code code) answer {
		b.recordWorker(req, networkTarget, code)
		return answer{Code: code}
	}
	if req.Op != opNetworkState {
		if code := b.requireGrant(req); code != "" {
			return refuse(code)
		}
	}
	if ok, wait := b.takeNamedSlot(req.Op, networkRate[req.Op]); !ok {
		return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	// One operation on the network at a time.
	if !b.takeClass(classNetwork) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(classNetwork)
	if running, ok := b.unitRunning(workerUnit(classNetworkRevert)); !ok {
		return refuse(codeInternal)
	} else if running {
		return refuse(codeBusy)
	}
	pending, expired := b.readChange(), false
	// After a restart the clock of the change is meaningless (remaining is 0).
	if pending != nil && b.remaining(pending) <= -networkGrace && b.expire(req, pending) {
		pending, expired = nil, true
	}
	switch req.Op {
	case opNetworkState:
		res, refusal := b.runNetwork(req, req.CorrelationID, networkWork{})
		if refusal != "" {
			return counted(answer{Code: refusal})
		}
		out := &networkAnswer{Backend: res.Backend, Links: res.Links, Wifi: res.Wifi, HasWifi: res.HasWifi, CableReady: res.CableReady, CableOnly: b.cableOnly(), Expired: expired}
		if pending != nil {
			out.Pending = &networkPending{Kind: pending.Kind, Interface: pending.Interface, Servers: append([]string{}, pending.Servers...), Address: pending.Address,
				RemainingSeconds: int((max(b.remaining(pending), 0) + time.Second - 1) / time.Second)}
		}
		// The repeated timer is gone after a restart of the hardware; the
		// service asks for the state when it starts. Armed already: refused.
		if out.CableOnly {
			b.armRadio()
		}
		return counted(answer{Code: codeSuccess, Network: out})
	case opNetworkDNSSet, opNetworkIPv4Set, opNetworkCable, opNetworkWifiAdd, opNetworkForget:
		if pending != nil {
			return refuse(codeNetworkPending)
		}
		switch req.Op {
		case opNetworkDNSSet:
			return b.trial(req, &networkChange{Kind: kindDNS, Interface: req.Interface, Servers: req.Servers})
		case opNetworkIPv4Set:
			return b.trial(req, &networkChange{Kind: kindIPv4, Interface: req.Interface, Servers: req.Servers, Address: req.Address, Router: req.Router})
		case opNetworkCable:
			if on := req.NetworkState == "on"; on == b.cableOnly() {
				return refuse(codeAlreadyInState)
			} else if on {
				return b.trial(req, &networkChange{Kind: kindCable})
			}
			return b.cableOff(req)
		case opNetworkWifiAdd:
			return b.atOnce(req, networkWork{ID: newCID()[:8], Name: req.WifiName, Password: req.WifiPassword})
		}
		return b.atOnce(req, networkWork{ID: req.WifiID})
	}
	// Confirm and revert.
	if pending == nil {
		if expired {
			return refuse(codeNetworkExpired)
		}
		return refuse(codeAlreadyInState)
	}
	// Too late to keep it; the timer is left alone.
	if req.Op == opNetworkConfirm && (b.remaining(pending) <= 0 || b.takenBack(pending)) {
		return refuse(codeNetworkExpired)
	}
	if !b.stopRevertTimer() && req.Op == opNetworkConfirm {
		return refuse(codeNetworkExpired)
	}
	_, refusal := b.runNetwork(req, req.CorrelationID, pending.work())
	if refusal == "" && req.Op == opNetworkConfirm && pending.Kind == kindCable {
		if writeAtomic(b.o.stateDir, cableFileName, []byte("on\n"), true) != nil || !b.armRadio() {
			b.recordFailed(req, removeFile(b.o.stateDir, cableFileName))
			refusal = codeInternal
		}
	}
	// What could not be kept is taken back. A way back that failed stays
	// pending: it is tried again when the time is over.
	if refusal == "" || req.Op == opNetworkConfirm && b.takeBack(pending) {
		b.forgetChange(req, pending)
	}
	if refusal != "" {
		return refuse(refusal)
	}
	b.recordWorker(req, networkTarget, codeSuccess)
	return answer{Code: codeSuccess}
}

// trial arms the timer and then applies the change.
func (b *broker) trial(req request, change *networkChange) answer {
	refuse := func(code code) answer {
		b.recordWorker(req, networkTarget, code)
		return answer{Code: code}
	}
	timer, ok := lookupClass(classNetworkRevert)
	now, err := b.admin.boot()
	run := newCID()
	if !ok || err != nil || run == "" || b.ensureWorkerDirs() != nil {
		return refuse(codeInternal)
	}
	change.CID, change.Armed = run, now.Milliseconds()
	work := change.work()
	apply := work
	if change.Kind == kindCable {
		apply.On = true
	}
	data, err := json.Marshal(change)
	if err != nil {
		return refuse(codeInternal)
	}
	if b.writeRequest(workerRequest{Op: opNetworkRevert, Class: timer.name, CorrelationID: run, Network: &work}) != nil {
		return refuse(codeInternal)
	}
	if writeAtomic(b.o.stateDir, networkFileName, append(data, '\n'), true) != nil {
		b.dropRun(run)
		return refuse(codeInternal)
	}
	if r, err := b.systemdRun(timer); err != nil || r.TimedOut || r.Exit != 0 {
		b.forgetChange(req, change)
		return refuse(codeInternal)
	}
	// The window of the page starts no earlier than the timer's.
	if now, err = b.admin.boot(); err == nil {
		change.Armed = now.Milliseconds()
		if data, err = json.Marshal(change); err == nil {
			b.recordFailed(req, writeAtomic(b.o.stateDir, networkFileName, append(data, '\n'), true))
		}
	}
	_, refusal := b.runNetwork(req, req.CorrelationID, apply)
	switch {
	case refusal == codeTimeout || refusal == codeEndedWithoutResult || refusal == codeResultInvalid:
		// Nobody knows how far the worker came: the timer takes it back.
		return refuse(refusal)
	case refusal != "":
		// Refused before anything was applied, or taken back for certain. Else
		// the timer and the change stay.
		untouched := []code{codeNetworkUnsupported, codeNetworkInterface, codeNetworkAddress, codeNetworkForeign, codeNetworkDNSNeeded, codeNetworkNoWifi, codeNetworkNoCable}
		if slices.Contains(untouched, refusal) || b.takeBack(change) {
			b.stopRevertTimer()
			b.forgetChange(req, change)
		}
		return refuse(refusal)
	}
	b.recordWorker(req, networkTarget, codeSuccess)
	return answer{Code: codeSuccess}
}

// atOnce runs an operation that needs no way back.
func (b *broker) atOnce(req request, work networkWork) answer {
	_, refusal := b.runNetwork(req, req.CorrelationID, work)
	if refusal == "" {
		refusal = codeSuccess
	}
	b.recordWorker(req, networkTarget, refusal)
	return answer{Code: refusal}
}

// cableOnly: the choice of W5 is made.
func (b *broker) cableOnly() bool {
	_, err := readSmallFile(filepath.Join(b.o.stateDir, cableFileName), 16)
	return err == nil
}

// armRadio sets the repeated timer. It fails where the timer is set already.
func (b *broker) armRadio() bool {
	class, ok := lookupClass(classNetworkRadio)
	if !ok || b.ensureWorkerDirs() != nil {
		return false
	}
	r, err := b.systemdRun(class)
	return err == nil && !r.TimedOut && r.Exit == 0
}

// cableOff ends the choice: no timer, Wi-Fi connected. No way back is needed.
func (b *broker) cableOff(req request) answer {
	// Failing is fine: after a restart no timer may be there.
	_, _ = b.systemctl(b.o.opDeadline, shapeUnitJob(verbStop, radioTimerUnit))
	a := b.atOnce(req, networkWork{On: false})
	// Without a Wi-Fi interface there is nothing to connect, but the choice goes.
	if a.Code == codeSuccess || a.Code == codeNetworkNoWifi {
		b.recordFailed(req, removeFile(b.o.stateDir, cableFileName))
		return answer{Code: codeSuccess}
	}
	b.armRadio()
	return a
}

// runNetwork starts the worker of an operation and waits for it.
func (b *broker) runNetwork(req request, cid string, work networkWork) (*networkFacts, code) {
	class, ok := lookupClass(classNetwork)
	if !ok || b.ensureWorkerDirs() != nil {
		return nil, codeInternal
	}
	b.pruneFiles()
	unit := workerUnit(class.name)
	if running, ok := b.unitRunning(unit); !ok {
		return nil, codeInternal
	} else if running {
		return nil, codeBusy
	}
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: cid, Network: &work}); {
	case errors.Is(err, errExists):
		return nil, codeBadRequest
	case err != nil:
		return nil, codeInternal
	}
	defer b.dropRun(cid)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		return nil, codeInternal
	}
	res, refusal := b.awaitWorker(request{Op: req.Op, CorrelationID: cid}, class, unit)
	if refusal == "" && res.Refusal != refusalNone {
		refusal = code(res.Refusal)
	}
	if refusal == "" && req.Op == opNetworkState && res.Network == nil {
		refusal = codeResultInvalid
	}
	return res.Network, refusal
}
