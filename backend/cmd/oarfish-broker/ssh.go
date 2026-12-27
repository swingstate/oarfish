package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// SSH access at the root side (ADR 0028 W7). The broker checks the grant and,
// where a door opens, the password again, names the linked user to the worker,
// and starts it. It runs no program of its own for SSH.
//
// The installation takes longer than a request may wait: the broker answers
// "accepted", keeps the id of the run in ssh.json, and ssh.state says whether
// it still runs and how it ended.
const (
	classSSH        = "ssh"
	classSSHInstall = "ssh-install"

	opSSHState       = "ssh.state"
	opSSHInstall     = "ssh.install"
	opSSHEnable      = "ssh.enable"
	opSSHDisable     = "ssh.disable"
	opSSHPasswordSet = "ssh.password_set"

	sshFile = "ssh.json"
)

var sshRate = map[string]int{opSSHState: 120, opSSHInstall: 3, opSSHEnable: 6, opSSHDisable: 6, opSSHPasswordSet: 6}

func isSSHOp(op string) bool { _, ok := sshRate[op]; return ok }

var sshRefusals = []code{codeAlreadyInState, codeSSHNotInstalled, codeSSHConfig, codeSSHOverridden, codeSSHNoKey, codeSSHFailed}

// sshInstallRefusals is what an installation may end with.
var sshInstallRefusals = []code{codeAlreadyInState, codeOSBusy, codeSSHOverridden, codeSSHFailed, codeHostUnknown, codeSourceUnreachable,
	codeNotEnoughSpace, codePackageInstallFailed, codePartial}

// sshWork is the member ssh of the worker's request.
type sshWork struct {
	Login string `json:"login,omitempty"`
	Name  string `json:"name,omitempty"`
	UID   int    `json:"uid,omitempty"`
}

// sshFacts is the member ssh of a result.
type sshFacts struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Boot      bool   `json:"boot"`
	Password  string `json:"password"`
	Key       bool   `json:"key"`
}

// sshAnswer is the member ssh of an answer. Installing: an installation runs.
// Failed: how the last one ended, told once.
type sshAnswer struct {
	sshFacts
	Installing bool `json:"installing"`
	Failed     code `json:"failed,omitempty"`
}

// sshRun is ssh.json.
type sshRun struct {
	CID string `json:"cid"`
}

func decodeSSHFacts(raw []byte) (*sshFacts, error) {
	var f sshFacts
	if !decodeInto(raw, &f) || f.Password != "on" && f.Password != "off" && f.Password != "unknown" {
		return nil, errResult
	}
	return &f, nil
}

// installRun answers the id of an installation whose end was not told yet.
func (b *broker) installRun() string {
	data, err := readSmallFile(filepath.Join(b.o.stateDir, sshFile), 1<<10)
	var r sshRun
	if err != nil || !decodeInto(data, &r) || len(r.CID) != cidLength || !isLowerHex(r.CID) {
		return ""
	}
	return r.CID
}

// sshOp runs an operation on SSH access.
func (b *broker) sshOp(c Caller, req request) answer {
	if ok, refusal := b.policy.Allow(c, Operation(req.Op), ""); !ok {
		return answer{Code: refusal}
	}
	target := "worker/" + classSSH
	counted := func(a answer) answer {
		b.recordFailed(req, b.rec.reject(req.Op, target, "-", a.Code))
		return a
	}
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	if code := b.requireGrant(req); code != "" {
		return refuse(code)
	}
	if ok, wait := b.takeNamedSlot(req.Op, sshRate[req.Op]); !ok {
		return counted(answer{Code: codeRateLimited, RetryAfterS: wait})
	}
	// One operation on SSH at a time, the installation included.
	if !b.takeClass(classSSH) {
		return refuse(codeBusy)
	}
	defer b.releaseClass(classSSH)
	installing, ok := b.unitRunning(workerUnit(classSSHInstall))
	if !ok {
		return refuse(codeInternal)
	}
	if installing {
		if req.Op != opSSHState {
			return refuse(codeBusy)
		}
		return counted(answer{Code: codeSuccess, SSH: &sshAnswer{sshFacts: sshFacts{Password: "unknown"}, Installing: true}})
	}
	// Switching on, installing and allowing passwords open a door.
	if req.Op == opSSHInstall || req.Op == opSSHEnable || req.Op == opSSHPasswordSet && req.SSHPassword == "on" {
		if req.Password == "" {
			return refuse(codePasswordRequired)
		}
		if a, ok := b.checkAgain(req.Password); !ok {
			b.recordWorker(req, target, a.Code)
			return a
		}
	}
	work := sshWork{Login: req.SSHPassword}
	if req.Op == opSSHInstall {
		return b.startSSHInstall(req, work)
	}
	link, err := b.readLink()
	if err != nil {
		return refuse(codeInternal)
	}
	work.Name, work.UID = link.Name, link.UID
	res, refusal := b.runSSH(req, work)
	if refusal != "" {
		return refuse(refusal)
	}
	out := &sshAnswer{sshFacts: *res}
	if req.Op == opSSHState {
		out.Failed = b.endedInstall(req)
		return counted(answer{Code: codeSuccess, SSH: out})
	}
	b.recordWorker(req, target, codeSuccess)
	return answer{Code: codeSuccess, SSH: out}
}

// endedInstall reads how the last installation ended, keeps it in the record
// and forgets it. "" is well, or there was none.
func (b *broker) endedInstall(req request) code {
	cid := b.installRun()
	if cid == "" {
		return ""
	}
	end := codeEndedWithoutResult
	if data, found, err := b.readResult(cid); found {
		end = codeResultInvalid
		if err == nil {
			if res, err := decodeResult(data, cid, opSSHInstall, classSSHInstall); err == nil {
				switch {
				case res.Code != resultSuccess:
					end = codeJobFailed
				case res.Refusal == refusalNone:
					end = codeSuccess
				default:
					end = code(res.Refusal)
				}
			}
		}
	}
	b.recordWorker(request{Op: opSSHInstall, CorrelationID: cid}, "worker/"+classSSHInstall, end)
	b.recordFailed(req, removeFile(b.o.stateDir, sshFile))
	b.dropRun(cid)
	if end == codeSuccess {
		return ""
	}
	return end
}

// startSSHInstall starts the installation and does not wait for it.
func (b *broker) startSSHInstall(req request, work sshWork) answer {
	target := "worker/" + classSSHInstall
	refuse := func(code code) answer {
		b.recordWorker(req, target, code)
		return answer{Code: code}
	}
	class, ok := lookupClass(classSSHInstall)
	if !ok || b.ensureWorkerDirs() != nil {
		return refuse(codeInternal)
	}
	if b.packageRunning() {
		return refuse(codeOSBusy)
	}
	b.endedInstall(req)
	b.pruneFiles()
	data, err := json.Marshal(sshRun{CID: req.CorrelationID})
	if err != nil {
		return refuse(codeInternal)
	}
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, SSH: &work}); {
	case errors.Is(err, errExists):
		return refuse(codeBadRequest)
	case err != nil:
		return refuse(codeInternal)
	}
	if writeAtomic(b.o.stateDir, sshFile, append(data, '\n'), true) != nil {
		b.dropRun(req.CorrelationID)
		return refuse(codeInternal)
	}
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		b.dropRun(req.CorrelationID)
		if err := removeFile(b.o.stateDir, sshFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			b.recordFailed(req, err)
		}
		return refuse(codeInternal)
	}
	b.recordWorkerStart(req, target)
	return answer{Code: codeAccepted}
}

// runSSH starts the worker of the operation and waits for it.
func (b *broker) runSSH(req request, work sshWork) (*sshFacts, code) {
	class, ok := lookupClass(classSSH)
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
	switch err := b.writeRequest(workerRequest{Op: req.Op, Class: class.name, CorrelationID: req.CorrelationID, SSH: &work}); {
	case errors.Is(err, errExists):
		return nil, codeBadRequest
	case err != nil:
		return nil, codeInternal
	}
	defer b.dropRun(req.CorrelationID)
	r, err := b.systemdRun(class)
	if err != nil || r.TimedOut || r.Exit != 0 {
		return nil, codeInternal
	}
	res, refusal := b.awaitWorker(req, class, unit)
	if refusal == "" && res.Refusal != refusalNone {
		refusal = code(res.Refusal)
	}
	if refusal == "" && res.SSH == nil {
		refusal = codeResultInvalid
	}
	return res.SSH, refusal
}
