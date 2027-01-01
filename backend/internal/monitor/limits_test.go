package monitor

import (
	"testing"

	"github.com/swingstate/oarfish/backend/internal/metrics"
)

func TestLimitsAreBounded(t *testing.T) {
	if !metrics.DefaultThresholds().Valid() {
		t.Fatal("the defaults must be valid")
	}
	for _, bad := range []metrics.Thresholds{
		{},
		{TempRelevant: 70, TempCritical: 70, StorageRelevant: 85, StorageCritical: 95},
		{TempRelevant: 70, TempCritical: 120, StorageRelevant: 85, StorageCritical: 95},
		{TempRelevant: 70, TempCritical: 80, StorageRelevant: 95, StorageCritical: 95},
		{TempRelevant: 70, TempCritical: 80, StorageRelevant: 85, StorageCritical: 100},
		{TempRelevant: 10, TempCritical: 80, StorageRelevant: 85, StorageCritical: 95},
	} {
		if bad.Valid() {
			t.Errorf("%+v must be refused", bad)
		}
	}
}

func TestSetLimitsReachTheAlerts(t *testing.T) {
	full := metrics.Snapshot{Storage: []metrics.Storage{{MountPoint: "/", UsedPercent: 70}}}
	set := metrics.Thresholds{TempRelevant: 60, TempCritical: 75, StorageRelevant: 60, StorageCritical: 90}
	if n := len(metrics.Evaluate(full, metrics.AlertContext{})); n != 0 {
		t.Fatalf("default limits: %d alerts", n)
	}
	got := metrics.Evaluate(full, metrics.AlertContext{Thresholds: &set})
	if len(got) != 1 || got[0].Level != metrics.LevelRelevant {
		t.Fatalf("set limits: %+v", got)
	}
}
