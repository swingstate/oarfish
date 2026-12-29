package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestAppsWithParts(t *testing.T) {
	for _, c := range []struct {
		template, password string
		parts              []string
		// env is a line that must stand in the app's environment file.
		env string
	}{
		{"paperless-ngx", "a-long-password", []string{"redis"}, "PAPERLESS_ADMIN_USER=me\nPAPERLESS_ADMIN_PASSWORD=a-long-password"},
		{"librechat", "", []string{"db"}, "CREDS_KEY="},
		{"immich", "", []string{"redis", "db"}, "DB_PASSWORD="},
	} {
		t.Run(c.template, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(root+"/srv", 0o755); err != nil {
				t.Fatal(err)
			}
			var calls []string
			fail := ""
			h := packageHost{root: root, run: func(_ context.Context, path string, args []string) ([]byte, int, error) {
				line := strings.Join(args, " ")
				calls = append(calls, line)
				switch {
				case args[0] == "ps":
					return []byte("[]"), 0, nil
				case fail != "" && args[0] == "run" && strings.Contains(line, "--name "+fail+" "):
					return nil, 1, nil
				}
				return nil, 0, nil
			}}
			choice := deployChoice{Template: c.template, Port: 8090, LogMB: 5, MinFreeGB: 2, Password: c.password}
			if c.password != "" {
				choice.User = "me"
			}
			on := deployHost{freeBytes: 3 << 30, memoryLimit: true, memoryMB: 3900, uid: os.Geteuid(), gid: os.Getegid()}
			if got := h.deploy(context.Background(), choice, on); got != refusalNone {
				t.Fatal(got, calls)
			}
			var runs []string
			for _, line := range calls {
				if strings.HasPrefix(line, "run ") {
					runs = append(runs, line)
				}
			}
			if len(runs) != len(c.parts)+1 {
				t.Fatal(runs)
			}
			holder := "oarfish-" + c.template + "-" + c.parts[0]
			// Only the holder of the network publishes, and only the app's port.
			for i, line := range runs {
				publishes, joins := strings.Count(line, "--publish "), strings.Contains(line, "--network container:"+holder+" ")
				if i == 0 && (publishes != 1 || joins) || i > 0 && (publishes != 0 || !joins) {
					t.Errorf("run %d: %s", i, line)
				}
			}
			folder := root + "/srv/oarfish-apps/" + c.template
			keys, err := os.ReadFile(folder + "/keys")
			if err != nil {
				t.Fatal(err)
			}
			for _, secret := range strings.Fields(string(keys)) {
				if strings.Contains(strings.Join(calls, "\n"), secret) {
					t.Error("a secret is in a command line")
				}
			}
			env, err := os.ReadFile(folder + "/app.env")
			if err != nil || !strings.Contains(string(env), c.env) {
				t.Error("app.env:", err, c.env)
			}
			for _, p := range c.parts {
				if !slices.Contains(stateFolders(c.template), p) {
					t.Error("an update does not copy", p)
				}
			}
			// A failed start removes every container that was made.
			calls, fail = nil, "oarfish-"+c.template
			if got := h.deploy(context.Background(), choice, on); got != refusalEngineFailed {
				t.Fatal(got)
			}
			for _, name := range containerNames(c.template) {
				if !slices.Contains(calls, "rm --force --volumes "+name) {
					t.Error("not removed:", name)
				}
			}
		})
	}
}

func TestJoinSeveralParts(t *testing.T) {
	rows := joinParts([]containerRow{
		{ID: "a", Name: "oarfish-immich", Template: "immich"},
		{ID: "d", Name: "oarfish-immich-db", part: "immich"},
		{ID: "r", Name: "oarfish-immich-redis", part: "immich", Port: 8090},
	})
	if len(rows) != 1 || rows[0].Port != 8090 || !slices.Equal(rows[0].allIDs(), []string{"a", "r", "d"}) {
		t.Fatalf("%+v", rows)
	}
	// The holder of the network starts first and stops last.
	if got := containerNames("immich"); !slices.Equal(got, []string{"oarfish-immich", "oarfish-immich-db", "oarfish-immich-redis"}) {
		t.Fatal(got)
	}
}
