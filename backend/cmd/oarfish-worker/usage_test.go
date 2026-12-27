package main

import (
	"context"
	"strings"
	"testing"
)

func TestUsage(t *testing.T) {
	app, part := strings.Repeat("a", 64), strings.Repeat("b", 64)
	out := []byte(`[{"id":"` + app + `","cpu_percent":"1.60%","mem_usage":"2.048MB / 4.1GB"},` +
		`{"id":"` + part + `","cpu_percent":"--","mem_usage":"1.024kB / 4.1GB"}]`)
	h := packageHost{run: func(context.Context, string, []string) ([]byte, int, error) { return out, 0, nil }}
	rows := []containerRow{{ID: app, PartID: part}, {ID: strings.Repeat("c", 64)}}
	h.addUsage(context.Background(), rows)
	if rows[0].MemoryKiB != 2001 || rows[0].CPUPercent != 2 || rows[1].MemoryKiB != 0 {
		t.Errorf("%+v", rows)
	}
	if len(parseStats([]byte("not json"))) != 0 || kib("x MB") != 0 || kib("") != 0 {
		t.Error("another form counts as nothing")
	}
}
