package server

import (
	"context"
	"net/http"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/brokerclient"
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
	code, wait := brokerclient.CodeAppListMissing, 0
	if a.l.Fetch.FetchAppList(r.Context()) == nil {
		code, wait = a.l.Broker.AppListAccept(r.Context(), a.l.NewID())
	}
	if code == brokerclient.CodeSuccess {
		writeJSON(w, http.StatusOK, map[string]any{"schema_version": 1, "checked_at": time.Now().UTC().Format(time.RFC3339)})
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
