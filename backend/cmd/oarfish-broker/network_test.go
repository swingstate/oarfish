package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type netStore struct {
	*rig
	refusal string
	silent  bool
	clock   time.Duration
	works   []workerRequest
}

// netRig is a broker with a fake worker of the network settings.
func netRig(t *testing.T) *netStore {
	t.Helper()
	s := &netStore{rig: newRig(t), clock: time.Hour}
	s.stopOK = true
	s.admin.boot = func() (time.Duration, error) { return s.clock, nil }
	seen := map[string]bool{}
	s.onRun = func(r *rig) {
		paths, _ := filepath.Glob(filepath.Join(s.requestsDir(), "*.json"))
		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			var q workerRequest
			if err := json.Unmarshal(data, &q); err != nil || q.Network == nil {
				t.Fatal(err, string(data))
			}
			// The request of the timer's worker stays; no worker runs for it.
			if q.Class != classNetwork || seen[q.CorrelationID+q.Op] {
				continue
			}
			seen[q.CorrelationID+q.Op] = true
			s.works = append(s.works, q)
			if s.silent {
				return
			}
			res := map[string]any{"v": 1, "correlation_id": q.CorrelationID, "op": q.Op, "class": q.Class, "code": "success",
				"catalogue_version": catalogueVersion, "worker_version": "worker-34", "refusal": "none"}
			if s.refusal != "" {
				res["refusal"] = s.refusal
			} else if q.Op == opNetworkState {
				res["network"] = networkFacts{Backend: "networkd", Wifi: []savedWifi{}, Links: []networkLink{{Name: "eth0", DNS: []string{"192.0.2.1"}}}}
			}
			line, _ := json.Marshal(res)
			s.putResult(t, q.CorrelationID, string(line)+"\n")
		}
	}
	return s
}

func netLine(op string, members ...any) string {
	m := map[string]any{"v": 1, "op": op, "correlation_id": newCID()}
	if op != opNetworkState {
		m["grant"] = testGrant
	}
	for i := 0; i+1 < len(members); i += 2 {
		m[members[i].(string)] = members[i+1]
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func (s *netStore) set(t *testing.T) answer {
	t.Helper()
	return s.ask(t, netLine(opNetworkDNSSet, "interface", "eth0", "servers", []string{"9.9.9.9"}))
}

// ADR 0028 W3: the timer is set before the change is applied.
func TestNetworkChangeArmsTheTimerFirst(t *testing.T) {
	s := netRig(t)
	if a := s.set(t); a.Code != codeSuccess {
		t.Fatalf("set: %s", a.Code)
	}
	var runs []string
	for _, argv := range s.runs {
		line := strings.Join(argv, " ")
		if strings.Contains(line, "oarfish-op-network") && strings.Contains(line, "--unit=") {
			runs = append(runs, line)
		}
	}
	if len(runs) != 2 || !strings.Contains(runs[0], "--on-active=180") || !strings.HasSuffix(runs[0], classNetworkRevert) || strings.Contains(runs[1], "--on-active") {
		t.Fatalf("%q", runs)
	}
	s.clock += 30 * time.Second
	a := s.ask(t, netLine(opNetworkState))
	if a.Code != codeSuccess || a.Network == nil || a.Network.Pending == nil || a.Network.Pending.RemainingSeconds != 150 || len(a.Network.Links) != 1 {
		t.Fatalf("%+v %+v", a, a.Network)
	}
	if a := s.set(t); a.Code != codeNetworkPending {
		t.Errorf("a second change: %s", a.Code)
	}
}

func TestNetworkConfirmAndRevert(t *testing.T) {
	for _, op := range []string{opNetworkConfirm, opNetworkRevert} {
		s := netRig(t)
		if a := s.set(t); a.Code != codeSuccess {
			t.Fatalf("set: %s", a.Code)
		}
		if a := s.ask(t, netLine(op)); a.Code != codeSuccess {
			t.Fatalf("%s: %s", op, a.Code)
		}
		last := s.works[len(s.works)-1]
		if last.Op != op || last.Network.Interface != "eth0" || !slices.Equal(last.Network.Servers, []string{"9.9.9.9"}) {
			t.Errorf("%s: %+v", op, last)
		}
		if left, _ := filepath.Glob(filepath.Join(s.requestsDir(), "*.json")); len(left) != 0 || s.readChange() != nil {
			t.Errorf("%s: left %v", op, left)
		}
		if a := s.ask(t, netLine(op)); a.Code != codeAlreadyInState {
			t.Errorf("%s again: %s", op, a.Code)
		}
	}
}

func TestNetworkChangeExpires(t *testing.T) {
	// The time is over, or the hardware was restarted (the clock starts anew).
	for _, clock := range []time.Duration{time.Hour + networkWindow + networkGrace, time.Minute} {
		s := netRig(t)
		if a := s.set(t); a.Code != codeSuccess {
			t.Fatalf("set: %s", a.Code)
		}
		s.clock = clock
		a := s.ask(t, netLine(opNetworkState))
		if a.Network == nil || !a.Network.Expired || a.Network.Pending != nil {
			t.Fatalf("%+v %+v", a, a.Network)
		}
		if a := s.ask(t, netLine(opNetworkState)); a.Network.Expired {
			t.Error("told twice")
		}
	}
}

func TestNetworkRefusalsLeaveNothingBehind(t *testing.T) {
	s := netRig(t)
	s.refusal = string(codeNetworkAddress)
	if a := s.set(t); a.Code != codeNetworkAddress {
		t.Fatalf("%s", a.Code)
	}
	if s.readChange() != nil {
		t.Error("a change waits")
	}
	// Without a result nobody knows: the timer stays.
	s = netRig(t)
	s.silent = true
	if a := s.set(t); a.Code == codeSuccess {
		t.Fatal(a.Code)
	}
	if s.readChange() == nil {
		t.Error("the change was forgotten")
	}
}

func TestNetworkRequests(t *testing.T) {
	for _, servers := range [][]string{{"127.0.0.1"}, {"0.0.0.0"}, {"224.0.0.1"}, {"example.org"}, {"9.9.9.9", "9.9.9.9"}, {"1.1.1.1", "8.8.8.8", "9.9.9.9", "9.9.9.10"}} {
		s := netRig(t)
		if a := s.ask(t, netLine(opNetworkDNSSet, "interface", "eth0", "servers", servers)); a.Code != codeBadRequest || len(s.works) != 0 {
			t.Errorf("%v: %s", servers, a.Code)
		}
	}
	s := netRig(t)
	if a := s.ask(t, netLine(opNetworkDNSSet, "interface", "-x", "servers", []string{})); a.Code != codeBadRequest {
		t.Errorf("%s", a.Code)
	}
}

// Just after the time the worker of the timer may still be on the way: the
// request stays and nothing is said to be taken back.
func TestNetworkKeepsTheWayBack(t *testing.T) {
	s := netRig(t)
	if a := s.set(t); a.Code != codeSuccess {
		t.Fatalf("set: %s", a.Code)
	}
	cid := s.readChange().CID
	kept := func() bool {
		_, err := os.Stat(filepath.Join(s.requestsDir(), cid+".json"))
		return err == nil
	}
	s.clock += networkWindow
	a := s.ask(t, netLine(opNetworkState))
	if a.Network == nil || a.Network.Expired || a.Network.Pending == nil || a.Network.Pending.RemainingSeconds != 0 || !kept() {
		t.Fatalf("%+v %+v", a, a.Network)
	}
	if a := s.ask(t, netLine(opNetworkConfirm)); a.Code != codeNetworkExpired || !kept() {
		t.Errorf("confirm: %s", a.Code)
	}
	// Many other runs do not push the request out.
	for i := range retainCount + 8 {
		writeFile(t, filepath.Join(s.requestsDir(), fmt.Sprintf("%0*x.json", cidLength, i+1)), "{}", 0o600)
	}
	s.pruneFiles()
	if !kept() {
		t.Fatal("pruned")
	}
	for i := range retainCount + 8 {
		os.Remove(filepath.Join(s.requestsDir(), fmt.Sprintf("%0*x.json", cidLength, i+1)))
	}
	// The way back fails: the change keeps waiting.
	s.clock += networkGrace
	s.refusal = string(codeNetworkFailed)
	s.ask(t, netLine(opNetworkState))
	if s.readChange() == nil || !kept() {
		t.Fatal("forgotten although not taken back")
	}
}

// A change that was refused after it was applied, and could not be taken back,
// keeps its timer.
func TestNetworkFailedRefusalKeepsTheTimer(t *testing.T) {
	s := netRig(t)
	s.refusal = string(codeNetworkFailed)
	if a := s.set(t); a.Code != codeNetworkFailed {
		t.Fatalf("%s", a.Code)
	}
	if s.readChange() == nil {
		t.Error("forgotten")
	}
}

func TestNetworkFurtherRequests(t *testing.T) {
	grant := func(op string, m ...any) (*netStore, answer) {
		s := netRig(t)
		return s, s.ask(t, netLine(op, m...))
	}
	s, a := grant(opNetworkIPv4Set, "interface", "eth0", "address", "192.168.0.50/24", "router", "192.168.0.1", "servers", []string{"9.9.9.9"})
	if a.Code != codeSuccess || s.readChange() == nil || s.readChange().Kind != kindIPv4 || s.works[0].Network.Address != "192.168.0.50/24" {
		t.Fatalf("ipv4: %s %+v", a.Code, s.readChange())
	}
	if _, a := grant(opNetworkIPv4Set, "interface", "eth0", "address", "8.8.8.8/24", "router", "8.8.8.1", "servers", []string{"9.9.9.9"}); a.Code != codeBadRequest {
		t.Errorf("a public address: %s", a.Code)
	}
	if _, a := grant(opNetworkIPv4Set, "interface", "eth0", "address", "192.168.0.50/24", "router", "192.168.0.1", "servers", []string{}); a.Code != codeBadRequest {
		t.Errorf("no servers: %s", a.Code)
	}
	s, a = grant(opNetworkWifiAdd, "wifi_name", "Test", "wifi_password", "fake-password")
	if a.Code != codeSuccess || s.works[0].Network.Password != "fake-password" || !wifiIDForm.MatchString(s.works[0].Network.ID) {
		t.Fatalf("wifi: %s", a.Code)
	}
	if left, _ := filepath.Glob(filepath.Join(s.requestsDir(), "*.json")); len(left) != 0 {
		t.Error("the request with the password is left")
	}

	s = netRig(t)
	on := netLine(opNetworkCable, "network_state", "on")
	if a := s.ask(t, on); a.Code != codeSuccess || s.cableOnly() || !s.works[0].Network.On {
		t.Fatalf("cable on trial: %s", a.Code)
	}
	if a := s.ask(t, netLine(opNetworkConfirm)); a.Code != codeSuccess || !s.cableOnly() {
		t.Fatalf("cable confirm: %s", a.Code)
	}
	if last := strings.Join(s.runs[len(s.runs)-1], " "); !strings.Contains(last, "--on-unit-active=15") {
		t.Errorf("no repeated timer: %s", last)
	}
	if a := s.ask(t, netLine(opNetworkCable, "network_state", "off")); a.Code != codeSuccess || s.cableOnly() {
		t.Fatalf("cable off: %s", a.Code)
	}
}

// The lines the service sends for what is empty on purpose.
func TestNetworkEmptyMembers(t *testing.T) {
	for _, line := range []string{
		netLine(opNetworkIPv4Set, "interface", "wlan0", "address", "", "router", "", "servers", []string{}),
		netLine(opNetworkDNSSet, "interface", "wlan0", "servers", []string{}),
	} {
		s := netRig(t)
		if a := s.ask(t, line); a.Code != codeSuccess {
			t.Errorf("%s: %s", line, a.Code)
		}
	}
}
