package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/applist"
)

func TestLibreChatTemplateRequiresDatabasePart(t *testing.T) {
	for name, requires := range map[string][]string{
		"missing":     nil,
		"conflicting": {applist.FeatureLibreChat, applist.FeatureHTTPS},
		"unknown":     {"other"},
	} {
		l := floorList()
		for i := range l.Apps {
			if l.Apps[i].ID == "librechat" {
				l.Apps[i].Requires = requires
			}
		}
		if _, ok := templatesOf(l)["librechat"]; ok {
			t.Errorf("%s requirements are offered", name)
		}
	}
	got, ok := templatesOf(floorList())["librechat"]
	if !ok || len(got.parts) != 1 || got.parts[0].name != "db" {
		t.Fatalf("the database part is missing: %+v", got)
	}
	line := strings.Join(got.env, " ")
	if strings.Count(line, "ALLOW_REGISTRATION=") != 1 || !strings.Contains(line, "ALLOW_REGISTRATION=false") || strings.Contains(line, "ALLOW_REGISTRATION=true") {
		t.Errorf("registration environment: %s", line)
	}
}

func librechatTestPS(id, dbID, image string) string {
	return `[{"Id":"` + id + `","Names":["oarfish-librechat"],"Image":"` + image + `","State":"running","Labels":{"oarfish.template":"librechat"}},` +
		`{"Id":"` + dbID + `","Names":["oarfish-librechat-db"],"Image":"mongo","State":"running","Labels":{"oarfish.part":"librechat"},"Ports":[{"host_port":8090,"protocol":"tcp"}]}]`
}

func TestLibreChatUpdateRequiresAccount(t *testing.T) {
	old := "docker.io/librechat/librechat@sha256:" + strings.Repeat("1", 64)
	id, dbID := strings.Repeat("a", 64), strings.Repeat("d", 64)
	ps := librechatTestPS(id, dbID, old)
	var calls []string
	h := packageHost{stateDir: t.TempDir(), pause: time.Millisecond,
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			calls = append(calls, strings.Join(args, " "))
			switch args[0] {
			case "ps":
				return []byte(ps), 0, nil
			case "inspect":
				return []byte("true\n"), 0, nil
			case "exec":
				return []byte("0\n"), 0, nil
			}
			return nil, 0, nil
		}}
	got := h.updateContainer(context.Background(), id, deployHost{freeBytes: 5 << 30, memoryLimit: true, memoryMB: 4000})
	if got != refusalAccountRequired {
		t.Fatalf("got %q, calls: %v", got, calls)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "pull") || strings.HasPrefix(call, "rm") || strings.HasPrefix(call, "run") ||
			strings.HasPrefix(call, "stop") || strings.HasPrefix(call, "unshare") {
			t.Errorf("the update changed something before refusing: %v", calls)
		}
	}
}

func TestLibreChatPreviousStepRequiresAccountBeforePull(t *testing.T) {
	old := "docker.io/librechat/librechat@sha256:" + strings.Repeat("1", 64)
	newImage := "docker.io/librechat/librechat@sha256:" + strings.Repeat("2", 64)
	id, dbID := strings.Repeat("a", 64), strings.Repeat("d", 64)
	ps := librechatTestPS(id, dbID, newImage)
	var calls []string
	h := packageHost{stateDir: t.TempDir(), pause: time.Millisecond,
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			calls = append(calls, strings.Join(args, " "))
			switch args[0] {
			case "ps":
				return []byte(ps), 0, nil
			case "inspect":
				return []byte("true\n"), 0, nil
			case "exec":
				return []byte("0\n"), 0, nil
			}
			return nil, 0, nil
		}}
	r := updateRecord{Step: stepDone, Port: 8090, LogMB: 5, Folder: "/srv/oarfish-apps/librechat", Old: old, New: newImage}
	if err := h.writeRecord("librechat", r); err != nil {
		t.Fatal(err)
	}
	got := h.previousStep(context.Background(), opContainersUpdateBack, id, deployHost{memoryLimit: true})
	if got != refusalAccountRequired {
		t.Fatalf("got %q, calls: %v", got, calls)
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "pull") || strings.HasPrefix(call, "rm") || strings.HasPrefix(call, "run") ||
			strings.HasPrefix(call, "stop") || strings.HasPrefix(call, "unshare") {
			t.Errorf("the rollback changed something before refusing: %v", calls)
		}
	}
	if after, _ := h.readRecord("librechat"); after == nil || after.Step != stepDone || after.Old != old {
		t.Errorf("the record changed before the refusal: %+v", after)
	}
}

func TestStartVersionLibreChatWithStoppedDatabase(t *testing.T) {
	var run []string
	h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		if args[0] == "inspect" || args[0] == "exec" {
			t.Errorf("the stopped database was queried: %v", args)
		}
		if args[0] == "run" {
			run = args
		}
		return nil, 0, nil
	}}
	r := updateRecord{Port: 8090, LogMB: 5, Folder: "/srv/oarfish-apps/librechat"}
	if !h.startVersion(context.Background(), "librechat", r, "image") {
		t.Fatal("the version did not start with the stopped database")
	}
	line := strings.Join(run, " ")
	if strings.Count(line, "ALLOW_REGISTRATION=") != 1 || !strings.Contains(line, "--env ALLOW_REGISTRATION=false") || strings.Contains(line, "ALLOW_REGISTRATION=true") {
		t.Errorf("registration environment: %s", line)
	}
}

// recoveryRig runs the public containers.recover operation with a stateful
// database. count is the number of accounts mongosh reports while it runs.
func recoveryRig(t *testing.T, step, count string, cancelled ...bool) (*engineFake, *bool, *[]string, *result) {
	t.Helper()
	f := newEngineFake(t)
	f.write("etc/passwd", "root:x:0:0::/root:/bin/bash\n"+engineUser+":x:998:998:c:"+engineHome+":/usr/sbin/nologin\n")
	running := false
	calls := []string{}
	f.h.pause = time.Millisecond
	f.h.userRun = func(_, _ uint32) func(context.Context, string, []string) ([]byte, int, error) {
		return func(ctx context.Context, _ string, args []string) ([]byte, int, error) {
			if ctx.Err() != nil {
				t.Errorf("recovery inherited the cancelled context: %v", args)
				return nil, -1, ctx.Err()
			}
			calls = append(calls, strings.Join(args, " "))
			switch args[0] {
			case "ps":
				return []byte("[]"), 0, nil
			case "inspect":
				if running {
					return []byte("true\n"), 0, nil
				}
				return []byte("false\n"), 0, nil
			case "start":
				running = true
				return nil, 0, nil
			case "stop":
				running = false
				return nil, 0, nil
			case "exec":
				if !running {
					t.Errorf("mongosh ran in the stopped database: %v", args)
					return nil, 1, nil
				}
				return []byte(count + "\n"), 0, nil
			}
			return nil, 0, nil
		}
	}
	old := "docker.io/librechat/librechat@sha256:" + strings.Repeat("1", 64)
	newImage := "docker.io/librechat/librechat@sha256:" + strings.Repeat("2", 64)
	r := updateRecord{Step: step, Port: 8090, LogMB: 5, Folder: "/srv/oarfish-apps/librechat", Old: old, New: newImage}
	if err := f.h.writeRecord("librechat", r); err != nil {
		t.Fatal(err)
	}
	res := &result{}
	if len(cancelled) > 0 && cancelled[0] {
		as, ok := f.h.asEngine()
		if !ok {
			t.Fatal("the engine user is missing")
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		refusal := as.recoverUpdates(ctx)
		res.Refusal = &refusal
	} else {
		runContainers(f.h, request{Op: opContainersRecover, Engine: engineRef}, res)
	}
	return f, &running, &calls, res
}

func TestLibreChatRecoveryRequiresAccount(t *testing.T) {
	f, running, calls, res := recoveryRig(t, stepRunning, "0")
	if res.Refusal == nil || *res.Refusal != refusalAccountRequired {
		t.Fatalf("refusal %v, calls: %v", res.Refusal, *calls)
	}
	if *running {
		t.Error("the database was left running after the refusal")
	}
	if r, _ := f.h.readRecord("librechat"); r == nil || r.Step != stepRunning {
		t.Errorf("the interrupted record changed: %+v", r)
	}
	joined := strings.Join(*calls, "\n")
	for _, change := range []string{"rm ", "pull ", "run ", "unshare "} {
		if strings.Contains(joined, change) {
			t.Errorf("recovery changed something before refusing: %v", *calls)
		}
	}
	if !slices.Contains(*calls, "start "+librechatDBContainer) || !slices.Contains(*calls, "stop "+librechatDBContainer) {
		t.Errorf("the stopped database was not restored around the check: %v", *calls)
	}
}

func TestLibreChatCopyingRecoveryRequiresAccount(t *testing.T) {
	f, running, calls, res := recoveryRig(t, stepCopying, "0")
	if res.Refusal == nil || *res.Refusal != refusalAccountRequired {
		t.Fatalf("refusal %v, calls: %v", res.Refusal, *calls)
	}
	if *running {
		t.Error("the database was left running after the refusal")
	}
	if r, _ := f.h.readRecord("librechat"); r == nil || r.Step != stepCopying {
		t.Errorf("the copying record changed before the refusal: %+v", r)
	}
	joined := strings.Join(*calls, "\n")
	for _, change := range []string{"rm ", "pull ", "run ", "unshare ", "update --restart"} {
		if strings.Contains(joined, change) {
			t.Errorf("copying recovery changed something before refusing: %v", *calls)
		}
	}
}

func TestLibreChatCopyingRecoveryWithAccountAfterCancellation(t *testing.T) {
	f, running, calls, res := recoveryRig(t, stepCopying, "1", true)
	if res.Refusal == nil || *res.Refusal != refusalNone {
		t.Fatalf("refusal %v, calls: %v", res.Refusal, *calls)
	}
	if !*running {
		t.Error("the old version did not restart the database")
	}
	if r, _ := f.h.readRecord("librechat"); r != nil {
		t.Errorf("the finished copying recovery left its record: %+v", r)
	}
}

func TestLibreChatRecoveryWithAccount(t *testing.T) {
	f, running, calls, res := recoveryRig(t, stepRunning, "1")
	if res.Refusal == nil || *res.Refusal != refusalNone {
		t.Fatalf("refusal %v, calls: %v", res.Refusal, *calls)
	}
	if !*running {
		t.Error("the old version did not restart the database")
	}
	if r, _ := f.h.readRecord("librechat"); r != nil {
		t.Errorf("the finished recovery left its record: %+v", r)
	}
	start := slices.Index(*calls, "start "+librechatDBContainer)
	exec := slices.IndexFunc(*calls, func(call string) bool { return strings.HasPrefix(call, "exec ") })
	if start < 0 || exec < 0 || exec < start {
		t.Errorf("the account was not checked after starting the database: %v", *calls)
	}
}
