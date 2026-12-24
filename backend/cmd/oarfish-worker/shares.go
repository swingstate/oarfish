package main

import (
	"context"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Network shares (ADR 0020), class shares: the mount unit of an SMB or NFSv4
// share at /mnt/<name>. systemd mounts it; this program writes the unit and
// looks at the mount table. It never reads the password: the broker keeps it
// in a file that only the unit's mount reads.
const (
	classShares = "shares"

	opSharesAdd     = "shares.add"
	opSharesRemove  = "shares.remove"
	opSharesMount   = "shares.mount"
	opSharesUnmount = "shares.unmount"

	credentialDir = stateDir + "/shares"
	cifsTool      = "/usr/sbin/mount.cifs"
	nfsTool       = "/usr/sbin/mount.nfs"
	// getent asks the resolver of the system, with its names of the local
	// network.
	getentTool = "/usr/bin/getent"

	shareDeadline = 45 * time.Second

	refusalShareHost        = "share_host_not_allowed"
	refusalShareUnreachable = "share_unreachable"
	refusalShareMount       = "share_mount_failed"
	refusalShareTool        = "share_tool_missing"
	refusalShareFailed      = "share_failed"
)

type shareRequest struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Host  string `json:"host"`
	Share string `json:"share"`
	User  string `json:"user,omitempty"`
}

var (
	shareIDForm   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	shareNameForm = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
	shareHostForm = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	smbShareForm  = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}\$?$`)
	nfsPathForm   = regexp.MustCompile(`^(/[A-Za-z0-9_.-]{1,60}){1,16}$`)
	shareUserForm = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@-]{0,63}$`)
)

// valid is the broker's check once more: these values become lines of a unit.
func (q *shareRequest) valid() bool {
	if !shareIDForm.MatchString(q.ID) || !shareNameForm.MatchString(q.Name) || !shareHostForm.MatchString(q.Host) {
		return false
	}
	switch q.Kind {
	case "smb":
		return smbShareForm.MatchString(q.Share) && q.Share != "." && q.Share != ".." && (q.User == "" || shareUserForm.MatchString(q.User))
	case "nfs":
		return nfsPathForm.MatchString(q.Share) && !slices.ContainsFunc(strings.Split(q.Share[1:], "/"), func(e string) bool { return e == "." || e == ".." }) && q.User == ""
	}
	return false
}

// shareHost is the machine with its network.
type shareHost struct {
	storageHost
	dial func(a netip.Addr, port uint16) error
}

var sharesFrom = func() shareHost { return shareHost{storageHost: storageFrom(), dial: dialShare} }

// lookup gives the addresses of a server, as the system resolves its name.
func (h shareHost) lookup(ctx context.Context, host string) []netip.Addr {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a}
	}
	out, exit, err := h.run(ctx, getentTool, []string{"ahosts", host}, "")
	if err != nil || exit != 0 {
		return nil
	}
	var addrs []netip.Addr
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if a, err := netip.ParseAddr(f[0]); err == nil && !slices.Contains(addrs, a.WithZone("")) {
			addrs = append(addrs, a.WithZone(""))
		}
	}
	return addrs
}

var sharedRange = netip.MustParsePrefix("100.64.0.0/10")

// privateAddress: an address of a network of one's own, not this machine.
func privateAddress(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || a.IsLinkLocalUnicast() || sharedRange.Contains(a)
}

// reach looks the server up and tries its port. All its addresses must be
// private ones.
func (h shareHost) reach(ctx context.Context, q shareRequest) string {
	addrs := h.lookup(ctx, q.Host)
	if len(addrs) == 0 {
		return refusalShareUnreachable
	}
	if slices.ContainsFunc(addrs, func(a netip.Addr) bool { return !privateAddress(a) }) {
		return refusalShareHost
	}
	port := uint16(445)
	if q.Kind == "nfs" {
		port = 2049
	}
	for _, a := range addrs {
		if h.dial(a.Unmap(), port) == nil {
			return refusalNone
		}
	}
	return refusalShareUnreachable
}

// shareUnit is the whole unit file. Nothing but checked values gets into it.
// The files of an SMB share belong to the ordinary account of the machine;
// without one there is no one to give them to, and the share is read-only.
func (h shareHost) shareUnit(q shareRequest) string {
	// soft: a server that is gone gives an error instead of a program that
	// waits for ever.
	options := "_netdev,nofail,nosuid,nodev,noexec,soft"
	what, fsType := "", ""
	switch q.Kind {
	case "smb":
		what, fsType = "//"+q.Host+"/"+q.Share, "cifs"
		options += ",echo_interval=5,file_mode=0644,dir_mode=0755"
		if uid, gid, ok := h.account(); ok {
			options += ",uid=" + strconv.Itoa(uid) + ",gid=" + strconv.Itoa(gid)
		} else {
			options += ",ro"
		}
		if q.User == "" {
			options += ",guest"
		} else {
			options += ",credentials=" + credentialDir + "/" + q.ID + ".cred"
		}
	case "nfs":
		what, fsType = q.Host+":"+q.Share, "nfs4"
		options += ",timeo=50,retrans=2"
	}
	return "# Written by Oarfish (page Dateien). Changed by hand, it is no longer managed there.\n" +
		"[Unit]\nDescription=Oarfish share " + q.Name + "\n\n" +
		"[Mount]\nWhat=" + what + "\nWhere=" + mountRoot + "/" + q.Name + "\nType=" + fsType + "\nOptions=" + options + "\nTimeoutSec=15\n\n" +
		"[Install]\nWantedBy=remote-fs.target\n"
}

// mountedAt: the file system of the share is what is on top at its place.
func (h shareHost) mountedAt(q shareRequest) bool {
	m, ok := h.newLookup().at(mountRoot + "/" + q.Name)
	return ok && (q.Kind == "nfs" && m.fs == "nfs4" || q.Kind == "smb" && (m.fs == "cifs" || m.fs == "smb3"))
}

// ours reports whether the unit file is the one this share has. gone is true
// when there is none.
func (h shareHost) ours(q shareRequest) (ours, gone bool) {
	data, err := os.ReadFile(h.path(unitPath(q.Name)))
	if errors.Is(err, fs.ErrNotExist) {
		return false, true
	}
	return err == nil && string(data) == h.shareUnit(q), false
}

func (h shareHost) toolThere(kind string) bool {
	if kind == "nfs" {
		return h.exists(nfsTool)
	}
	return h.exists(cifsTool)
}

func (h shareHost) start(ctx context.Context, q shareRequest) bool {
	h.command(ctx, systemctl, "reset-failed", unitName(q.Name))
	return h.command(ctx, systemctl, "start", unitName(q.Name)) && h.mountedAt(q)
}

// change carries the operations of the class shares.
func (h shareHost) change(op string, q shareRequest) string {
	ctx, cancel := context.WithTimeout(context.Background(), shareDeadline)
	defer cancel()
	switch op {
	case opSharesAdd:
		return h.add(ctx, q)
	case opSharesMount:
		if ours, _ := h.ours(q); !ours {
			return refusalShareFailed
		}
		if h.mountedAt(q) {
			return refusalNone
		}
		if refusal := h.reach(ctx, q); refusal != refusalNone {
			return refusal
		}
		if !h.start(ctx, q) {
			return refusalShareMount
		}
		return refusalNone
	case opSharesUnmount:
		if ours, _ := h.ours(q); !ours {
			return refusalShareFailed
		}
		h.command(ctx, systemctl, "stop", unitName(q.Name))
		if h.mountedAt(q) {
			return refusalVolumeInUse
		}
		return refusalNone
	case opSharesRemove:
		// A unit that somebody changed is theirs now; only the entry of the
		// list goes.
		if ours, _ := h.ours(q); !ours {
			return refusalNone
		}
		if !h.dropUnit(ctx, q.Name) {
			return refusalVolumeInUse
		}
		return refusalNone
	}
	return refusalShareFailed
}

func (h shareHost) add(ctx context.Context, q shareRequest) string {
	switch {
	case !h.toolThere(q.Kind):
		return refusalShareTool
	case !h.nameFree(h.newLookup(), q.Name):
		return refusalNameTaken
	}
	if refusal := h.reach(ctx, q); refusal != refusalNone {
		return refusal
	}
	if err := writeFile(h.path(unitPath(q.Name)), []byte(h.shareUnit(q))); err != nil {
		return refusalShareFailed
	}
	if h.command(ctx, systemctl, "enable", "--quiet", "--no-reload", unitName(q.Name)) &&
		h.command(ctx, systemctl, "daemon-reload") && h.start(ctx, q) {
		return refusalNone
	}
	h.dropUnit(ctx, q.Name)
	return refusalShareMount
}
