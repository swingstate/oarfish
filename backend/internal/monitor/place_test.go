package monitor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

type fakePlaces struct {
	mu     sync.Mutex
	set    []Place
	stores int
	code   brokerclient.Code
}

func (f *fakePlaces) MonitorPlaceSet(_ context.Context, drive, folder, _, _ string) brokerclient.Code {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.set = append(f.set, Place{drive, folder})
	return f.code
}

func (f *fakePlaces) MonitorStore(context.Context, string) brokerclient.Code {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stores++
	return brokerclient.CodeSuccess
}

func TestHistoryPlace(t *testing.T) {
	r := newRig(t)
	places := &fakePlaces{code: brokerclient.CodePlaceTaken}
	r.Service.cfg.Places, r.Service.cfg.DriveRoot = places, t.TempDir()
	r.Service.cfg.NewID = func() string { return "0123456789abcdef" }
	r.Sync(context.Background())
	ctx := context.Background()
	if p := r.Page().Place; p != (Place{Folder: historyFolder}) {
		t.Fatalf("default: %+v", p)
	}
	for _, p := range []Place{{Drive: "../x", Folder: "a"}, {Drive: "daten"}, {Folder: "other"}} {
		if err := r.SetPlace(ctx, p, "g"); !errors.Is(err, ErrPlaceInvalid) {
			t.Errorf("%+v: %v", p, err)
		}
	}
	want := Place{Drive: "daten", Folder: historyFolder}
	if err := r.SetPlace(ctx, want, "g"); !errors.Is(err, ErrPlaceTaken) || r.Page().Place.Drive != "" {
		t.Fatalf("refused: %v %+v", err, r.Page().Place)
	}
	// A history on the drive, and none of its own: it is taken over.
	folder := filepath.Join(r.Service.cfg.DriveRoot, "daten", historyFolder)
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, historyFileName), []byte(`{"schema":1,"days":{"2026-12-31":{"temp":51}}}`), 0o644)
	places.code = brokerclient.CodeSuccess
	if err := r.SetPlace(ctx, want, "g"); err != nil || r.Page().Place != want {
		t.Fatalf("set: %v %+v", err, r.Page().Place)
	}
	if err := r.SetHistory(ctx, true); err != nil {
		t.Fatal(err)
	}
	if h := r.History(); len(h.Month["temp"]) == 0 || h.Month["temp"][0].Value != 51 {
		t.Errorf("not taken over: %+v", h.Month)
	}
	// Off: the copy is taken back too.
	if err := r.SetHistory(ctx, false); err != nil {
		t.Fatal(err)
	}
	r.Service.stores.Wait()
	if places.stores == 0 {
		t.Error("the copy was not taken back")
	}
}
