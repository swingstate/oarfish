package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAppsWithParts(t *testing.T) {
	for _, c := range []struct {
		template, password string
		parts              []string
		// env is a line that must stand in the app's environment file.
		env string
	}{
		{"paperless-ngx", "a-long-password", []string{"redis"}, "PAPERLESS_ADMIN_USER=me\nPAPERLESS_ADMIN_PASSWORD=a-long-password"},
		{"librechat", "a-long-password", []string{"db"}, "CREDS_KEY="},
		{"immich", "", []string{"redis", "db"}, "DB_PASSWORD="},
		{"affine", "a-long-password", []string{"redis", "db"}, "DATABASE_URL=postgresql://affine:"},
	} {
		t.Run(c.template, func(t *testing.T) {
			root := t.TempDir()
			if err := os.MkdirAll(root+"/srv", 0o755); err != nil {
				t.Fatal(err)
			}
			var calls, inputs []string
			var containers []fakeLibreChatContainer
			fail := ""
			flagValue := func(args []string, flag string) string {
				for i := 0; i+1 < len(args); i++ {
					if args[i] == flag {
						return args[i+1]
					}
				}
				return ""
			}
			h := packageHost{root: root, stateDir: t.TempDir(), pause: time.Millisecond,
				answersHTTP:   func(context.Context, int, string) bool { return true },
				newSetupToken: func() (string, error) { return testLibreChatSetupToken, nil },
				run: func(_ context.Context, path string, args []string) ([]byte, int, error) {
					line := strings.Join(args, " ")
					calls = append(calls, line)
					switch {
					case fail == "systemctl" && path == systemctl:
						return nil, 1, nil
					case args[0] == "ps":
						if c.template != "librechat" {
							return []byte("[]"), 0, nil
						}
						if slices.Contains(args, "{{.Names}}") {
							names := []string{}
							for _, row := range containers {
								names = append(names, row.name)
							}
							return []byte(strings.Join(names, "\n")), 0, nil
						}
						return []byte(fakeLibreChatPS(containers...)), 0, nil
					case args[0] == "rm" && c.template == "librechat":
						id := args[len(args)-1]
						kept := containers[:0]
						for _, row := range containers {
							if row.id != id {
								kept = append(kept, row)
							}
						}
						containers = kept
						return nil, 0, nil
					case len(args) > 1 && args[0] == "exec" && args[1] == "oarfish-librechat-db":
						return []byte("0\n"), 0, nil
					}
					if args[0] == "run" {
						name := flagValue(args, "--name")
						if c.template == "librechat" {
							token := ""
							for i := 0; i+1 < len(args); i++ {
								if args[i] == "--label" && strings.HasPrefix(args[i+1], librechatSetupLabel+"=") {
									token = strings.TrimPrefix(args[i+1], librechatSetupLabel+"=")
								}
							}
							id := fakeLibreChatID(name)
							if id == "" || token == "" {
								t.Errorf("the run has no name or ownership label: %v", args)
								return nil, 1, nil
							}
							// Record the container before the result, as the engine
							// does. A failed or cancelled client can still leave it.
							containers = append(containers, fakeLibreChatContainer{id: id, name: name, token: token})
						}
						if fail != "" && strings.Contains(line, "--name "+fail+" ") {
							return nil, 1, nil
						}
					}
					return nil, 0, nil
				},
				talk: func(_ context.Context, args []string, input string) ([]byte, []byte, int, error) {
					// Image pulls use talk too; only exec is account provisioning.
					if len(args) == 0 || args[0] != "exec" {
						return nil, nil, 0, nil
					}
					calls = append(calls, strings.Join(args, " "))
					inputs = append(inputs, input)
					if fail == "create-user" {
						return nil, nil, 1, nil
					}
					return nil, nil, 0, nil
				},
			}
			choice := deployChoice{Template: c.template, Port: 8090, LogMB: 5, MinFreeGB: 2, Password: c.password}
			if c.password != "" {
				choice.User = "me"
			}
			if c.template == "librechat" || c.template == "affine" {
				choice.Email = "me@example.org"
			}
			on := deployHost{freeBytes: 3 << 30, memoryLimit: true, memoryMB: 3900, uid: os.Geteuid(), gid: os.Getegid()}
			reset := func() {
				calls = nil
				containers = nil
			}
			if got := h.deploy(context.Background(), choice, on); got != refusalNone {
				t.Fatal(got, calls)
			}
			if c.template == "librechat" {
				if len(inputs) != 1 || inputs[0] != c.password+"\n" {
					t.Error("the password did not go to create-user over standard input")
				}
				if !slices.ContainsFunc(calls, func(line string) bool {
					return strings.HasPrefix(line, "exec -i oarfish-librechat node /app/config/create-user.js ")
				}) {
					t.Error("create-user was not called:", calls)
				}
				if strings.Contains(strings.Join(calls, "\n"), c.password) {
					t.Error("the password is in a command line")
				}
			}
			if c.template == "affine" {
				if len(inputs) != 1 || inputs[0] != c.password+"\n" {
					t.Error("the password did not go to the set-up call over standard input")
				}
				if strings.Contains(strings.Join(calls, "\n"), c.password) {
					t.Error("the password is in a command line")
				}
				b, err := os.ReadFile(root + "/srv/oarfish-apps/affine/config/config.json")
				if err != nil || !strings.Contains(string(b), `"allowSignup":false`) {
					t.Error("registration is not closed:", err)
				}
				if !slices.ContainsFunc(calls, func(line string) bool {
					return strings.HasPrefix(line, "run ") && strings.HasSuffix(line, " sh -c "+affineStart)
				}) {
					t.Error("the app does not migrate before it serves:", calls)
				}
				long := choice
				long.Password = strings.Repeat("a", affinePasswordMax+1)
				if long.valid() {
					t.Error("a password AFFiNE refuses was accepted")
				}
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
				if c.template == "librechat" && !strings.Contains(line, "--label "+librechatSetupLabel+"="+testLibreChatSetupToken) {
					t.Errorf("run %d has no setup ownership label: %s", i, line)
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
			if c.template == "librechat" && strings.Contains(string(env), c.password) {
				t.Error("the password is in app.env")
			}
			for _, p := range c.parts {
				if !slices.Contains(stateFolders(c.template), p) {
					t.Error("an update does not copy", p)
				}
			}
			// A failed start removes every container that was made, including
			// one whose client returned an error after the engine created it.
			reset()
			fail = "oarfish-" + c.template
			if got := h.deploy(context.Background(), choice, on); got != refusalEngineFailed {
				t.Fatal(got)
			}
			rmPrefix := "rm --force --volumes "
			if c.template == "librechat" {
				rmPrefix = "rm --force --ignore --volumes "
			}
			for _, name := range containerNames(c.template) {
				id := name
				if c.template == "librechat" {
					id = fakeLibreChatID(name)
				}
				if !slices.Contains(calls, rmPrefix+id) {
					t.Error("not removed:", name)
				}
			}
			if c.template == "librechat" {
				// A failed account creation removes the new containers as well.
				reset()
				fail = "create-user"
				if got := h.deploy(context.Background(), choice, on); got != refusalEngineFailed {
					t.Fatal(got)
				}
				for _, name := range containerNames(c.template) {
					if !slices.Contains(calls, "rm --force --ignore --volumes "+fakeLibreChatID(name)) {
						t.Error("not removed after create-user failed:", name)
					}
				}
				// The restart service fails before account creation; cleanup still runs.
				before := len(inputs)
				reset()
				fail = "systemctl"
				if got := h.deploy(context.Background(), choice, on); got != refusalEngineFailed {
					t.Fatal(got)
				}
				if len(inputs) != before {
					t.Error("create-user ran after the restart service failed")
				}
				for _, name := range containerNames(c.template) {
					if !slices.Contains(calls, "rm --force --ignore --volumes "+fakeLibreChatID(name)) {
						t.Error("not removed after systemctl failed:", name)
					}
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
