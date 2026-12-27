package server

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
)

// The account page: who is signed in, from where, and what happened lately.

const recentActivity = 8

type accountSession struct {
	ID       string `json:"id"`
	Current  bool   `json:"current"`
	Client   string `json:"client"`
	Via      string `json:"via"`
	Created  string `json:"created_at"`
	LastSeen string `json:"last_seen_at"`
}

type accountView struct {
	SchemaVersion int    `json:"schema_version"`
	Username      string `json:"username"`
	DisplayName   string `json:"display_name"`
	StartFolder   string `json:"start_folder"`
	// AdminMinutes is how long the administration mode lasts; AdminChoice says
	// whether the installed components let the person choose it.
	AdminMinutes int              `json:"admin_minutes"`
	AdminChoice  bool             `json:"admin_choice"`
	CreatedAt    string           `json:"created_at"`
	Sessions     []accountSession `json:"sessions"`
	Activity     []audit.Record   `json:"activity"`
}

// shownActions are the entries of the audit log the page lists: what a person
// did. Reading, plugin internals and rejected requests stay out.
var shownActions = map[audit.Action]bool{
	audit.SetupCompleted: true, audit.LoginSucceeded: true, audit.LoginFailed: true, audit.Logout: true,
	audit.PasswordChanged: true, audit.PasswordChangeFailed: true,
	audit.MFAEnabled: true, audit.MFADisabled: true, audit.MFARecoveryCodesReplaced: true, audit.MFARecoveryCodeUsed: true, audit.MFAFailed: true, audit.MFABrowserTrusted: true, audit.MFABrowserUntrusted: true, audit.ProfileChanged: true, audit.SessionEnded: true,
	audit.AdminOpened: true, audit.AdminFailed: true, audit.ServiceStart: true, audit.ServiceStop: true,
	audit.ServiceRestart: true, audit.SystemReboot: true, audit.SystemPoweroff: true, audit.SettingChanged: true,
	audit.UpdateStarted: true, audit.AccountUserLinked: true, audit.AccountUserCreated: true, audit.AccountUserUnlinked: true,
	audit.SSHKeyAdded: true, audit.SSHKeyRemoved: true,
}

// clientName reduces the User-Agent to browser and system, from a closed set.
func clientName(ua string) string {
	first := func(pairs ...[2]string) string {
		for _, p := range pairs {
			if strings.Contains(ua, p[0]) {
				return p[1]
			}
		}
		return ""
	}
	browser := first([2]string{"Edg/", "Edge"}, [2]string{"Firefox/", "Firefox"}, [2]string{"Chrome/", "Chrome"}, [2]string{"Safari/", "Safari"})
	system := first([2]string{"iPhone", "iPhone"}, [2]string{"iPad", "iPad"}, [2]string{"Android", "Android"},
		[2]string{"Mac OS X", "Mac"}, [2]string{"Windows", "Windows"}, [2]string{"Linux", "Linux"})
	return strings.Trim(browser+" · "+system, " ·")
}

// viaName says which way a request came in.
func viaName(r *http.Request) string {
	switch {
	case fromTailnet(r):
		return "tailnet"
	case lanOf(r) != nil:
		return "lan"
	}
	return "local"
}

func (a *authAPI) accountOf(ctx context.Context, s *auth.Session) accountView {
	p := a.cfg.auth.Profile()
	v := accountView{SchemaVersion: 1, Username: s.Username, DisplayName: p.DisplayName, StartFolder: p.StartFolder,
		AdminMinutes: p.AdminLasts(), AdminChoice: a.cfg.admin != nil && a.cfg.admin.Choosable(ctx),
		CreatedAt: a.cfg.auth.CreatedAt(), Sessions: []accountSession{}, Activity: []audit.Record{}}
	for _, i := range a.cfg.auth.Sessions().List() {
		v.Sessions = append(v.Sessions, accountSession{ID: i.ID, Current: i.ID == s.ID, Client: i.Client, Via: i.Via,
			Created: i.Created.UTC().Format(time.RFC3339), LastSeen: i.LastSeen.UTC().Format(time.RFC3339)})
	}
	if a.cfg.audit != nil {
		v.Activity = a.cfg.audit.Recent(recentActivity, func(x audit.Action) bool { return shownActions[x] })
	}
	return v
}

func (a *authAPI) account(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	writeJSON(w, http.StatusOK, a.accountOf(r.Context(), s))
}

func (a *authAPI) changeProfile(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		DisplayName *string `json:"display_name"`
		StartFolder *string `json:"start_folder"`
		// AdminMinutes needs the open administration mode, so that a session
		// alone cannot make the next one last longer.
		AdminMinutes *int `json:"admin_minutes"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	if body.AdminMinutes != nil {
		if _, ok := a.grant(w, r, s); !ok {
			return
		}
	}
	p := a.cfg.auth.Profile()
	if body.DisplayName != nil {
		p.DisplayName = *body.DisplayName
	}
	if body.StartFolder != nil {
		p.StartFolder = *body.StartFolder
	}
	if body.AdminMinutes != nil {
		if *body.AdminMinutes == 0 {
			writeError(w, r, http.StatusBadRequest, errInvalidRequest)
			return
		}
		p.AdminMinutes = *body.AdminMinutes
	}
	if err := a.cfg.auth.SetProfile(p); err != nil {
		if errors.Is(err, auth.ErrInvalidProfile) {
			writeError(w, r, http.StatusBadRequest, errInvalidRequest)
			return
		}
		a.accountError(w, r, audit.ProfileChanged, audit.TargetAccount, s.Username, err)
		return
	}
	a.record(r, s.Username, audit.ProfileChanged, audit.TargetAccount, audit.Success)
	writeJSON(w, http.StatusOK, a.accountOf(r.Context(), s))
}

// endSessions signs other browsers out: one by its ID, or all of them. The own
// session ends by logout only.
func (a *authAPI) endSessions(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	var body struct {
		ID     string `json:"id"`
		Others bool   `json:"others"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	switch {
	case body.Others && body.ID == "":
		a.cfg.auth.Sessions().DeleteOthers(s)
	case !body.Others && body.ID != "" && body.ID != s.ID:
		a.cfg.auth.Sessions().EndByID(body.ID) // already gone is fine
	default:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	a.record(r, s.Username, audit.SessionEnded, audit.TargetAccount, audit.Success)
	writeJSON(w, http.StatusOK, a.accountOf(r.Context(), s))
}
