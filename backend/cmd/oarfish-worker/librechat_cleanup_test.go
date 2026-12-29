package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

const testLibreChatSetupToken = "0123456789abcdef0123456789abcdef"

type fakeLibreChatContainer struct {
	id, name, token string
}

func fakeLibreChatRow(id, name, token string) fakeLibreChatContainer {
	return fakeLibreChatContainer{id: strings.Repeat(id, 64), name: name, token: token}
}

func fakeLibreChatID(name string) string {
	switch name {
	case "oarfish-librechat":
		return strings.Repeat("a", 64)
	case "oarfish-librechat-db":
		return strings.Repeat("d", 64)
	default:
		return ""
	}
}

func fakeLibreChatPS(rows ...fakeLibreChatContainer) string {
	type wireRow struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		Labels map[string]string `json:"Labels"`
	}
	out := make([]wireRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, wireRow{ID: row.id, Names: []string{row.name}, Labels: map[string]string{librechatSetupLabel: row.token}})
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func TestUndoLibreChatUsesFreshContextAndVerifies(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	app := fakeLibreChatRow("a", "oarfish-librechat", testLibreChatSetupToken)
	db := fakeLibreChatRow("d", "oarfish-librechat-db", testLibreChatSetupToken)
	var calls []string
	ps := 0
	h := packageHost{run: func(ctx context.Context, _ string, args []string) ([]byte, int, error) {
		if ctx.Err() != nil {
			t.Error("the cleanup inherited the cancelled context")
		}
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "ps" {
			ps++
			if ps == 1 {
				return []byte(fakeLibreChatPS(app, db)), 0, nil
			}
			return []byte(fakeLibreChatPS()), 0, nil
		}
		return nil, 0, nil
	}}
	if got := h.undoLibreChat(ctx, refusalUpdateFailed, testLibreChatSetupToken); got != refusalUpdateFailed {
		t.Fatalf("got %q, calls: %v", got, calls)
	}
	for _, row := range []fakeLibreChatContainer{app, db} {
		if !slices.Contains(calls, "rm --force --ignore --volumes "+row.id) {
			t.Errorf("not removed by ID: %s", row.name)
		}
	}
	if ps != 2 {
		t.Errorf("the raw container list was not checked before and after removal: %v", calls)
	}
}

func TestUndoLibreChatFailsWhenContainerRemains(t *testing.T) {
	db := fakeLibreChatRow("d", "oarfish-librechat-db", testLibreChatSetupToken)
	h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		if args[0] == "ps" {
			return []byte(fakeLibreChatPS(db)), 0, nil
		}
		return nil, 0, nil
	}}
	if got := h.undoLibreChat(context.Background(), refusalUpdateFailed, testLibreChatSetupToken); got != refusalEngineFailed {
		t.Fatalf("got %q", got)
	}
}

func TestUndoLibreChatFailsWhenRemovalFails(t *testing.T) {
	app := fakeLibreChatRow("a", "oarfish-librechat", testLibreChatSetupToken)
	db := fakeLibreChatRow("d", "oarfish-librechat-db", testLibreChatSetupToken)
	var calls []string
	ps := 0
	h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "ps" {
			ps++
			if ps == 1 {
				return []byte(fakeLibreChatPS(app, db)), 0, nil
			}
			return []byte(fakeLibreChatPS()), 0, nil
		}
		if args[0] == "rm" && args[len(args)-1] == app.id {
			return nil, 1, nil
		}
		return nil, 0, nil
	}}
	if got := h.undoLibreChat(context.Background(), refusalUpdateFailed, testLibreChatSetupToken); got != refusalEngineFailed {
		t.Fatalf("got %q", got)
	}
	for _, row := range []fakeLibreChatContainer{app, db} {
		if !slices.Contains(calls, "rm --force --ignore --volumes "+row.id) {
			t.Errorf("removal not attempted after another failed: %s", row.name)
		}
	}
}

func TestUndoLibreChatKeepsForeignContainers(t *testing.T) {
	app := fakeLibreChatRow("a", "oarfish-librechat", testLibreChatSetupToken)
	foreign := fakeLibreChatRow("f", "oarfish-librechat-db", strings.Repeat("e", 32))
	var calls []string
	ps := 0
	h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "ps" {
			ps++
			if ps == 1 {
				return []byte(fakeLibreChatPS(app, foreign)), 0, nil
			}
			return []byte(fakeLibreChatPS(foreign)), 0, nil
		}
		return nil, 0, nil
	}}
	if got := h.undoLibreChat(context.Background(), refusalUpdateFailed, testLibreChatSetupToken); got != refusalUpdateFailed {
		t.Fatalf("got %q, calls: %v", got, calls)
	}
	if !slices.Contains(calls, "rm --force --ignore --volumes "+app.id) {
		t.Errorf("the container of this attempt was not removed: %v", calls)
	}
	if slices.Contains(calls, "rm --force --ignore --volumes "+foreign.id) || slices.Contains(calls, "rm --force --ignore --volumes "+foreign.name) {
		t.Errorf("the foreign database was removed: %v", calls)
	}
}

func TestUndoLibreChatDoesNotRemoveAReplacement(t *testing.T) {
	owned := fakeLibreChatRow("a", "oarfish-librechat", testLibreChatSetupToken)
	replacement := fakeLibreChatRow("b", "oarfish-librechat", strings.Repeat("e", 32))
	var calls []string
	ps := 0
	h := packageHost{run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
		calls = append(calls, strings.Join(args, " "))
		if args[0] == "ps" {
			ps++
			if ps == 1 {
				return []byte(fakeLibreChatPS(owned)), 0, nil
			}
			return []byte(fakeLibreChatPS(replacement)), 0, nil
		}
		return nil, 0, nil
	}}
	if got := h.undoLibreChat(context.Background(), refusalUpdateFailed, testLibreChatSetupToken); got != refusalUpdateFailed {
		t.Fatalf("got %q, calls: %v", got, calls)
	}
	if !slices.Contains(calls, "rm --force --ignore --volumes "+owned.id) || slices.Contains(calls, "rm --force --ignore --volumes "+replacement.id) {
		t.Errorf("removal did not stay with the owned ID: %v", calls)
	}
}

func TestUndoLibreChatHasBoundedCleanup(t *testing.T) {
	saved := librechatCleanupTimeout
	librechatCleanupTimeout = 10 * time.Millisecond
	t.Cleanup(func() { librechatCleanupTimeout = saved })
	h := packageHost{run: func(ctx context.Context, _ string, _ []string) ([]byte, int, error) {
		<-ctx.Done()
		return nil, -1, ctx.Err()
	}}
	start := time.Now()
	if got := h.undoLibreChat(context.Background(), refusalUpdateFailed, testLibreChatSetupToken); got != refusalEngineFailed {
		t.Fatalf("got %q", got)
	}
	if time.Since(start) > time.Second {
		t.Error("the cleanup was not bounded")
	}
}
