package capabilities

import (
	"io/fs"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/platform/source"
)

// The values of the tun probe (ADR 0016 T6). Loadable comes from the list of
// static device nodes that the system builds at start from the modules of the
// running kernel (/run/tmpfiles.d/static-nodes.conf): the module folder itself
// is not visible to the service (ProtectKernelModules=yes). Nothing here reads
// /dev and nothing loads a module.
const (
	TunPresent  = "present"
	TunLoadable = "loadable"
	TunAbsent   = "absent"
	TunUnknown  = "unknown"
)

const (
	tunModuleDir = "sys/module/tun"
	tunMiscClass = "sys/class/misc/tun"
	staticNodes  = "run/tmpfiles.d/static-nodes.conf"
	tunNodeName  = "/dev/net/tun" // a name in the list, never opened

	maxStaticNodes = 64 << 10
)

// TunState is present, loadable, absent or unknown. Unknown is not absent: a
// source that cannot be read, or a list that names no device node at all,
// proves nothing.
func TunState(fsys fs.FS) string {
	if source.IsDir(fsys, tunModuleDir) || source.Exists(fsys, tunMiscClass) {
		return TunPresent
	}
	data, err := source.ReadFile(fsys, staticNodes, maxStaticNodes)
	if err != nil {
		return TunUnknown
	}
	nodes := 0
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || strings.HasPrefix(f[0], "#") || !strings.HasPrefix(f[1], "/dev/") {
			continue
		}
		if f[1] == tunNodeName {
			return TunLoadable
		}
		nodes++
	}
	if nodes == 0 || !source.IsDir(fsys, "sys/module") {
		return TunUnknown
	}
	return TunAbsent
}

func probeTun(fsys fs.FS) Capability {
	c := Capability{ID: Tun, Source: "/" + tunModuleDir + ", /" + staticNodes}
	switch TunState(fsys) {
	case TunPresent, TunLoadable:
		c.Available = true
	case TunAbsent:
		c.Reason = ReasonNotFound
	default:
		c.Reason = ReasonUnreadable
	}
	return c
}
