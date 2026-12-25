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
	// own are the addresses of this machine.
	own func() ([]netip.Addr, bool)
}

var sharesFrom = func() shareHost {
	return shareHost{storageHost: storageFrom(), dial: dialShare, own: systemAddresses}
}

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

// allowed: the address of a share may be a private one of another machine.
func (h shareHost) allowed(addrs []netip.Addr) string {
	own, ok := h.own()
	if !ok {
		return refusalShareFailed
	}
	for _, a := range addrs {
		a = a.Unmap()
		if !privateAddress(a) || slices.ContainsFunc(own, func(o netip.Addr) bool { return o.Unmap().WithZone("") == a }) {
			return refusalShareHost
		}
	}
	return refusalNone
}

func (h shareHost) answers(q shareRequest, a netip.Addr) bool {
	port := uint16(445)
	if q.Kind == "nfs" {
		port = 2049
	}
	return h.dial(a, port) == nil
}

// reach looks the server up and tries its port. All its addresses must be
// allowed ones; the one that answers, IPv4 first, goes into the unit.
func (h shareHost) reach(ctx context.Context, q shareRequest) (netip.Addr, string) {
	var none netip.Addr
	addrs := h.lookup(ctx, q.Host)
	if len(addrs) == 0 {
		return none, refusalShareUnreachable
	}
	if refusal := h.allowed(addrs); refusal != refusalNone {
		return none, refusal
	}
	slices.SortStableFunc(addrs, func(a, b netip.Addr) int {
		switch {
		case a.Unmap().Is4() == b.Unmap().Is4():
			return 0
		case a.Unmap().Is4():
			return -1
		}
		return 1
	})
	for _, a := range addrs {
		a = a.Unmap()
		// An address of one link only cannot be written without its interface.
		if a.Is6() && a.IsLinkLocalUnicast() {
			continue
		}
		if h.answers(q, a) {
			return a, refusalNone
		}
	}
	return none, refusalShareUnreachable
}

// shareUnit is the whole unit file. Nothing but checked values gets into it.
// The files of an SMB share belong to the ordinary account of the machine;
// without one there is no one to give them to, and the share is read-only.
const unitMarker = "# Written by Oarfish (page Dateien). Changed by hand, it is no longer managed there.\n"

// The unit names the checked address, never the name of the server: mount and
// start do not look the name up again.
func (h shareHost) shareUnit(q shareRequest, at netip.Addr) string {
	// soft: a server that is gone gives an error instead of a program that
	// waits for ever.
	options := "_netdev,nofail,nosuid,nodev,noexec,soft"
	what, fsType := "", ""
	switch q.Kind {
	case "smb":
		what, fsType = "//"+at.String()+"/"+q.Share, "cifs"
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
		host := at.String()
		if at.Is6() {
			host = "[" + host + "]"
		}
		what, fsType = host+":"+q.Share, "nfs4"
		options += ",timeo=50,retrans=2"
	}
	return unitMarker +
		"[Unit]\nDescription=Oarfish share " + q.Name + "\n\n" +
		"[Mount]\nWhat=" + what + "\nWhere=" + mountRoot + "/" + q.Name + "\nType=" + fsType + "\nOptions=" + options + "\nTimeoutSec=15\n\n" +
		"[Install]\nWantedBy=remote-fs.target\n"
}

// mountedAt: the file system of the share is what is on top at its place.
func (h shareHost) mountedAt(q shareRequest) bool {
	m, ok := h.newLookup().at(mountRoot + "/" + q.Name)
	return ok && (q.Kind == "nfs" && m.fs == "nfs4" || q.Kind == "smb" && (m.fs == "cifs" || m.fs == "smb3"))
}

// ours reads the unit of a share: the mark of Oarfish, its place and its share.
// The options are not compared: the account or a later release may change what
// would be written now. at is the address it mounts; gone: there is no unit.
func (h shareHost) ours(q shareRequest) (at netip.Addr, ours, gone bool) {
	data, err := os.ReadFile(h.path(unitPath(q.Name)))
	if errors.Is(err, fs.ErrNotExist) {
		return at, false, true
	}
	text := string(data)
	if err != nil || !strings.HasPrefix(text, unitMarker) || !strings.Contains(text, "\nWhere="+mountRoot+"/"+q.Name+"\n") {
		return at, false, false
	}
	_, rest, _ := strings.Cut(text, "\nWhat=")
	what, _, _ := strings.Cut(rest, "\n")
	var host string
	var ok bool
	if q.Kind == "smb" {
		host, ok = strings.CutSuffix(what, "/"+q.Share)
		host, ours = strings.CutPrefix(host, "//")
		ok = ok && ours
	} else {
		host, ok = strings.CutSuffix(what, ":"+q.Share)
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	at, err = netip.ParseAddr(host)
	return at, ok && err == nil, false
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
		at, ours, _ := h.ours(q)
		if !ours {
			return refusalShareFailed
		}
		if !h.mountedAt(q) {
			if refusal := h.allowed([]netip.Addr{at}); refusal != refusalNone {
				return refusal
			}
			if !h.answers(q, at) {
				return refusalShareUnreachable
			}
			if !h.start(ctx, q) {
				return refusalShareMount
			}
		}
		// Connected stays connected after a restart of the machine, and
		// disconnected stays disconnected.
		if !h.command(ctx, systemctl, "enable", "--quiet", "--no-reload", unitName(q.Name)) {
			return refusalShareFailed
		}
		return refusalNone
	case opSharesUnmount:
		if _, ours, _ := h.ours(q); !ours {
			return refusalShareFailed
		}
		h.command(ctx, systemctl, "stop", unitName(q.Name))
		if h.mountedAt(q) {
			return refusalVolumeInUse
		}
		if !h.command(ctx, systemctl, "disable", "--quiet", "--no-reload", unitName(q.Name)) {
			return refusalShareFailed
		}
		return refusalNone
	case opSharesRemove:
		// Success only when nothing is left: a unit that somebody took over
		// stays, and so does the entry of the list.
		_, ours, gone := h.ours(q)
		switch {
		case gone:
			return refusalNone
		case !ours:
			return refusalShareFailed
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
	at, refusal := h.reach(ctx, q)
	if refusal != refusalNone {
		return refusal
	}
	if err := writeFile(h.path(unitPath(q.Name)), []byte(h.shareUnit(q, at))); err != nil {
		return refusalShareFailed
	}
	if h.command(ctx, systemctl, "enable", "--quiet", "--no-reload", unitName(q.Name)) &&
		h.command(ctx, systemctl, "daemon-reload") && h.start(ctx, q) {
		return refusalNone
	}
	h.dropUnit(ctx, q.Name)
	return refusalShareMount
}
