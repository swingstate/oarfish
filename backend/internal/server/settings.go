package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/hostname"
	"github.com/swingstate/oarfish/backend/internal/lanset"
)

// The settings API (ADR 0012 N8, TR1c-3): GET /api/v1/settings shows the LAN
// setting, the change that waits and the notice of one that was taken back;
// POST /api/v1/settings changes it (set lan on or off, a new certificate, and
// since ONB2 a new device name, ADR 0012 A7);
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
	SetOwnCA(w lanset.Who, on bool) error
	NewCertificate(w lanset.Who) error
	Confirm(w lanset.Who) error
	DismissNotice() error
	SetUpdateNotice(w lanset.Who, on bool) error
	SetTailnet(w lanset.Who, on bool) error
	SetHostname(w lanset.Who, name string) error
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
	// CASHA256 is set while the own authority is on (ADR 0012 A9).
	CASHA256 string
}

// WithLANInfo gives GET /api/v1/settings the addresses and fingerprints.
func WithLANInfo(info func() LANInfo) Option { return func(cfg *config) { cfg.lanInfo = info } }

// TailnetInfo is what the settings page shows about access through the
// tailnet (ADR 0012 A6): why it cannot be switched on now ("" when it can),
// and the tailnet addresses with an open listener.
type TailnetInfo struct {
	Reason    string
	Addresses []string
}

// WithTailnetInfo gives GET /api/v1/settings the state of tailnet access.
// Without it the setting is not offered.
func WithTailnetInfo(info func(*http.Request) TailnetInfo) Option {
	return func(cfg *config) { cfg.tailnetInfo = info }
}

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
	// Since ADR 0012 A9, additive: the own certificate authority.
	OwnCA    string `json:"own_ca"` // on | off
	CASHA256 string `json:"ca_sha256"`
	// Since G9.4 (ADR 0012 A6), additive. Tailnet is null in a build or on
	// a device without it.
	Tailnet *tailnetView `json:"tailnet"`
	// Since ONB2 (ADR 0012 A7), additive. Hostname is null in a build without
	// the change of the device name.
	Hostname *hostnameView `json:"hostname"`
}

type tailnetView struct {
	State string `json:"state"` // on | off
	// Reason is why it cannot be switched on now, "" when it can.
	Reason    string   `json:"reason"`
	Addresses []string `json:"addresses"`
	// FromTailnet: this request came over the tailnet; off is not offered
	// then (OffAvailable false).
	FromTailnet  bool `json:"from_tailnet"`
	OffAvailable bool `json:"off_available"`
}

type pendingView struct {
	Kind             string `json:"kind"` // lan_on | lan_off | certificate | tailnet_on | hostname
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
	v.OwnCA = "off"
	if a.cfg.lanInfo != nil && st.LAN {
		info := a.cfg.lanInfo()
		v.Addresses = append(v.Addresses, info.Addresses...)
		v.CertSHA256, v.KeySHA256 = info.CertSHA256, info.KeySHA256
		if info.CASHA256 != "" {
			v.OwnCA, v.CASHA256 = "on", info.CASHA256
		}
	}
	v.UpdateNotice = "off"
	if st.UpdateNotice {
		v.UpdateNotice = "on"
	}
	if a.cfg.tailnetInfo != nil {
		info := a.cfg.tailnetInfo(r)
		tv := &tailnetView{State: "off", Reason: info.Reason, Addresses: []string{}, FromTailnet: fromTailnet(r)}
		if st.Tailnet {
			tv.State = "on"
			tv.Addresses = append(tv.Addresses, info.Addresses...)
		}
		tv.OffAvailable = !tv.FromTailnet
		v.Tailnet = tv
	}
	v.Hostname = a.hostnameView(r)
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
// {"op":"set_lan","lan":"on"|"off"}, {"op":"new_certificate"},
// {"op":"set_own_ca","own_ca":"on"|"off"},
// {"op":"set_update_notice","update_notice":"on"|"off"},
// {"op":"set_tailnet","tailnet":"on"|"off"} and
// {"op":"set_hostname","hostname":"<name>"}. The order: the body (400
// invalid_request), the administration mode (403, not for the update notice),
// for a name its rule (422 hostname_invalid) and a running update (409
// update_running), then the change.
func (a *settingsAPI) change(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	if a.unavailable(w, r) {
		return
	}
	var body struct {
		Op           string  `json:"op"`
		LAN          *string `json:"lan"`
		UpdateNotice *string `json:"update_notice"`
		Tailnet      *string `json:"tailnet"`
		Hostname     *string `json:"hostname"`
		OwnCA        *string `json:"own_ca"`
	}
	if !decodeUpdateBody(w, r, &body) {
		return
	}
	var apply func(who lanset.Who) error
	needsAdmin := true
	target := audit.TargetSettingsLAN
	switch {
	case body.OwnCA != nil:
		if body.Op != "set_own_ca" || (*body.OwnCA != "on" && *body.OwnCA != "off") || body.LAN != nil || body.UpdateNotice != nil || body.Tailnet != nil || body.Hostname != nil {
			writeError(w, r, http.StatusBadRequest, errInvalidRequest)
			return
		}
		on := *body.OwnCA == "on"
		apply = func(who lanset.Who) error { return a.c.SetOwnCA(who, on) }
		target = audit.TargetSettingsCertificate
	case body.Hostname != nil:
		if body.Op != "set_hostname" || body.LAN != nil || body.UpdateNotice != nil || body.Tailnet != nil || a.cfg.deviceName == nil {
			writeError(w, r, http.StatusBadRequest, errInvalidRequest)
			return
		}
		name := *body.Hostname
		apply = func(who lanset.Who) error { return a.c.SetHostname(who, name) }
		target = audit.TargetSettingsHostname
	case body.Op == "set_update_notice" && body.LAN == nil && body.UpdateNotice != nil && (*body.UpdateNotice == "on" || *body.UpdateNotice == "off"):
		on := *body.UpdateNotice == "on"
		apply = func(who lanset.Who) error { return a.c.SetUpdateNotice(who, on) }
		needsAdmin = false
	case body.UpdateNotice != nil:
		writeError(w, r, http.StatusBadRequest, errInvalidRequest)
		return
	case body.Op == "set_tailnet" && body.LAN == nil && body.Tailnet != nil && (*body.Tailnet == "on" || *body.Tailnet == "off") && a.cfg.tailnetInfo != nil:
		on := *body.Tailnet == "on"
		apply = func(who lanset.Who) error { return a.c.SetTailnet(who, on) }
		target = audit.TargetSettingsTailnet
	case body.Tailnet != nil:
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
	who := a.who(r, s)
	if (target == audit.TargetSettingsTailnet || target == audit.TargetSettingsHostname) && a.cfg.admin != nil {
		// Tailnet on brings the shield down, and a new device name is a root
		// operation: the broker checks the grant itself.
		who.Grant, _ = a.cfg.admin.Grant(s)
	}
	if target == audit.TargetSettingsHostname {
		// The name is checked here against the one rule, and again at the
		// root side. The answer and the audit entry never carry it.
		if !hostname.Valid(*body.Hostname) {
			a.record(r, s.Username, audit.SettingChanged, target, audit.Failed)
			writeError(w, r, http.StatusUnprocessableEntity, errHostnameInvalid)
			return
		}
		if a.updateRunning(r) {
			a.record(r, s.Username, audit.SettingChanged, target, audit.Busy)
			writeError(w, r, http.StatusConflict, apiError{Code: "update_running", Message: "An Oarfish update is running.", Recovery: "Change the name after the update."})
			return
		}
	}
	if err := apply(who); err != nil {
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
	return lanset.Who{User: s.Username, CID: correlationID(r), FromLAN: lanOf(r) != nil, FromTailnet: fromTailnet(r)}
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

var errHostnameInvalid = apiError{
	Code:     "hostname_invalid",
	Message:  "This name cannot be used. A name has 1 to 63 characters: lower-case letters, digits and hyphens, no hyphen at the start or the end, and not only digits.",
	Recovery: "Choose another name.",
}

// refuseName answers a change of the device name that was not made.
func (a *settingsAPI) refuseName(w http.ResponseWriter, r *http.Request, e *lanset.NameError) {
	switch e.Code {
	case "hostname_invalid", "bad_request":
		writeError(w, r, http.StatusUnprocessableEntity, errHostnameInvalid)
	case lanset.NameUnavailable:
		writeError(w, r, http.StatusConflict, apiError{Code: "hostname_unavailable", Message: "The name cannot be changed here.", Recovery: "Reload the page; it says why."})
	case "already_in_state":
		writeError(w, r, http.StatusConflict, apiError{Code: "already_in_state", Message: "The device already has this name.", Recovery: "Choose another name."})
	case "admin_required":
		writeError(w, r, http.StatusForbidden, errAdminRequired)
	case "busy", "hostname_pending":
		writeError(w, r, http.StatusConflict, apiError{Code: "busy", Message: "Another change of the name is still running.", Recovery: "Wait a moment and try again."})
	case "rate_limited":
		writeError(w, r, http.StatusTooManyRequests, apiError{Code: "rate_limited", Message: "The name was changed too often.", Recovery: "Wait and try again.", RetryAfterSeconds: e.RetryAfter})
	default:
		writeError(w, r, http.StatusInternalServerError, apiError{Code: "hostname_failed", Message: "The name could not be changed. The device keeps the name it had.", Recovery: "Try again."})
	}
}

func (a *settingsAPI) refuse(w http.ResponseWriter, r *http.Request, err error) {
	var nameErr *lanset.NameError
	if errors.As(err, &nameErr) {
		a.refuseName(w, r, nameErr)
		return
	}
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
	case errors.Is(err, lanset.ErrTailnetOn):
		writeError(w, r, http.StatusConflict, apiError{Code: "tailnet_on", Message: "Access through the tailnet is on, and it needs access from the local network.", Recovery: "Switch access through the tailnet off first."})
	case errors.As(err, new(*lanset.UnavailableError)):
		writeError(w, r, http.StatusConflict, apiError{Code: "tailnet_unavailable", Message: "Access through the tailnet cannot be switched on now.", Recovery: "Reload the page; it says why."})
	case errors.Is(err, lanset.ErrStorage):
		writeError(w, r, http.StatusInternalServerError, apiError{Code: "io_error", Message: "The setting could not be written.", Recovery: "Check the storage of the device and try again."})
	default:
		writeError(w, r, http.StatusInternalServerError, apiError{Code: "apply_failed", Message: "The change could not be applied and was not made.", Recovery: "Try again."})
	}
}
