package procs

import (
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"
	"time"
)

func stat(pid int, name string, ticks, pages int) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(fmt.Sprintf("%d (%s) S 1 1 1 0 -1 0 0 0 0 0 %d 0 0 0 20 0 1 0 7 1000 %d 0\n", pid, name, ticks, pages))}
}

type recorder struct {
	fstest.MapFS
	opened map[string]bool
}

func (r recorder) Open(n string) (fs.File, error) { r.opened[n] = true; return r.MapFS.Open(n) }

func TestRead(t *testing.T) {
	m := fstest.MapFS{
		"proc/stat":      {Data: []byte("cpu 100 0 0 900 0\n")},
		"proc/1/stat":    stat(1, "systemd", 10, 100),
		"proc/2/stat":    stat(2, "kthreadd", 500, 0),
		"proc/3/stat":    stat(3, "web (x) y", 10, 50),
		"proc/1/cmdline": {Data: []byte("secret")},
	}
	for pid := 10; pid < 16; pid++ {
		m[fmt.Sprintf("proc/%d/stat", pid)] = stat(pid, "idle", 0, 1)
	}
	rec := recorder{m, map[string]bool{}}
	now := time.Unix(1000, 0)
	r := New(rec, 4096, func() time.Time { return now })

	first, err := r.Read()
	if err != nil || len(first) != Top || first[0].Name != "systemd" || first[0].CPUPercent != nil || first[0].MemoryBytes != 409600 {
		t.Fatalf("first = %+v, %v", first, err)
	}
	m["proc/stat"] = &fstest.MapFile{Data: []byte("cpu 300 0 0 900 0\n")}
	m["proc/3/stat"] = stat(3, "web (x) y", 60, 50)
	now = now.Add(2 * time.Second)
	second, err := r.Read()
	if err != nil || second[0].Name != "web (x) y" || second[0].CPUPercent == nil || *second[0].CPUPercent != 25 {
		t.Fatalf("second = %+v, %v", second, err)
	}
	for _, p := range second {
		if p.Name == "kthreadd" {
			t.Error("a kernel thread is listed")
		}
	}
	for n := range rec.opened {
		if n == "proc/1/cmdline" || n == "proc/1/environ" || n == "proc/1/status" {
			t.Errorf("opened %q", n)
		}
	}
}

func TestReadWithoutProc(t *testing.T) {
	if _, err := New(fstest.MapFS{}, 4096, time.Now).Read(); err == nil {
		t.Fatal("no error")
	}
}
