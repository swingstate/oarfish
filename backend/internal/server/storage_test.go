package server

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/clock"
)

type fakeStorage struct {
	mu       sync.Mutex
	away     bool
	old      bool
	code     brokerclient.Code // of a change
	lookCode brokerclient.Code
	changes  []brokerclient.StorageRequest
	health   []brokerclient.StorageHealth
	statuses int
	healths  int
	asked    int
	op       brokerclient.Operation
	opCode   brokerclient.Code
}

func (f *fakeStorage) Available() bool { return !f.away }
func (f *fakeStorage) Status(context.Context, string) (brokerclient.Status, brokerclient.Code) {
	f.statuses++
	if f.old {
		return brokerclient.Status{Operations: []string{"status"}}, brokerclient.CodeSuccess
	}
	return brokerclient.Status{Operations: []string{brokerclient.OpStorageDrives}}, brokerclient.CodeSuccess
}
func (f *fakeStorage) StorageDrives(context.Context, string) (brokerclient.StorageList, brokerclient.Code) {
	if f.lookCode != "" {
		return brokerclient.StorageList{}, f.lookCode
	}
	return brokerclient.StorageList{Drives: []brokerclient.StorageDrive{{ID: strings.Repeat("a", 32), Name: "nvme0n1", Model: "Test Drive", State: "empty"}}, Arrays: []brokerclient.StorageArray{}}, brokerclient.CodeSuccess
}
func (f *fakeStorage) StorageHealth(context.Context, string) ([]brokerclient.StorageHealth, brokerclient.Code) {
	f.healths++
	return f.health, brokerclient.CodeSuccess
}
func (f *fakeStorage) StorageChange(_ context.Context, q brokerclient.StorageRequest, _, _ string) (brokerclient.Code, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes = append(f.changes, q)
	if f.code == brokerclient.CodeRateLimited {
		return f.code, 90
	}
	return f.code, 0
}
func (f *fakeStorage) OperationStatus(context.Context, string, string) (brokerclient.Operation, brokerclient.Code) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	return f.op, f.opCode
}

func storageFixture(t *testing.T, fake *fakeStorage) (*accessFixture, session, *StorageManager, *time.Time) {
	t.Helper()
	f := newAccessFixture(t, clock.System())
	f.admin = &fakeAdmin{}
	now := time.Now()
	m := NewStorageManager(StorageConfig{Broker: fake, NewID: func() string { return "0123456789abcdef" }, Now: func() time.Time { return now }})
	f.handler = NewHandler(fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, WithAuth(f.auth.m), WithAudit(f.audit), WithAdmin(f.admin), WithStorage(m),
		func(cfg *config) { cfg.operationPoll = time.Millisecond })
	return f, f.setupViaAPI(), m, &now
}

func TestStorageLook(t *testing.T) {
	fake := &fakeStorage{}
	f, s, _, now := storageFixture(t, fake)
	get := func(path string) req { return req{method: http.MethodGet, path: path, session: &s} }
	for range 2 {
		rec := f.do(get("/api/v1/storage"))
		expect(t, rec, http.StatusOK, "")
		if !strings.Contains(rec.Body.String(), `"reason":"","storage":{"drives":[{"id":"aaaa`) {
			t.Fatalf("%s", rec.Body.String())
		}
	}
	if fake.statuses != 1 {
		t.Errorf("asked the broker for its operations %d times", fake.statuses)
	}
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/storage"}), http.StatusUnauthorized, "unauthenticated")
	fake.lookCode = brokerclient.CodeJobFailed
	expect(t, f.do(get("/api/v1/storage")), http.StatusConflict, "job_failed")

	fake.old = true
	*now = now.Add(time.Minute)
	if rec := f.do(get("/api/v1/storage")); !strings.Contains(rec.Body.String(), `"reason":"needs_component_set","storage":null`) {
		t.Errorf("%s", rec.Body.String())
	}
	fake.away = true
	*now = now.Add(time.Minute)
	if rec := f.do(get("/api/v1/storage")); !strings.Contains(rec.Body.String(), `"reason":"broker_unavailable"`) {
		t.Errorf("%s", rec.Body.String())
	}
}

// The drives are asked at most every ten minutes, and on reload (ST-6a). The
// warning for the Dashboard comes from the last reading.
func TestStorageHealthIsKept(t *testing.T) {
	fake := &fakeStorage{health: []brokerclient.StorageHealth{{Name: "nvme0n1", Warning: true}, {Name: "nvme1n1"}}}
	f, s, m, now := storageFixture(t, fake)
	if w, _ := m.Warnings(); w != nil || fake.healths != 0 {
		t.Fatalf("read without a page: %v", w)
	}
	get := func(q string, want int) {
		t.Helper()
		expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/storage/health" + q, session: &s}), http.StatusOK, "")
		if fake.healths != want {
			t.Errorf("%d readings, want %d", fake.healths, want)
		}
	}
	get("", 1)
	*now = now.Add(9 * time.Minute)
	get("", 1)
	get("?fresh=1", 2)
	*now = now.Add(11 * time.Minute)
	get("", 3)
	if w, at := m.Warnings(); !slices.Equal(w, []string{"nvme0n1"}) || !at.Equal(*now) {
		t.Errorf("%v %v", w, at)
	}
	expect(t, f.do(req{method: http.MethodGet, path: "/api/v1/storage/health?fresh=2", session: &s}), http.StatusBadRequest, "invalid_request")
}

func TestStorageChangeRefusals(t *testing.T) {
	fake := &fakeStorage{code: brokerclient.CodeAccepted, opCode: brokerclient.CodeSuccess}
	f, s, _, _ := storageFixture(t, fake)
	post := func(body string) req {
		return req{method: http.MethodPost, path: "/api/v1/storage/action", body: body, session: &s}
	}
	good := `{"action":"unmount","id":"` + strings.Repeat("a", 32) + `"}`
	f.admin.closed = true
	expect(t, f.do(post(good)), http.StatusForbidden, "admin_required")
	f.admin.closed = false
	r := post(good)
	r.noCSRF = true
	if rec := f.do(r); rec.Code != http.StatusForbidden {
		t.Errorf("without CSRF: %d", rec.Code)
	}
	for _, bad := range []string{`{"action":"drives"}`, `{"action":""}`, `{"action":"format","device":"/dev/sda"}`, `{"action":"format","options":["-F"]}`} {
		expect(t, f.do(post(bad)), http.StatusBadRequest, "invalid_request")
	}
	if len(fake.changes) != 0 {
		t.Fatalf("sent %v", fake.changes)
	}
	for code, status := range map[brokerclient.Code]int{
		brokerclient.CodeDriveSystem: http.StatusConflict, brokerclient.CodeDriveNotEmpty: http.StatusConflict, brokerclient.CodeBusy: http.StatusConflict,
		brokerclient.CodeUnavailable: http.StatusServiceUnavailable, brokerclient.CodeAdminRequired: http.StatusForbidden, brokerclient.CodeBadRequest: http.StatusBadRequest,
	} {
		fake.code = code
		if rec := f.do(post(good)); rec.Code != status {
			t.Errorf("%s: %d %s", code, rec.Code, rec.Body.String())
		}
	}
	fake.code = brokerclient.CodeRateLimited
	rec := f.do(post(good))
	expect(t, rec, http.StatusTooManyRequests, "rate_limited")
	if rec.Header().Get("Retry-After") != "90" {
		t.Errorf("Retry-After %q", rec.Header().Get("Retry-After"))
	}
}

// A change is followed to its end without a page, and the entry carries no name.
func TestStorageChangeIsFollowed(t *testing.T) {
	for result, want := range map[brokerclient.Code]string{brokerclient.CodeSuccess: "storage_formatted", brokerclient.CodeDriveChanged: "storage_failed"} {
		fake := &fakeStorage{code: brokerclient.CodeAccepted, opCode: brokerclient.CodeSuccess, op: brokerclient.Operation{Name: "storage.format", Phase: "formatting", Step: 2, Steps: 2}}
		f, s, m, _ := storageFixture(t, fake)
		body := `{"action":"format","drives":["` + strings.Repeat("a", 32) + `"],"name":"geheim","fs":"ext4","erase":true}`
		expect(t, f.do(req{method: http.MethodPost, path: "/api/v1/storage/action", body: body, session: &s}), http.StatusOK, "")
		id := m.operation()
		if rec := f.do(req{method: http.MethodGet, path: "/api/v1/storage", session: &s}); id == "" || !strings.Contains(rec.Body.String(), `"operation":"`+id+`"`) {
			t.Errorf("the page does not learn of the change: %s", rec.Body.String())
		}
		rec := f.do(req{method: http.MethodGet, path: "/api/v1/storage/operation?operation=" + id, session: &s})
		if !strings.Contains(rec.Body.String(), `"phase":"formatting"`) {
			t.Errorf("%s", rec.Body.String())
		}
		fake.mu.Lock()
		fake.op = brokerclient.Operation{Name: "storage.format", Done: true, Result: result, Step: 2, Steps: 2}
		fake.mu.Unlock()
		for end := time.Now().Add(5 * time.Second); m.operation() != "" && time.Now().Before(end); time.Sleep(time.Millisecond) {
		}
		found := false
		for _, e := range f.auditLines(t) {
			found = found || e["action"] == want && e["target"] == "storage" && e["result"] == string(result)
			for _, v := range e {
				if v == "geheim" {
					t.Error("the name is in the audit log")
				}
			}
		}
		if !found {
			t.Errorf("no %s", want)
		}
	}
}
