package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
)

// SafeBucket has a store beside it: a new port makes both anew with the image
// that ran, and a new address rewrites the address lines only.
func TestSettingsOfSafebucket(t *testing.T) {
	id := strings.Repeat("a", 64)
	image := "docker.io/safebucket/safebucket@sha256:" + strings.Repeat("1", 64)
	store := "docker.io/rustfs/rustfs@sha256:" + strings.Repeat("2", 64)
	ps := `[{"Id":"` + id + `","Names":["oarfish-safebucket"],"Image":"` + image + `","State":"running","Labels":{"oarfish.template":"safebucket"}},` +
		`{"Id":"` + strings.Repeat("b", 64) + `","Names":["oarfish-safebucket-store"],"Image":"` + store + `","State":"running","Labels":{"oarfish.part":"safebucket"},"Ports":[{"host_port":8081,"container_port":8080}]}]`
	root := t.TempDir()
	folder := "/srv/oarfish-apps/safebucket"
	for name, text := range map[string]string{
		"/proc/net/tcp": "header\n", "/etc/passwd": engineUser + ":x:" + strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid()) + "::/home/x:/bin/false\n", "/proc/net/tcp6": "header\n",
		folder + "/app.env": "APP__API_URL=http://192.0.2.1:8081\nAPP__WEB_URL=http://192.0.2.1:8081\nAPP__TOKEN_SECRET=keep\nSTORAGE__RUSTFS__EXTERNAL_ENDPOINT=http://192.0.2.1:9000\n",
	} {
		p := filepath.Join(root, name)
		if os.MkdirAll(filepath.Dir(p), 0o700) != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
			t.Fatal(name)
		}
	}
	if os.MkdirAll(filepath.Join(root, passFolder(os.Getuid())), 0o700) != nil {
		t.Fatal("pass")
	}
	var calls []string
	h := packageHost{root: root, stateDir: t.TempDir(), pause: 1,
		answersHTTP: func(context.Context, int, string) bool { return true },
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			calls = append(calls, strings.Join(args, " "))
			switch {
			case args[0] == "ps":
				return []byte(ps), 0, nil
			case args[0] == "inspect" && args[len(args)-2] == "{{.ImageName}}":
				return []byte(store + "\n"), 0, nil
			case args[0] == "inspect" && args[len(args)-2] == "{{.HostConfig.LogConfig.Size}}":
				return []byte("5MB\n"), 0, nil
			case args[0] == "inspect":
				return []byte(folder + "/data\n"), 0, nil
			case args[0] == "exec":
				return []byte("200"), 0, nil
			}
			return nil, 0, nil
		}}
	on := deployHost{memoryLimit: true, memoryMB: 8000, uid: os.Geteuid(), gid: os.Getegid()}

	view, refusal := h.appSettingsView(context.Background(), id, on)
	if refusal != refusalNone || view.Host != "192.0.2.1" || !view.Valid() || !slices.Contains(view.Locked, "APP__TOKEN_SECRET") ||
		slices.Contains(view.Locked, "AUTH__PROVIDERS__KEYS") {
		t.Fatalf("view %+v %q", view, refusal)
	}
	locked := appsettings.Settings{Port: 8081, Memory: 1, LogMB: 5, Env: []appsettings.Var{{Name: "APP__API_URL", Value: "x"}}}
	if got := h.setSettings(context.Background(), id, locked, on); got != refusalVarLocked {
		t.Fatalf("locked: %q", got)
	}
	calls = nil
	want := appsettings.Settings{Port: 8085, Memory: 1, LogMB: 5, Host: "files.home.arpa"}
	if got := h.setSettings(context.Background(), id, want, on); got != refusalNone {
		t.Fatalf("%q %v", got, calls)
	}
	env, _ := os.ReadFile(filepath.Join(root, folder, "app.env"))
	for _, part := range []string{"APP__API_URL=http://files.home.arpa:8085\n", "APP__TOKEN_SECRET=keep\n", "EXTERNAL_ENDPOINT=http://files.home.arpa:9000\n"} {
		if !strings.Contains(string(env), part) {
			t.Errorf("no %q in %s", part, env)
		}
	}
	all := strings.Join(calls, "\n")
	for _, part := range []string{"rm --force --ignore oarfish-safebucket-store", "--publish 8085:8080", store, "<AllowedOrigin>http://files.home.arpa:8085</AllowedOrigin>"} {
		if !strings.Contains(all, part) {
			t.Errorf("no %q in %s", part, all)
		}
	}
}
