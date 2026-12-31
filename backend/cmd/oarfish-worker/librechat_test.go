package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLibreChatAccount(t *testing.T) {
	c := deployChoice{Template: "librechat", Port: 8090, LogMB: 5, MinFreeGB: 2,
		User: "me", Email: "me@example.org", Password: "a-long-password"}
	if !c.valid() {
		t.Fatal("the LibreChat account is refused")
	}
	for name, change := range map[string]func(*deployChoice){
		"no user":          func(c *deployChoice) { c.User = "" },
		"bad user":         func(c *deployChoice) { c.User = "Me Too" },
		"no email":         func(c *deployChoice) { c.Email = "" },
		"bad email":        func(c *deployChoice) { c.Email = "not-an-email" },
		"email newline":    func(c *deployChoice) { c.Email = "me@example.org\nX=1" },
		"no password":      func(c *deployChoice) { c.Password = "" },
		"short password":   func(c *deployChoice) { c.Password = "short" },
		"password newline": func(c *deployChoice) { c.Password = "a-long-password\nX=1" },
		"host":             func(c *deployChoice) { c.Host = "192.0.2.7" },
	} {
		bad := c
		change(&bad)
		if bad.valid() {
			t.Errorf("%s is accepted", name)
		}
	}
	line := strings.Join(deployArgs(c, "/srv/oarfish-apps/librechat", ""), " ")
	if strings.Count(line, "ALLOW_REGISTRATION=") != 1 || !strings.Contains(line, "--env ALLOW_REGISTRATION=false") || strings.Contains(line, "ALLOW_REGISTRATION=true") {
		t.Errorf("registration is not disabled exactly once: %s", line)
	}
	if strings.Contains(line, c.Password) {
		t.Error("the password is in the command line")
	}
}

func TestProvisionLibreChatWaitsForDatabase(t *testing.T) {
	checks := 0
	var gotArgs []string
	var gotInput string
	h := packageHost{pause: time.Millisecond,
		run: func(_ context.Context, path string, args []string) ([]byte, int, error) {
			if path != podmanTool || len(args) < 2 || args[0] != "exec" || args[1] != "oarfish-librechat-db" ||
				!slices.Contains(args, `db.getSiblingDB("LibreChat").users.countDocuments({})`) {
				t.Errorf("unexpected user count: %s %v", path, args)
			}
			checks++
			if checks == 1 {
				return nil, 1, nil
			}
			return []byte("0\n"), 0, nil
		},
		talk: func(_ context.Context, args []string, input string) ([]byte, []byte, int, error) {
			gotArgs, gotInput = slices.Clone(args), input
			return nil, nil, 0, nil
		},
	}
	c := deployChoice{User: "me", Email: "me@example.org", Password: "a-long-password"}
	if got := h.provisionLibreChat(context.Background(), c); got != refusalNone {
		t.Fatal(got)
	}
	if checks != 2 {
		t.Errorf("user count calls: %d", checks)
	}
	want := []string{"exec", "-i", "oarfish-librechat", "node", "/app/config/create-user.js",
		"me@example.org", "me", "me", "--email-verified=true"}
	if !slices.Equal(gotArgs, want) {
		t.Errorf("create-user arguments: %v", gotArgs)
	}
	if gotInput != c.Password+"\n" {
		t.Error("the password did not go to standard input")
	}
	if strings.Contains(strings.Join(gotArgs, " "), c.Password) {
		t.Error("the password is in the create-user arguments")
	}
}

func TestProvisionLibreChatKeepsExistingAccounts(t *testing.T) {
	h := packageHost{pause: time.Millisecond,
		run: func(_ context.Context, _ string, _ []string) ([]byte, int, error) {
			return []byte("2\n"), 0, nil
		},
		talk: func(_ context.Context, _ []string, _ string) ([]byte, []byte, int, error) {
			t.Error("create-user must not run with existing accounts")
			return nil, nil, 1, nil
		},
	}
	c := deployChoice{User: "me", Email: "me@example.org", Password: "a-long-password"}
	if got := h.provisionLibreChat(context.Background(), c); got != refusalNone {
		t.Fatal(got)
	}
}

func TestLibreChatDeployRefusesPartNameCollision(t *testing.T) {
	dbID := strings.Repeat("d", 64)
	ps := `[{"Id":"` + dbID + `","Names":["oarfish-librechat-db"],"Image":"mongo","State":"running","Labels":{"oarfish.part":"librechat"},"Ports":[{"host_port":8090,"protocol":"tcp"}]}]`
	var calls []string
	h := packageHost{stateDir: t.TempDir(), pause: time.Millisecond,
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			calls = append(calls, strings.Join(args, " "))
			if args[0] == "ps" && slices.Contains(args, "json") {
				return []byte(ps), 0, nil
			}
			if args[0] == "ps" {
				return []byte("oarfish-librechat-db\n"), 0, nil
			}
			t.Errorf("the colliding setup went past the name check: %v", args)
			return nil, 1, nil
		}}
	c := deployChoice{Template: "librechat", Port: 8090, LogMB: 5, MinFreeGB: 2,
		User: "me", Email: "me@example.org", Password: "a-long-password"}
	on := deployHost{freeBytes: 3 << 30, memoryLimit: true, memoryMB: 3900}
	if got := h.deploy(context.Background(), c, on); got != refusalExists {
		t.Fatalf("got %q, calls: %v", got, calls)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "rm ") || strings.HasPrefix(call, "run ") || strings.HasPrefix(call, "pull ") {
			t.Errorf("the foreign container was changed: %v", calls)
		}
	}
}

func TestLibreChatCleanupAfterCancelledRun(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(root+"/srv", 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls []string
	var containers []fakeLibreChatContainer
	h := packageHost{root: root, stateDir: t.TempDir(), pause: time.Millisecond,
		newSetupToken: func() (string, error) { return testLibreChatSetupToken, nil },
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			line := strings.Join(args, " ")
			calls = append(calls, line)
			switch {
			case args[0] == "ps":
				if slices.Contains(args, "{{.Names}}") {
					names := []string{}
					for _, row := range containers {
						names = append(names, row.name)
					}
					return []byte(strings.Join(names, "\n")), 0, nil
				}
				return []byte(fakeLibreChatPS(containers...)), 0, nil
			case args[0] == "rm":
				id := args[len(args)-1]
				kept := containers[:0]
				for _, row := range containers {
					if row.id != id {
						kept = append(kept, row)
					}
				}
				containers = kept
				return nil, 0, nil
			}
			if args[0] == "run" {
				name, token := "", ""
				for i := 0; i+1 < len(args); i++ {
					if args[i] == "--name" {
						name = args[i+1]
					}
					if args[i] == "--label" && strings.HasPrefix(args[i+1], librechatSetupLabel+"=") {
						token = strings.TrimPrefix(args[i+1], librechatSetupLabel+"=")
					}
				}
				containers = append(containers, fakeLibreChatContainer{id: fakeLibreChatID(name), name: name, token: token})
				if strings.Contains(line, "--name oarfish-librechat ") {
					// The engine accepted the run, but the client was cancelled
					// before it could report the container ID or a zero exit.
					cancel()
					return nil, -1, context.Canceled
				}
			}
			return nil, 0, nil
		},
		talk: func(_ context.Context, _ []string, _ string) ([]byte, []byte, int, error) {
			return nil, nil, 0, nil
		},
	}
	c := deployChoice{Template: "librechat", Port: 8090, LogMB: 5, MinFreeGB: 2,
		User: "me", Email: "me@example.org", Password: "a-long-password"}
	on := deployHost{freeBytes: 3 << 30, memoryLimit: true, memoryMB: 3900, uid: os.Geteuid(), gid: os.Getegid()}
	if got := h.deploy(ctx, c, on); got != refusalEngineFailed {
		t.Fatalf("got %q, calls: %v", got, calls)
	}
	for _, name := range containerNames("librechat") {
		if !slices.Contains(calls, "rm --force --ignore --volumes "+fakeLibreChatID(name)) {
			t.Errorf("the ambiguous run was not cleaned up: %s, calls: %v", name, calls)
		}
	}
}

func TestLibreChatCleanupLeavesForeignNameRace(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(root+"/srv", 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := fakeLibreChatRow("b", "oarfish-librechat", strings.Repeat("e", 32))
	var calls []string
	var containers []fakeLibreChatContainer
	h := packageHost{root: root, stateDir: t.TempDir(), pause: time.Millisecond,
		newSetupToken: func() (string, error) { return testLibreChatSetupToken, nil },
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			calls = append(calls, strings.Join(args, " "))
			switch {
			case args[0] == "ps":
				if slices.Contains(args, "{{.Names}}") {
					names := []string{}
					for _, row := range containers {
						names = append(names, row.name)
					}
					return []byte(strings.Join(names, "\n")), 0, nil
				}
				return []byte(fakeLibreChatPS(containers...)), 0, nil
			case args[0] == "rm":
				id := args[len(args)-1]
				kept := containers[:0]
				for _, row := range containers {
					if row.id != id {
						kept = append(kept, row)
					}
				}
				containers = kept
				return nil, 0, nil
			}
			if args[0] == "run" {
				name := ""
				for i := 0; i+1 < len(args); i++ {
					if args[i] == "--name" {
						name = args[i+1]
					}
				}
				if name == "oarfish-librechat" {
					// A foreign actor wins the name after the setup's first
					// collision check. The run fails; cleanup must not remove it.
					containers = append(containers, foreign)
					return nil, 1, nil
				}
				containers = append(containers, fakeLibreChatRow("d", name, testLibreChatSetupToken))
			}
			return nil, 0, nil
		},
		talk: func(_ context.Context, _ []string, _ string) ([]byte, []byte, int, error) {
			return nil, nil, 0, nil
		},
	}
	c := deployChoice{Template: "librechat", Port: 8090, LogMB: 5, MinFreeGB: 2,
		User: "me", Email: "me@example.org", Password: "a-long-password"}
	on := deployHost{freeBytes: 3 << 30, memoryLimit: true, memoryMB: 3900, uid: os.Geteuid(), gid: os.Getegid()}
	if got := h.deploy(context.Background(), c, on); got != refusalEngineFailed {
		t.Fatalf("got %q, calls: %v", got, calls)
	}
	if !slices.Contains(calls, "rm --force --ignore --volumes "+fakeLibreChatID("oarfish-librechat-db")) {
		t.Errorf("the owned database was not removed: %v", calls)
	}
	if slices.Contains(calls, "rm --force --ignore --volumes "+foreign.id) || slices.Contains(calls, "rm --force --ignore --volumes "+foreign.name) {
		t.Errorf("the foreign name-race container was removed: %v", calls)
	}
	if len(containers) != 1 || containers[0].id != foreign.id {
		t.Errorf("the foreign container did not survive: %+v", containers)
	}
}
