package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

// sshRig is a system with an SSH server: systemd's two units and a server that
// reads the file of Oarfish.
type sshRig struct {
	*accountTree
	active, enabled map[string]bool
	calls           []string
	broken          bool // sshd -t fails
	overridden      bool // something else wins over the file of Oarfish
}

func newSSHRig(t *testing.T) *sshRig {
	t.Helper()
	r := &sshRig{accountTree: accountRig(t), active: map[string]bool{}, enabled: map[string]bool{}}
	r.put("/usr/lib/systemd/system/"+sshService, "")
	r.put("/usr/lib/systemd/system/"+sshSocket, "")
	r.put("/etc/ssh/sshd_config.d/50-cloud-init.conf", "PasswordAuthentication yes\n")
	r.run = func(_ context.Context, path string, args []string) ([]byte, int, error) {
		r.calls = append(r.calls, path+" "+strings.Join(args, " "))
		end := func(ok bool) ([]byte, int, error) {
			if ok {
				return nil, 0, nil
			}
			return nil, 1, nil
		}
		unit := args[len(args)-1]
		switch {
		case path == sshdTool && args[0] == "-t":
			return end(!r.broken)
		case path == sshdTool:
			pass := "yes"
			if data, err := os.ReadFile(r.path(sshDropIn)); err == nil && !r.overridden && strings.Contains(string(data), "PasswordAuthentication no") {
				pass = "no"
			}
			return []byte("pubkeyauthentication yes\nauthorizedkeysfile .ssh/authorized_keys\npasswordauthentication " + pass +
				"\nkbdinteractiveauthentication " + pass + "\n"), 0, nil
		case path == systemctl && args[0] == "is-active":
			return end(r.active[unit])
		case path == systemctl && args[0] == "is-enabled":
			if r.enabled[unit] {
				return []byte("enabled\n"), 0, nil
			}
			return []byte("disabled\n"), 1, nil
		case path == systemctl && args[0] == "start":
			r.active[unit] = true
		case path == systemctl && args[0] == "stop":
			r.active[unit] = false
		case path == busctlTool:
			for _, u := range sshUnits {
				if slices.Contains(args, u) {
					r.enabled[u] = slices.Contains(args, "EnableUnitFiles")
				}
			}
		}
		return nil, 0, nil
	}
	return r
}

var linkedAnna = sshRequest{Name: "anna", UID: 1000}

func (r *sshRig) addKey(t *testing.T) {
	t.Helper()
	r.put("/home/anna/.ssh/authorized_keys", keyVectors(t).Keys[0].Key+"\n")
}

// ORB-NET-010: on and off, both units, and the state after it.
func TestSSHOnAndOff(t *testing.T) {
	r := newSSHRig(t)
	refusal, s := r.ssh(opSSHEnable, linkedAnna)
	if refusal != refusalNone || !s.Installed || !s.Running || !s.Boot || !r.enabled[sshService] {
		t.Fatalf("enable: %s %+v", refusal, s)
	}
	if got, _ := r.ssh(opSSHEnable, linkedAnna); got != refusalAlreadyInState {
		t.Errorf("enable twice: %s", got)
	}
	// Ubuntu may listen with the socket: both units go.
	r.active[sshSocket], r.enabled[sshSocket] = true, true
	refusal, s = r.ssh(opSSHDisable, linkedAnna)
	if refusal != refusalNone || s.Running || s.Boot || r.active[sshSocket] || r.enabled[sshSocket] {
		t.Fatalf("disable: %s %+v", refusal, s)
	}
	r.broken = true
	if got, _ := r.ssh(opSSHEnable, linkedAnna); got != refusalSSHConfig {
		t.Errorf("enable with a broken configuration: %s", got)
	}
	os.Remove(r.path(sshdTool))
	if got, _ := r.ssh(opSSHEnable, linkedAnna); got != refusalSSHNotInstalled {
		t.Errorf("enable without a server: %s", got)
	}
}

// ORB-NET-011: passwords go off only with a key, and a change that does not
// hold is taken back.
func TestSSHPasswordLogin(t *testing.T) {
	r := newSSHRig(t)
	off, on := linkedAnna, linkedAnna
	off.Login, on.Login = sshPasswordOff, sshPasswordOn
	if got, _ := r.ssh(opSSHPasswordSet, off); got != refusalSSHNoKey {
		t.Fatalf("off without a key: %s", got)
	}
	if got, _ := r.ssh(opSSHPasswordSet, sshRequest{Login: sshPasswordOff}); got != refusalSSHNoKey {
		t.Fatalf("off without a user: %s", got)
	}
	r.addKey(t)
	refusal, s := r.ssh(opSSHPasswordSet, off)
	if refusal != refusalNone || s.Password != sshPasswordOff || !s.Key {
		t.Fatalf("off: %s %+v", refusal, s)
	}
	data, _ := os.ReadFile(r.path(sshDropIn))
	if string(data) != string(dropInText(sshPasswordOff)) {
		t.Errorf("file %q", data)
	}
	if fi, _ := os.Stat(r.path(sshDropIn)); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", fi.Mode())
	}
	r.broken = true
	if got, _ := r.ssh(opSSHPasswordSet, on); got != refusalSSHConfig {
		t.Errorf("broken: %s", got)
	}
	if after, _ := os.ReadFile(r.path(sshDropIn)); string(after) != string(data) {
		t.Errorf("the old file did not come back: %q", after)
	}
	r.broken, r.overridden = false, true
	os.Remove(r.path(sshDropIn))
	if got, _ := r.ssh(opSSHPasswordSet, off); got != refusalSSHOverridden {
		t.Errorf("overridden: %s", got)
	}
	if _, err := os.Stat(r.path(sshDropIn)); err == nil {
		t.Error("a file that does nothing stayed")
	}
}

func TestSSHRequestForms(t *testing.T) {
	for _, c := range []struct {
		op   string
		q    sshRequest
		good bool
	}{
		{opSSHState, sshRequest{}, true},
		{opSSHState, linkedAnna, true},
		{opSSHState, sshRequest{Name: "anna"}, false},
		{opSSHEnable, sshRequest{Login: sshPasswordOn}, false},
		{opSSHPasswordSet, sshRequest{Login: "maybe"}, false},
		{opSSHPasswordSet, sshRequest{Login: sshPasswordOff}, true},
		{opSSHInstall, sshRequest{Login: sshPasswordOff}, true},
		{opSSHInstall, sshRequest{}, false},
		{opSSHInstall, sshRequest{Login: sshPasswordOn, Name: "anna", UID: 1000}, false},
		{"ssh.remove", sshRequest{}, false},
	} {
		if c.q.valid(c.op) != c.good {
			t.Errorf("%s %+v", c.op, c.q)
		}
	}
}

// ORB-NET-010: the file is there before the package, and passwords that were
// not chosen are never allowed.
func TestSSHInstallWritesTheFileFirst(t *testing.T) {
	r := newSSHRig(t)
	os.Remove(r.path(sshdTool))
	sys, before := r.run, ""
	h := packageHost{root: r.root, stateDir: t.TempDir(), updateDir: t.TempDir(), free: func(string) (uint64, bool) { return 1 << 30, true },
		run: func(ctx context.Context, path string, args []string) ([]byte, int, error) {
			switch {
			case path == aptGet && slices.Contains(args, "-s"):
				return []byte("Inst openssh-client [1:10.0-1] (1:10.0-2 Debian [arm64])\nInst openssh-server (1:10.0-2 Debian [arm64])\n"), 0, nil
			case path == aptGet && slices.Contains(args, "-y") && slices.Contains(args, "--no-remove"):
				data, _ := os.ReadFile(r.path(sshDropIn))
				before = string(data)
				r.put(sshdTool, "")
				return nil, 0, nil
			case path == aptGet || path == dpkgTool:
				return nil, 0, nil
			}
			return sys(ctx, path, args)
		}}
	if got := h.installSSH(context.Background(), sshPasswordOff); got != refusalNone {
		t.Fatalf("install: %s", got)
	}
	if before != string(dropInText(sshPasswordOff)) || !r.enabled[sshService] || !r.active[sshService] {
		t.Errorf("file before the package %q, enabled %v", before, r.enabled)
	}
	if got := h.installSSH(context.Background(), sshPasswordOff); got != refusalAlreadyInState {
		t.Errorf("twice: %s", got)
	}
}
