package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sshStore struct {
	*rig
	refusal string
	silent  bool
	works   []workerRequest
}

// sshRig is a broker with a fake worker of SSH access.
func sshRig(t *testing.T) *sshStore {
	t.Helper()
	s := &sshStore{rig: newRig(t)}
	s.onRun = func(r *rig) {
		paths, _ := filepath.Glob(filepath.Join(s.requestsDir(), "*.json"))
		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), testPassword) {
				t.Error("the request of the worker carries the password")
			}
			var q workerRequest
			if err := json.Unmarshal(data, &q); err != nil || q.SSH == nil {
				t.Fatal(err, string(data))
			}
			if _, err := os.Stat(filepath.Join(s.resultsDir(), q.CorrelationID+".json")); err == nil {
				continue // the installation's own result
			}
			s.works = append(s.works, q)
			if s.silent {
				return
			}
			res := map[string]any{"v": 1, "correlation_id": q.CorrelationID, "op": q.Op, "class": q.Class, "code": "success",
				"catalogue_version": catalogueVersion, "worker_version": "worker-34", "refusal": "none"}
			if s.refusal != "" {
				res["refusal"] = s.refusal
			} else if q.Op != opSSHInstall {
				res["ssh"] = sshFacts{Installed: true, Running: true, Boot: true, Password: "off", Key: true}
			}
			line, _ := json.Marshal(res)
			s.putResult(t, q.CorrelationID, string(line)+"\n")
		}
	}
	return s
}

func sshLine(op string, members ...string) string {
	m := map[string]any{"v": 1, "op": op, "correlation_id": testCID, "grant": testGrant}
	for i := 0; i+1 < len(members); i += 2 {
		m[members[i]] = members[i+1]
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// ADR 0028 W7: what opens a door asks for the password again.
func TestSSHAsksForThePassword(t *testing.T) {
	for _, line := range []string{
		sshLine(opSSHEnable, "password", ""),
		sshLine(opSSHPasswordSet, "ssh_password", "on", "password", ""),
		sshLine(opSSHInstall, "ssh_password", "off", "password", ""),
	} {
		s := sshRig(t)
		a := s.ask(t, line)
		if a.Code == codeSuccess || a.Code == codeAccepted || len(s.works) != 0 {
			t.Errorf("%s: %s", line, a.Code)
		}
	}
	s := sshRig(t)
	if a := s.ask(t, sshLine(opSSHPasswordSet, "ssh_password", "off", "password", "")); a.Code != codeSuccess {
		t.Fatalf("passwords off: %s", a.Code)
	}
	if w := s.works[0]; w.SSH.Login != "off" || w.Class != classSSH {
		t.Errorf("work %+v", w.SSH)
	}
}

func TestSSHStateAndRefusals(t *testing.T) {
	s := sshRig(t)
	a := s.ask(t, sshLine(opSSHState))
	if a.Code != codeSuccess || a.SSH == nil || !a.SSH.Running || a.SSH.Installing {
		t.Fatalf("%+v", a)
	}
	s = sshRig(t)
	s.refusal = string(codeSSHNoKey)
	if a := s.ask(t, sshLine(opSSHDisable)); a.Code != codeSSHNoKey {
		t.Errorf("%s", a.Code)
	}
	s = sshRig(t)
	s.refusal = "something_else"
	if a := s.ask(t, sshLine(opSSHDisable)); a.Code != codeResultInvalid {
		t.Errorf("an unknown refusal: %s", a.Code)
	}
}

// The installation is started and not waited for; its end is told once.
func TestSSHInstallIsToldLater(t *testing.T) {
	s := sshRig(t)
	if a := s.ask(t, adminLine(opAdminEnroll, "password", testPassword)); a.Code != codeSuccess {
		t.Fatalf("enroll: %s", a.Code)
	}
	s.silent = true
	if a := s.ask(t, sshLine(opSSHInstall, "ssh_password", "off", "password", testPassword)); a.Code != codeAccepted {
		t.Fatalf("install: %s", a.Code)
	}
	unit := workerUnit(classSSHInstall)
	s.setActive(unit, true)
	if a := s.ask(t, sshLine(opSSHState)); a.SSH == nil || !a.SSH.Installing {
		t.Fatalf("while it runs: %+v", a)
	}
	if a := s.ask(t, sshLine(opSSHDisable)); a.Code != codeBusy {
		t.Errorf("a change while it runs: %s", a.Code)
	}
	if !s.packageRunning() {
		t.Error("a package operation may start beside it")
	}
	s.setActive(unit, false)
	s.silent = false
	s.putResult(t, testCID, `{"v":1,"correlation_id":"`+testCID+`","op":"ssh.install","class":"ssh-install","code":"success","catalogue_version":36,"worker_version":"worker-34","refusal":"source_unreachable"}`+"\n")
	a := s.ask(t, strings.Replace(sshLine(opSSHState), testCID, "fedcba9876543210", 1))
	if a.Code != codeSuccess || a.SSH.Failed != codeSourceUnreachable {
		t.Fatalf("the end: %s %+v", a.Code, a.SSH)
	}
	if s.installRun() != "" || s.packageRunning() {
		t.Error("the run is kept")
	}
}
