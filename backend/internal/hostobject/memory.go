package hostobject

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SystemMemory reads the state of the memory limits of containers under root:
// "on" when the kernel offers the memory controller, "restart" when the boot
// line already asks for it, "off" when the boot line turns it off (the case of
// Raspberry Pi OS on a small board) and "" otherwise. It reads two small files.
func SystemMemory(root string) string {
	read := func(p string) []string {
		f, err := os.Open(filepath.Join(root, p))
		if err != nil {
			return nil
		}
		defer f.Close()
		buf := make([]byte, 4096)
		n, _ := f.Read(buf)
		return strings.Fields(string(buf[:n]))
	}
	if slices.Contains(read("sys/fs/cgroup/cgroup.controllers"), "memory") {
		return "on"
	}
	for _, p := range []string{"boot/firmware/cmdline.txt", "boot/cmdline.txt"} {
		if w := read(p); w != nil {
			if slices.Contains(w, "cgroup_enable=memory") && slices.Contains(w, "cgroup_memory=1") {
				return "restart"
			}
			break
		}
	}
	if slices.Contains(read("proc/cmdline"), "cgroup_disable=memory") {
		return "off"
	}
	return ""
}
