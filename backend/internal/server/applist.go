package server

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// AppList is "Nach App-Updates suchen" (ADR 0023 A3): the service downloads the
// list and the root side verifies it. No grant: only a list the owner signed,
// never an older one, is taken.
type AppList struct {
	Fetch  interface{ FetchAppList(context.Context) error }
	Broker interface {
		AppListAccept(ctx context.Context, cid string) (brokerclient.Code, int)
	}
	NewID func() string
	// Dir keeps the time of the last check that worked; "" keeps none.
	Dir string
	// Now is replaced by tests.
	Now func() time.Time

	mu    sync.Mutex
	tried time.Time
}

// The file holds one line: the time of the last check that worked.
const appCheckedFile = "apps-checked"

// appCheckEvery: how often Oarfish looks for a new list by itself.
const appCheckEvery = 24 * time.Hour

func (l *AppList) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// checked is the time of the last check that worked, or "".
func (l *AppList) checked() string {
	if l.Dir == "" {
		return ""
	}
	r, err := os.Open(filepath.Join(l.Dir, appCheckedFile))
	if err != nil {
		return ""
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, 64))
	t, perr := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	if err != nil || perr != nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// due says whether a day has passed since the last try and the last success.
// A time in the future, after a wrong clock, does not hold it back.
func (l *AppList) due() bool {
	l.mu.Lock()
	last := l.tried
	l.mu.Unlock()
	if t, err := time.Parse(time.RFC3339, l.checked()); err == nil && t.After(last) {
		last = t
	}
	since := l.now().Sub(last)
	return since >= appCheckEvery || since < -appCheckEvery
}

// WithAppList enables POST /api/v1/apps/check. Without it the route answers 503.
func WithAppList(l *AppList) Option { return func(c *config) { c.appList = l } }

type appListAPI struct{ l *AppList }

// appListErrors are the answers of the route that are no success.
var appListErrors = map[brokerclient.Code]struct {
	status  int
	message string
}{
	brokerclient.CodeAppListMissing:   {http.StatusBadGateway, "The app list could not be downloaded."},
	brokerclient.CodeAppListInvalid:   {http.StatusUnprocessableEntity, "The downloaded app list is not valid."},
	brokerclient.CodeAppListSignature: {http.StatusUnprocessableEntity, "The signature of the app list is not accepted."},
	brokerclient.CodeAppListOld:       {http.StatusConflict, "The downloaded app list is older than the one in use."},
	brokerclient.CodeAppListConflict:  {http.StatusConflict, "The downloaded app list differs from the one in use under the same number."},
	brokerclient.CodeBusy:             {http.StatusConflict, "Oarfish is busy with another task."},
	brokerclient.CodeRateLimited:      {http.StatusTooManyRequests, "The app list was checked too often."},
}

// Check downloads the list and lets the root side accept it, and keeps the
// bookkeeping (tried, apps-checked). It is the body of POST /api/v1/apps/check
// and the app list job of the plugin monitor (ADR 0031 M2, ORB-MON-005); the
// scheduler calls the same method as the route. at is the time of the check.
func (l *AppList) Check(ctx context.Context) (code brokerclient.Code, wait int, at string) {
	l.mu.Lock()
	l.tried = l.now()
	l.mu.Unlock()
	code, wait = brokerclient.CodeAppListMissing, 0
	if l.Fetch.FetchAppList(ctx) == nil {
		code, wait = l.Broker.AppListAccept(ctx, l.NewID())
	}
	// An older download also says that there is nothing newer.
	at = l.now().UTC().Format(time.RFC3339)
	if l.Dir != "" && (code == brokerclient.CodeSuccess || code == brokerclient.CodeAppListOld) {
		// Without the file the page only shows no date.
		_ = securefile.WriteAtomic(filepath.Join(l.Dir, appCheckedFile), []byte(at+"\n"))
	}
	return code, wait, at
}

func (a *appListAPI) check(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	unavailable := func() {
		writeError(w, r, http.StatusServiceUnavailable, apiError{Code: "app_list_unavailable",
			Message: "The app list cannot be checked here.", Recovery: "Update Oarfish, then try again."})
	}
	if a.l == nil {
		unavailable()
		return
	}
	if !decodeOptionalBody(w, r, &struct{}{}) {
		return
	}
	code, wait, at := a.l.Check(r.Context())
	if code == brokerclient.CodeSuccess {
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "checked_at": at})
		return
	}
	e, ok := appListErrors[code]
	if !ok {
		unavailable()
		return
	}
	ae := apiError{Code: string(code), Message: e.message, Recovery: "Try again later."}
	if code == brokerclient.CodeRateLimited {
		ae.RetryAfterSeconds = retryAfter(w, time.Duration(wait)*time.Second)
	}
	writeError(w, r, e.status, ae)
}
