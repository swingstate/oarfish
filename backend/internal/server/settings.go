package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/lanset"
)

// The settings API (ADR 0012 N8, TR1c-3): GET /api/v1/settings shows the LAN
// setting, the change that waits and the notice of one that was taken back;
// POST /api/v1/settings changes it (set lan on or off, or a new certificate);
// POST /api/v1/settings/confirm keeps the change; DELETE /api/v1/settings/notice
// removes the notice. The page that uses it is SET1. A change of the network side
// needs a signed-in session with the administration mode, the CSRF layers of
// every state-changing route and a strict JSON body. The switch of the update
// notice (D-C119) is no root action and needs no administration mode.

// SettingsSchemaVersion is the schema of the answers of /api/v1/settings.
const SettingsSchemaVersion = 1

// SettingsControl is what the routes need of the setting (*lanset.Controller).
type SettingsControl interface {
	State() lanset.State
	SetLAN(w lanset.Who, on bool) error
	NewCertificate(w lanset.Who) error
	Confirm(w lanset.Who) error
	DismissNotice() error
	SetUpdateNotice(w lanset.Who, on bool) error
}

var _ SettingsControl = (*lanset.Controller)(nil)

// WithSettings enables the settings routes. Without it they answer
// settings_unavailable.
func WithSettings(c SettingsControl) Option { return func(cfg *config) { cfg.settings = c } }

// LANInfo is what the settings page shows about the LAN listeners: the addresses
// with an open listener and the two fingerprints of ADR 0012 N3 (64 lower-case
// hex digits). All empty while LAN access is off.
type LANInfo struct {
	Addresses  []string
	CertSHA256 string
	KeySHA256  string
}

// WithLANInfo gives GET /api/v1/settings the addresses and fingerprints.
func WithLANInfo(info func() LANInfo) Option { return func(cfg *config) { cfg.lanInfo = info } }

type settingsAPI struct {
	authAPI
	c SettingsControl
}

type settingsView struct {
	SchemaVersion int    `json:"schema_version"`
	LAN           string `json:"lan"` // on | off
	// FromLAN says that this request arrived over a LAN listener. LAN off is
	// not offered then (LanOffAvailable false), because it could not be
	// confirmed from there.
	FromLAN         bool            `json:"from_lan"`
	LANOffAvailable bool            `json:"lan_off_available"`
	Pending         *pendingView    `json:"pending"`
	Notice          *settingsNotice `json:"notice"`
	// Since SET1, additive.
	Addresses    []string `json:"addresses"`
	CertSHA256   string   `json:"cert_sha256"`
	KeySHA256    string   `json:"key_sha256"`
	UpdateNotice string   `json:"update_notice"` // on | off
}

type pendingView struct {
	Kind             string `json:"kind"` // lan_on | lan_off | certificate
	RemainingSeconds int    `json:"remaining_seconds"`
	WindowSeconds    int    `json:"window_seconds"`
}

type settingsNotice struct {
	Kind string `json:"kind"`
	At   string `json:"at"`
}

func (a *settingsAPI) view(r *http.Request) settingsView {
	st := a.c.State()
	v := settingsView{SchemaVersion: SettingsSchemaVersion, LAN: "off", FromLAN: lanOf(r) != nil}
	if st.LAN {
		v.LAN = "on"
	}
	v.LANOffAvailable = !v.FromLAN
	v.Addresses = []string{}
	if a.cfg.lanInfo != nil && st.LAN {
		info := a.cfg.lanInfo()
		v.Addresses = append(v.Addresses, info.Addresses...)
		v.CertSHA256, v.KeySHA256 = info.CertSHA256, info.KeySHA256
	}
	v.UpdateNotice = "off"
	if st.UpdateNotice {
		v.UpdateNotice = "on"
	}
	if p := st.Pending; p != nil {
		v.Pending = &pendingView{Kind: p.Kind, RemainingSeconds: int((p.Remaining + time.Second - 1) / time.Second), WindowSeconds: int(lanset.Window / time.Second)}
	}
	if n := st.Notice; n != nil {
		v.Notice = &settingsNotice{Kind: n.Kind, At: n.At.UTC().Format(time.RFC3339)}
	}
	return v
}

func (a *settingsAPI) unavailable(w http.ResponseWriter, r *http.Request) bool {
	if a.c != nil {
		return false
	}
	writeError(w, r, http.StatusServiceUnavailable, apiError{
		Code:     "settings_unavailable",
		Message:  "The settings are not available in this build.",
		Recovery: "Restart Oarfish.",
	})
	return true
}

func (a *settingsAPI) get(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, a.view(r))
}

// change answers POST /api/v1/settings. The body is exactly one of
// {"op":"set_lan","lan":"on"|"off"}, {"op":"new_certificate"} and
// {"op":"set_update_notice","update_notice":"on"|"off"}. The order: the body
// (400 invalid_request), the administration mode (403, not for the update
// notice), then the change.
func (a *settingsAPI) change(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	var body struct {
		Op           string  `json:"op"`
		LAN          *string `json:"lan"`
		UpdateNotice *string `json:"update_notice"`
	}
	if !decodeUpdateBody(w, r, &body) {
		return
	}
	var apply func(who lanset.Who) error
	needsAdmin := true
	target := audit.TargetSettingsLAN
	switch {
	case body.Op == "set_update_notice" && body.LAN == nil && body.UpdateNotice != nil && (*body.UpdateNotice == "on" || *body.UpdateNotice == "off"):
		on := *body.UpdateNotice == "on"
		apply = func(who lanset.Who) error { return a.c.SetUpdateNotice(who, on) }
		needsAdmin = false
	case body.UpdateNotice != nil:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	case body.Op == "set_lan" && body.LAN != nil && (*body.LAN == "on" || *body.LAN == "off"):
		on := *body.LAN == "on"
		apply = func(who lanset.Who) error { return a.c.SetLAN(who, on) }
	case body.Op == "new_certificate" && body.LAN == nil:
		apply = a.c.NewCertificate
		target = audit.TargetSettingsCertificate
	default:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	}
	if needsAdmin && !a.admin(w, r, s, audit.SettingChanged, target) {
		return
	}
	if err := apply(a.who(r, s)); err != nil {
		a.refuse(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.view(r))
}

// confirm answers POST /api/v1/settings/confirm (the body is an empty object).
func (a *settingsAPI) confirm(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	var body struct{}
	if !decodeUpdateBody(w, r, &body) {
		return
	}
	target := audit.TargetSettings // nothing waits: no one setting
	if p := a.c.State().Pending; p != nil {
		target = lanset.Target(p.Kind)
	}
	if !a.admin(w, r, s, audit.SettingConfirmed, target) {
		return
	}
	if err := a.c.Confirm(a.who(r, s)); err != nil {
		a.refuse(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.view(r))
}

// dismiss answers DELETE /api/v1/settings/notice. It changes nothing but the
// notice, so it needs no administration mode.
func (a *settingsAPI) dismiss(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	if err := a.c.DismissNotice(); err != nil {
		a.refuse(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.view(r))
}

func (a *settingsAPI) who(r *http.Request, s *auth.Session) lanset.Who {
	return lanset.Who{User: s.Username, CID: correlationID(r), FromLAN: lanOf(r) != nil}
}

// admin checks the administration mode of the session; it audits and answers
// itself when the mode is not open.
func (a *settingsAPI) admin(w http.ResponseWriter, r *http.Request, s *auth.Session, action audit.Action, target audit.Target) bool {
	if a.cfg.admin == nil {
		writeError(w, r, http.StatusServiceUnavailable, errAdminUnavailable)
		return false
	}
	if _, open := a.cfg.admin.Grant(s); !open {
		a.record(r, s.Username, action, target, audit.AdminRequired)
		writeError(w, r, http.StatusForbidden, errAdminRequired)
		return false
	}
	return true
}

func (a *settingsAPI) refuse(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, lanset.ErrPending):
		writeError(w, r, http.StatusConflict, apiError{Code: "change_pending", Message: "Another change waits for its confirmation.", Recovery: "Confirm it, or wait until Oarfish has taken it back."})
	case errors.Is(err, lanset.ErrNothingPending):
		writeError(w, r, http.StatusConflict, apiError{Code: "nothing_pending", Message: "No change waits for a confirmation.", Recovery: "Reload the page."})
	case errors.Is(err, lanset.ErrPathRequired):
		writeError(w, r, http.StatusConflict, apiError{Code: "path_required", Message: "This cannot be done from a session that came over the local network, because it could not be confirmed from there.", Recovery: "Open Oarfish through an SSH tunnel or on the device itself, and try again."})
	case errors.Is(err, lanset.ErrAlreadyInState):
		writeError(w, r, http.StatusConflict, apiError{Code: "already_in_state", Message: "The setting already has this value.", Recovery: "Reload the page."})
	case errors.Is(err, lanset.ErrLANOff):
		writeError(w, r, http.StatusConflict, apiError{Code: "lan_off", Message: "Access from the local network is off, so there is no certificate to replace.", Recovery: "Switch it on first."})
	case errors.Is(err, lanset.ErrStorage):
		writeError(w, r, http.StatusInternalServerError, apiError{Code: "io_error", Message: "The setting could not be written.", Recovery: "Check the storage of the device and try again."})
	default:
		writeError(w, r, http.StatusInternalServerError, apiError{Code: "apply_failed", Message: "The change could not be applied and was not made.", Recovery: "Try again."})
	}
}
