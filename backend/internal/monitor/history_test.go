package monitor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Off by default nothing is stored; on, the file is written at most once a day;
// off again deletes it (ORB-MON-017).
func TestHistorySwitch(t *testing.T) {
	r := newRig(t)
	r.Sync(context.Background())
	file := filepath.Join(r.dir, historyFolder, historyFileName)
	step := func(n int) {
		for range n {
			r.clock.Advance(5 * time.Minute)
		}
	}
	step(12)
	if h := r.History(); h.On || len(h.Day) != 0 {
		t.Fatalf("off: %+v", h)
	}
	if err := r.SetHistory(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	writes := 0
	inner := r.Service.cfg.WriteFile
	r.Service.cfg.WriteFile = func(path string, data []byte) error {
		if path == file {
			writes++
		}
		return inner(path, data)
	}
	step(3 * 288)
	if writes < 2 || writes > 3 {
		t.Errorf("writes in three days: %d", writes)
	}
	h := r.History()
	if n := len(h.Day["temp"]); n < 250 || n > 290 {
		t.Errorf("24 h: %d points", n)
	}
	if n := len(h.Month["temp"]); n < 3 || n > 4 || h.Month["disk:/"] == nil || h.Month["power"][0].Value != 0 {
		t.Errorf("month: %+v", h.Month)
	}
	r.Close()
	if _, err := os.Stat(file); err != nil {
		t.Fatal("an orderly stop writes the day", err)
	}
	r.restart(t)
	r.Sync(context.Background())
	if h := r.History(); len(h.Month["temp"]) < 3 || len(h.Day["temp"]) != 0 {
		t.Errorf("after a restart: %d days, %d points", len(h.Month["temp"]), len(h.Day["temp"]))
	}
	if err := r.SetHistory(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("off keeps the file: %v", err)
	}
}

func TestHistoryBoundsAndBadFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, historyFileName), []byte(`{"schema":9}`), 0o600)
	var h history
	h.load(dir)
	if len(h.days) != 0 {
		t.Fatal("a bad file is not empty")
	}
	start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)
	for i := range 45 {
		at := start.AddDate(0, 0, i)
		h.roll(at)
		h.add("temp", at, 50)
	}
	h.close()
	if len(h.days) != historyDays {
		t.Errorf("%d days", len(h.days))
	}
}

// No estimate from six values, none while the level stands or falls
// (ORB-MON-018).
func TestFullInDays(t *testing.T) {
	series := func(n int, from, step float64) ([]string, []float64) {
		var d []string
		var v []float64
		for i := range n {
			d = append(d, time.Date(2027, 1, 1+i, 0, 0, 0, 0, time.UTC).Format(dayLayout))
			v = append(v, from+step*float64(i))
		}
		return d, v
	}
	if _, ok := fullInDays(series(6, 50, 1)); ok {
		t.Error("six values")
	}
	if _, ok := fullInDays(series(10, 50, 0)); ok {
		t.Error("same level")
	}
	if _, ok := fullInDays(series(10, 50, -1)); ok {
		t.Error("falling")
	}
	if n, ok := fullInDays(series(7, 80, 1)); !ok || n != 14 {
		t.Errorf("rising: %d %v", n, ok)
	}
}
