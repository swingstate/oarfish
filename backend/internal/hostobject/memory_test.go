package hostobject

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSystemMemory(t *testing.T) {
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"on":      {map[string]string{"sys/fs/cgroup/cgroup.controllers": "cpu memory pids\n"}, "on"},
		"off":     {map[string]string{"sys/fs/cgroup/cgroup.controllers": "cpu pids\n", "proc/cmdline": "quiet cgroup_disable=memory\n", "boot/firmware/cmdline.txt": "quiet cgroup_disable=memory\n"}, "off"},
		"restart": {map[string]string{"sys/fs/cgroup/cgroup.controllers": "cpu pids\n", "proc/cmdline": "quiet cgroup_disable=memory\n", "boot/firmware/cmdline.txt": "quiet cgroup_disable=memory cgroup_enable=memory cgroup_memory=1\n"}, "restart"},
		"nothing": {map[string]string{}, ""},
	} {
		root := t.TempDir()
		for p, data := range c.files {
			full := filepath.Join(root, p)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := SystemMemory(root); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
