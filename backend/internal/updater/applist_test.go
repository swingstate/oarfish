package updater

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFetchAppList(t *testing.T) {
	e := newEnv(t, "0.1.0")
	dir := filepath.Join(e.cache, "update", "apps")
	set := func(name string, b []byte) {
		e.gh.mu.Lock()
		defer e.gh.mu.Unlock()
		if e.gh.raw == nil {
			e.gh.raw = map[string][]byte{}
		}
		e.gh.raw[name] = b
	}
	set("apps/apps.json", []byte("list"))
	if e.u.FetchAppList(context.Background()) == nil {
		t.Fatal("a list without its signature")
	}
	set("apps/apps.json.sig", []byte("sig"))
	if err := e.u.FetchAppList(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"apps.json": "list", "apps.json.sig": "sig"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	// A failed download leaves nothing of the one before.
	set("apps/apps.json", make([]byte, 1<<20))
	if e.u.FetchAppList(context.Background()) == nil {
		t.Fatal("a list above the limit")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Error("the earlier download stayed")
	}
}
