package main

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

type fakeShare struct {
	*fakeStore
	addrs  []netip.Addr
	answer bool // the port answers
	h      shareHost
}

func newFakeShare(t *testing.T) *fakeShare {
	f := &fakeShare{fakeStore: newFakeStore(t), addrs: []netip.Addr{netip.MustParseAddr("192.168.1.9")}, answer: true}
	f.file(cifsTool, "")
	f.file(nfsTool, "")
	// systemd mounts when a unit is started, unless the test says otherwise.
	run := f.run
	f.run = func(ctx context.Context, program string, args []string, stdin string) ([]byte, int, error) {
		if program == getentTool {
			out := ""
			for _, a := range f.addrs {
				out += a.String() + "     STREAM " + args[1] + "\n"
			}
			return []byte(out), 0, nil
		}
		out, exit, err := run(ctx, program, args, stdin)
		if exit == 0 && err == nil && slices.Contains(args, "start") {
			fs := "cifs"
			if strings.Contains(f.text(unitPath("nas")), "Type=nfs4") {
				fs = "nfs4"
			}
			f.mounts = append(f.mounts, "41 1 0:50 / /mnt/nas rw - "+fs+" //nas.lan/media rw")
			f.table()
		}
		if slices.Contains(args, "stop") && !f.inUse {
			f.mounts = nil
			f.table()
		}
		return out, exit, err
	}
	f.h = shareHost{storageHost: f.storageHost,
		dial: func(netip.Addr, uint16) error {
			if !f.answer {
				return errors.New("no")
			}
			return nil
		},
		own: func() ([]netip.Addr, bool) { return []netip.Addr{netip.MustParseAddr("192.168.1.2")}, true }}
	f.h.run = f.run
	return f
}

var smbShare = shareRequest{ID: strings.Repeat("a", 32), Name: "nas", Kind: "smb", Host: "nas.lan", Share: "media", User: "anna"}

// ORB-FIL-007/008: the unit names the credential file and never a password,
// gives the files to the ordinary account, and runs nothing from the share.
func TestShareUnit(t *testing.T) {
	f := newFakeShare(t)
	at := netip.MustParseAddr("192.168.1.9")
	text := f.h.shareUnit(smbShare, at)
	for _, want := range []string{"What=//192.168.1.9/media\n", "Where=/mnt/nas\n", "Type=cifs\n", "nosuid,nodev,noexec,soft", ",uid=1000,gid=1000,",
		"credentials=/var/lib/oarfish-broker/shares/" + smbShare.ID + ".cred\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	guest := smbShare
	guest.User = ""
	if !strings.Contains(f.h.shareUnit(guest, at), ",guest\n") {
		t.Error("no guest")
	}
	nfs := shareRequest{ID: smbShare.ID, Name: "nas", Kind: "nfs", Host: "192.168.1.9", Share: "/srv/media"}
	if text := f.h.shareUnit(nfs, at); !strings.Contains(text, "What=192.168.1.9:/srv/media\n") || !strings.Contains(text, "Type=nfs4\n") {
		t.Error(text)
	}
}

// Connected and disconnected both last over a restart (ADR 0020 A2): the unit is
// enabled with the first and disabled with the second.
func TestShareAddMountRemove(t *testing.T) {
	enable, disable := "systemctl enable --quiet --no-reload "+unitName("nas"), "systemctl disable --quiet --no-reload "+unitName("nas")
	f := newFakeShare(t)
	if r := f.h.change(opSharesAdd, smbShare); r != refusalNone {
		t.Fatalf("add: %s %v", r, f.calls)
	}
	if !f.exists(unitPath("nas")) || !f.h.mountedAt(smbShare) {
		t.Fatal("not mounted")
	}
	if r := f.h.change(opSharesAdd, smbShare); r != refusalNameTaken {
		t.Errorf("second add: %s", r)
	}
	f.inUse = true
	if r := f.h.change(opSharesUnmount, smbShare); r != refusalVolumeInUse {
		t.Errorf("in use: %s", r)
	}
	f.inUse = false
	if slices.Contains(f.calls, disable) {
		t.Error("a share in use was disconnected for the next start")
	}
	f.calls = nil
	if r := f.h.change(opSharesUnmount, smbShare); r != refusalNone || !slices.Contains(f.calls, disable) {
		t.Errorf("unmount: %s %v", r, f.calls)
	}
	// Disconnected twice: the second one changes nothing and is no error.
	if r := f.h.change(opSharesUnmount, smbShare); r != refusalNone {
		t.Errorf("second unmount: %s", r)
	}
	f.calls = nil
	if r := f.h.change(opSharesMount, smbShare); r != refusalNone || !slices.Contains(f.calls, enable) {
		t.Errorf("mount: %s %v", r, f.calls)
	}
	for op, step := range map[string]string{opSharesUnmount: "disable", opSharesMount: "enable"} {
		f.fail = step
		if r := f.h.change(op, smbShare); r != refusalShareFailed {
			t.Errorf("%s while %s fails: %s", op, step, r)
		}
		f.fail = ""
	}
	if r := f.h.change(opSharesRemove, smbShare); r != refusalNone || f.exists(unitPath("nas")) {
		t.Errorf("remove: %s", r)
	}
}

func TestShareRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(f *fakeShare)
		want string
	}{
		"no program":     {func(f *fakeShare) { f.h.root += "/none" }, refusalShareTool},
		"public address": {func(f *fakeShare) { f.addrs = append(f.addrs, netip.MustParseAddr("8.8.8.8")) }, refusalShareHost},
		"this machine":   {func(f *fakeShare) { f.addrs = []netip.Addr{netip.MustParseAddr("127.0.0.1")} }, refusalShareHost},
		"own address":    {func(f *fakeShare) { f.addrs = []netip.Addr{netip.MustParseAddr("192.168.1.2")} }, refusalShareHost},
		"silent":         {func(f *fakeShare) { f.answer = false }, refusalShareUnreachable},
		"does not mount": {func(f *fakeShare) { f.fail = "start" }, refusalShareMount},
	} {
		f := newFakeShare(t)
		c.set(f)
		if r := f.h.change(opSharesAdd, smbShare); r != c.want {
			t.Errorf("%s: %s, want %s", name, r, c.want)
		}
		if f.exists(unitPath("nas")) {
			t.Errorf("%s: the unit stayed", name)
		}
	}
	// A unit that somebody changed is left alone.
	f := newFakeShare(t)
	f.file(unitPath("nas"), "[Mount]\n")
	if r := f.h.change(opSharesMount, smbShare); r != refusalShareFailed {
		t.Errorf("mount of a foreign unit: %s", r)
	}
	if r := f.h.change(opSharesRemove, smbShare); r != refusalShareFailed || !f.exists(unitPath("nas")) {
		t.Errorf("remove of a foreign unit: %s", r)
	}
	// A unit of Oarfish with other options is still the share's.
	f = newFakeShare(t)
	text := f.h.shareUnit(smbShare, netip.MustParseAddr("192.168.1.9"))
	f.file(unitPath("nas"), strings.Replace(text, ",uid=1000,gid=1000", ",ro", 1))
	if r := f.h.change(opSharesRemove, smbShare); r != refusalNone || f.exists(unitPath("nas")) {
		t.Errorf("remove after a change of the account: %s", r)
	}
	if r := f.h.change(opSharesRemove, smbShare); r != refusalNone {
		t.Errorf("remove with no unit: %s", r)
	}
}
