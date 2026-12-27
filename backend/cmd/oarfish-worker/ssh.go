package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// SSH access (ADR 0028 W7). Two classes:
//
//	ssh          reads the state, starts and stops the SSH server of the
//	             system, and writes the one file of Oarfish about password
//	             sign-in.
//	ssh-install  installs the one package openssh-server, after that file has
//	             been written.
//
// No request names a unit, a file, a package or a line of configuration.
const (
	classSSH        = "ssh"
	classSSHInstall = "ssh-install"

	opSSHState       = "ssh.state"
	opSSHInstall     = "ssh.install"
	opSSHEnable      = "ssh.enable"
	opSSHDisable     = "ssh.disable"
	opSSHPasswordSet = "ssh.password_set"

	sshPackage = "openssh-server"
	sshDropIn  = "/etc/ssh/sshd_config.d/00-oarfish.conf"
	busctlTool = "/usr/bin/busctl"

	sshPasswordOn  = "on"
	sshPasswordOff = "off"

	sshService = "ssh.service"
	sshSocket  = "ssh.socket"

	maxDropIn  = 4 << 10
	sshTimeout = 18 * time.Second // below what the broker waits

	refusalSSHNotInstalled = "ssh_not_installed"
	refusalSSHConfig       = "ssh_config_invalid"
	refusalSSHOverridden   = "ssh_config_overridden"
	refusalSSHNoKey        = "ssh_no_key"
	refusalSSHFailed       = "ssh_failed"
)

// sshUnits are the units that may carry SSH: Debian starts the service, Ubuntu
// may listen with the socket. sshd.service is an alias of the service.
var sshUnits = []string{sshSocket, sshService}

// sshRequest is the member ssh of a request. Login is the password sign-in
// wanted; Name and UID are the linked user, absent when there is none.
type sshRequest struct {
	Login string `json:"login,omitempty"`
	Name  string `json:"name,omitempty"`
	UID   int    `json:"uid,omitempty"`
}

// sshState is the member ssh of a result. Password is "on", "off" or "unknown"
// (no server, or a configuration the server does not read). Key: the linked
// user has at least one SSH key.
type sshState struct {
	Installed bool   `json:"installed"`
	Running   bool   `json:"running"`
	Boot      bool   `json:"boot"`
	Password  string `json:"password"`
	Key       bool   `json:"key"`
}

func isSSHOp(op string) bool { return strings.HasPrefix(op, "ssh.") }

func (q *sshRequest) valid(op string) bool {
	user := q.Name == "" && q.UID == 0 || systemNameForm.MatchString(q.Name) && q.UID >= firstUserID && q.UID <= lastUserID
	login := q.Login == sshPasswordOn || q.Login == sshPasswordOff
	switch op {
	case opSSHState, opSSHEnable, opSSHDisable:
		return user && q.Login == ""
	case opSSHPasswordSet:
		return user && login
	case opSSHInstall:
		return login && q.Name == "" && q.UID == 0
	}
	return false
}

func (h accountHost) installed() bool {
	fi, err := os.Lstat(h.path(sshdTool))
	return err == nil && fi.Mode().IsRegular()
}

// ok runs a program and reports whether it ended with 0.
func (h accountHost) ok(ctx context.Context, path string, args ...string) bool {
	_, exit, err := h.run(ctx, path, args)
	return err == nil && exit == 0
}

func (h accountHost) sshRunning(ctx context.Context) bool {
	return slices.ContainsFunc(sshUnits, func(u string) bool { return h.ok(ctx, systemctl, "is-active", "--quiet", u) })
}

// sshEnabled: one of the units starts with the hardware.
func (h accountHost) sshEnabled(ctx context.Context) bool {
	return slices.ContainsFunc(sshUnits, func(u string) bool {
		out, _, err := h.run(ctx, systemctl, []string{"is-enabled", u})
		return err == nil && strings.TrimSpace(string(out)) == "enabled"
	})
}

func (h accountHost) hasUnit(unit string) bool {
	for _, dir := range []string{"/usr/lib/systemd/system", "/lib/systemd/system"} {
		if _, err := os.Lstat(h.path(filepath.Join(dir, unit))); err == nil {
			return true
		}
	}
	return false
}

// switchAtBoot enables or disables a unit. The system's manager does it over
// the bus: "systemctl enable" would run the old start scripts of Debian too,
// which write where this class may not.
func (h accountHost) switchAtBoot(ctx context.Context, unit string, on bool) bool {
	args := []string{"--system", "call", "org.freedesktop.systemd1", "/org/freedesktop/systemd1", "org.freedesktop.systemd1.Manager"}
	if on {
		args = append(args, "EnableUnitFiles", "asbb", "1", unit, "false", "false")
	} else {
		args = append(args, "DisableUnitFiles", "asb", "1", unit, "false")
	}
	return h.ok(ctx, busctlTool, args...) && h.ok(ctx, systemctl, "daemon-reload")
}

// passwordLogin asks the server what it does for that user: "on", "off" or
// "unknown". Keyboard-interactive counts, because PAM asks for the password
// through it.
func (h accountHost) passwordLogin(ctx context.Context, name string) string {
	if !h.installed() {
		return "unknown"
	}
	if name == "" {
		name = "nobody"
	}
	s := h.sshFacts(ctx, name)
	switch {
	case s == nil:
		return "unknown"
	case s.Password:
		return sshPasswordOn
	}
	return sshPasswordOff
}

// linkedKey reports whether the linked user has a key, and whether the server
// reads that user's keys at all.
func (h accountHost) linkedKey(ctx context.Context, q sshRequest) bool {
	if q.Name == "" {
		return false
	}
	u, ok := h.candidate(q.Name)
	if !ok || u.UID != q.UID {
		return false
	}
	out := &accountResult{}
	var refusal string
	err := h.as(u.UID, u.gid, func() {
		refusal = h.keys(opAccountKeys, accountRequest{Name: q.Name, UID: q.UID}, u, out)
	})
	if err != nil || refusal != refusalNone || len(out.Keys) == 0 {
		return false
	}
	if !h.installed() {
		return true
	}
	s := h.sshFacts(ctx, u.Name)
	return s != nil && s.Standard
}

func (h accountHost) state(ctx context.Context, q sshRequest) sshState {
	s := sshState{Installed: h.installed(), Password: h.passwordLogin(ctx, q.Name), Key: h.linkedKey(ctx, q)}
	if s.Installed {
		s.Running, s.Boot = h.sshRunning(ctx), h.sshEnabled(ctx)
	}
	return s
}

// ssh carries the operations of the class ssh. The state is that after the
// operation, and there with refusal "none" only.
func (h accountHost) ssh(op string, q sshRequest) (string, *sshState) {
	ctx, cancel := context.WithTimeout(context.Background(), sshTimeout)
	defer cancel()
	var refusal string
	switch op {
	case opSSHState:
		refusal = refusalNone
	case opSSHEnable:
		refusal = h.enableSSH(ctx)
	case opSSHDisable:
		refusal = h.disableSSH(ctx)
	case opSSHPasswordSet:
		refusal = h.setPasswordLogin(ctx, q)
	default:
		refusal = refusalSSHFailed
	}
	if refusal != refusalNone {
		return refusal, nil
	}
	s := h.state(ctx, q)
	return refusalNone, &s
}

func (h accountHost) enableSSH(ctx context.Context) string {
	switch {
	case !h.installed():
		return refusalSSHNotInstalled
	case h.sshRunning(ctx) && h.sshEnabled(ctx):
		return refusalAlreadyInState
	case !h.ok(ctx, sshdTool, "-t"):
		return refusalSSHConfig
	case !h.switchAtBoot(ctx, sshService, true):
		return refusalSSHFailed
	}
	if !h.sshRunning(ctx) && !h.ok(ctx, systemctl, "start", sshService) {
		return refusalSSHFailed
	}
	if !h.sshRunning(ctx) || !h.sshEnabled(ctx) {
		return refusalSSHFailed
	}
	return refusalNone
}

// disableSSH stops the server and keeps it from starting. Sessions that are
// open stay: the units of the system end the listener only.
func (h accountHost) disableSSH(ctx context.Context) string {
	if !h.installed() {
		return refusalSSHNotInstalled
	}
	if !h.sshRunning(ctx) && !h.sshEnabled(ctx) {
		return refusalAlreadyInState
	}
	ok := true
	for _, u := range sshUnits {
		if !h.hasUnit(u) {
			continue
		}
		ok = h.ok(ctx, systemctl, "stop", u) && h.switchAtBoot(ctx, u, false) && ok
	}
	if !ok || h.sshRunning(ctx) || h.sshEnabled(ctx) {
		return refusalSSHFailed
	}
	return refusalNone
}

// dropInText is the whole content of the file of Oarfish.
func dropInText(login string) []byte {
	v := "no"
	if login == sshPasswordOn {
		v = "yes"
	}
	return []byte("# Written by Oarfish. Changes here are overwritten.\nPasswordAuthentication " + v + "\nKbdInteractiveAuthentication " + v + "\n")
}

// writeDropIn puts data in place of the file of Oarfish in one step.
func (h accountHost) writeDropIn(data []byte) bool {
	final := h.path(sshDropIn)
	tmp := final + ".tmp" // sshd reads *.conf only
	os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false
	}
	defer os.Remove(tmp)
	_, werr := f.Write(data)
	merr := f.Chmod(0o644)
	serr := f.Sync()
	cerr := f.Close()
	return werr == nil && merr == nil && serr == nil && cerr == nil && os.Rename(tmp, final) == nil
}

func (h accountHost) reloadSSH(ctx context.Context) bool {
	// Listening by the socket, the server reads the file with every connection.
	if !h.ok(ctx, systemctl, "is-active", "--quiet", sshService) {
		return true
	}
	return h.ok(ctx, systemctl, "reload", sshService)
}

// setPasswordLogin writes the file, has the server test it, reloads and asks
// for the effective value. On any difference the old file comes back.
func (h accountHost) setPasswordLogin(ctx context.Context, q sshRequest) string {
	if !h.installed() {
		return refusalSSHNotInstalled
	}
	if q.Login == sshPasswordOff && !h.linkedKey(ctx, q) {
		return refusalSSHNoKey
	}
	old, had := readSmall(h.path(sshDropIn), maxDropIn)
	if !had {
		if _, err := os.Lstat(h.path(sshDropIn)); err == nil {
			return refusalSSHConfig // something else sits there
		}
	}
	restore := func() {
		if had {
			h.writeDropIn(old)
		} else {
			os.Remove(h.path(sshDropIn))
		}
		h.reloadSSH(ctx)
	}
	if !h.writeDropIn(dropInText(q.Login)) {
		return refusalSSHFailed
	}
	switch {
	case !h.ok(ctx, sshdTool, "-t"):
		restore()
		return refusalSSHConfig
	case !h.reloadSSH(ctx):
		restore()
		return refusalSSHFailed
	case h.passwordLogin(ctx, q.Name) != q.Login:
		restore()
		return refusalSSHOverridden
	}
	return refusalNone
}

// installSSH installs the SSH server. The file of Oarfish is written before,
// so that the server the package starts never allows more than was chosen.
func (h packageHost) installSSH(ctx context.Context, login string) (refusal string) {
	sys := accountHost{root: h.root, run: h.run}
	if sys.installed() {
		return refusalAlreadyInState
	}
	release, ok := h.lockUpdate()
	if !ok {
		return refusalOSBusy
	}
	defer release()
	if os.MkdirAll(filepath.Dir(h.path(sshDropIn)), 0o755) != nil || !sys.writeDropIn(dropInText(login)) {
		return refusalSSHFailed
	}
	if refusal = h.installPackage(ctx, sshPackage, sshdTool, "openssh-client", "openssh-sftp-server"); refusal != refusalNone {
		if !sys.installed() {
			os.Remove(h.path(sshDropIn))
		}
		return refusal
	}
	if !sys.switchAtBoot(ctx, sshService, true) || !sys.ok(ctx, systemctl, "start", sshService) || !sys.sshRunning(ctx) {
		return refusalPartial
	}
	if sys.passwordLogin(ctx, "") != login {
		sys.disableSSH(ctx)
		return refusalSSHOverridden
	}
	return refusalNone
}
