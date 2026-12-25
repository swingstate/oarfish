package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
