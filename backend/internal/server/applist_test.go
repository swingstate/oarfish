package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

type fakeAppList struct {
	fetchErr error
	code     brokerclient.Code
	accepts  int
}

func (f *fakeAppList) FetchAppList(context.Context) error { return f.fetchErr }

func (f *fakeAppList) AppListAccept(context.Context, string) (brokerclient.Code, int) {
	f.accepts++
	return f.code, 7
}

func TestAppListCheck(t *testing.T) {
	f := &fakeAppList{code: brokerclient.CodeSuccess}
	h := signedInHandler(t, WithAppList(&AppList{Fetch: f, Broker: f, NewID: func() string { return "0123456789abcdef" }}))
	post := func() int {
		w := httptest.NewRecorder()
		r := newRequest(http.MethodPost, "/api/v1/apps/check", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(w, r)
		return w.Code
	}
	if got := post(); got != http.StatusOK {
		t.Fatal("success:", got)
	}
	for code, e := range appListErrors {
		f.code = code
		if got := post(); got != e.status {
			t.Errorf("%s: %d", code, got)
		}
	}
	f.code = brokerclient.CodeOperationUnknown
	if got := post(); got != http.StatusServiceUnavailable {
		t.Error("an older broker:", got)
	}
	// Without a download the root side is not asked.
	f.fetchErr, f.accepts = errors.New("x"), 0
	if got := post(); got != http.StatusBadGateway || f.accepts != 0 {
		t.Error("no download:", got, f.accepts)
	}
}

// Oarfish looks by itself at most once a day, also after a check that failed.
func TestAppListDue(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	f := &fakeAppList{code: brokerclient.CodeSuccess}
	l := &AppList{Fetch: f, Broker: f, NewID: func() string { return "0123456789abcdef" }, Dir: t.TempDir(), Now: func() time.Time { return now }}
	if !l.due() || l.checked() != "" {
		t.Fatal("never checked")
	}
	h := signedInHandler(t, WithAppList(l))
	w := httptest.NewRecorder()
	r := newRequest(http.MethodPost, "/api/v1/apps/check", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	if l.due() || l.checked() != "2026-12-27T12:00:00Z" {
		t.Fatal("after a check:", l.due(), l.checked())
	}
	now = now.Add(25 * time.Hour)
	if !l.due() {
		t.Fatal("a day later")
	}
	l.tried = now
	if l.due() {
		t.Error("tried a moment ago")
	}
}
