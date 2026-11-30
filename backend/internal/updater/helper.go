package updater

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"syscall"
	"time"

	"github.com/swingstate/oarfish/backend/internal/relverify"
)

// SocketPath is the socket of the update helper (ADR 0010 U2). The unit's
// RuntimeDirectory is root-owned, so the service cannot replace the socket.
const SocketPath = "/run/oarfish-update/helper.sock"

// The client timeouts of ADR 0010 A11.3 (D-C68): the helper holds its lock
// during the synchronous pre-check of activate for up to 10 s, and stage has a
// request deadline of 180 s.
const (
	TimeoutStatus   = 10 * time.Second
	TimeoutDiscard  = 10 * time.Second
	TimeoutAck      = 10 * time.Second
	TimeoutActivate = 30 * time.Second
	TimeoutStage    = 200 * time.Second

	protocolVersion = 1
	// protocolKeys is the helper protocol of the request keys (TR1a); the
	// other requests are sent with protocolVersion, which every helper of
	// protocol 1 and 2 accepts.
	protocolKeys = 2
	// protocolGrant is the helper protocol whose activate request carries the
	// grant of the administration mode (ADR 0014 S3, TR1b-1). The helper answers
	// with its own highest protocol in "v", so an answer is read for any v from
	// 1 up to this one.
	protocolGrant = 3
	TimeoutKeys   = 10 * time.Second
	maxResponse   = 8 << 10 // U2: at most 8 KiB including the newline
	retryPause    = 200 * time.Millisecond
)

// HelperResult is the last result of the helper (ADR 0010 U8).
type HelperResult struct {
	TransactionID string `json:"transaction_id"`
	To            string `json:"to"`
	From          string `json:"from"`
	Outcome       string `json:"outcome"`
	ReasonCode    string `json:"reason_code"`
	CorrelationID string `json:"correlation_id"`
	FinishedAt    string `json:"finished_at"`
	Acknowledged  bool   `json:"acknowledged"`
	// ComponentsUpdated: the transaction replaced the helper components,
	// whatever the outcome of its release part (ADR 0010 U13 F31, A16).
	ComponentsUpdated bool `json:"components_updated"`
}

// HelperStatus is the answer to `status`, reduced to what the service uses.
type HelperStatus struct {
	ProtocolMin        int           `json:"protocol_min"`
	ProtocolMax        int           `json:"protocol_max"`
	HelperVersion      string        `json:"helper_version"`
	InstalledVersion   string        `json:"installed_version"`
	Phase              string        `json:"phase"`
	StagedVersion      string        `json:"staged_version"`
	PreviousVersion    string        `json:"previous_version"`
	LastResult         *HelperResult `json:"last_result"`
	NeedsAttention     bool          `json:"needs_attention"`
	FreeBytes          uint64        `json:"free_bytes"`
	CooldownVersion    string        `json:"cooldown_version"`
	CooldownRemainingS int64         `json:"cooldown_remaining_s"`
	// StagedDiffers names the files of the staged release that differ from the
	// installed ones, and SocketRestartPending says that a changed socket unit
	// takes effect at the next boot (ADR 0010 A16). Both are additive members of
	// a helper since G6.10 step b; an older helper does not send them.
	StagedDiffers        []string `json:"staged_differs"`
	SocketRestartPending bool     `json:"socket_restart_pending"`
}

// StageInfo is the answer to a successful `stage`. Differs names the files of
// the release that differ from the installed ones (ADR 0010 A15 D6); only names
// of the closed list are kept.
type StageInfo struct {
	Version          string   `json:"version"`
	Commit           string   `json:"commit"`
	ComponentsDiffer bool     `json:"components_differ"`
	Differs          []string `json:"differs"`
	// SetChanges (TR1b-2, additive): the files the staged set adds, removes or
	// changes in mode, by name. Only entries of the form below are kept.
	SetChanges []SetChange `json:"set_changes"`
}

// SetChange is one file the staged component set adds, removes or changes in
// mode compared with the installed set: its name (the pattern of ADR 0013 R1),
// what happens to it (added, removed or mode) and the mode of the new file, or
// of the removed one (0644 or 0755). It is display text for the second
// confirmation and nothing else.
type SetChange struct {
	Name   string `json:"name"`
	Change string `json:"change"`
	Mode   string `json:"mode"`
}

// maxSetChanges bounds the list: a set has at most 16 files, and a change adds
// or removes each of them at most once.
const maxSetChanges = 2 * relverify.MaxSetFiles

// validSetChanges keeps the entries of the exact form (a name of the open set
// form, a change word of the closed list, a mode of the two), each name once,
// at most maxSetChanges, and drops everything else. The list never grows past
// what a set can have, and a name that does not fit the pattern is never shown
// or sent on.
func validSetChanges(in []SetChange) []SetChange {
	out := []SetChange{}
	seen := map[string]bool{}
	for _, c := range in {
		if len(out) >= maxSetChanges {
			break
		}
		if !relverify.ValidSetName(c.Name) || seen[c.Name] {
			continue
		}
		if c.Change != "added" && c.Change != "removed" && c.Change != "mode" {
			continue
		}
		if c.Mode != "0644" && c.Mode != "0755" {
			continue
		}
		seen[c.Name] = true
		out = append(out, c)
	}
	return out
}

// HelperAPI is the five typed requests of ADR 0010 U2. *Helper is the socket
// client; the tests of the job model use a fake.
type HelperAPI interface {
	Status(ctx context.Context) (HelperStatus, *Error)
	Stage(ctx context.Context, version, correlationID string) (StageInfo, *Error)
	Activate(ctx context.Context, version, correlationID string, componentsConfirmed bool, grant string) (transactionID string, err *Error)
	Discard(ctx context.Context, version string) *Error
	Ack(ctx context.Context, transactionID string) *Error
	// Keys asks the helper to verify and store the key material in the cache
	// (protocol 2, ADR 0013 R3, R4).
	Keys(ctx context.Context) (KeysInfo, *Error)
}

// KeysInfo is the answer to keys: the list and roots in effect afterwards.
type KeysInfo struct {
	ListVersion  int  `json:"list_version"`
	RootsVersion int  `json:"roots_version"`
	Stored       bool `json:"stored"`
}

// Helper is the client of the update helper's socket. It sends one request per
// connection, newline-terminated JSON of at most 4 KiB, and reads one bounded
// answer. It retries once when the connection fails with ECONNRESET or ENOENT,
// which is what a restart of the socket looks like (A2, V13).
type Helper struct {
	socket string
	dial   func(ctx context.Context, path string) (net.Conn, error)
	sleep  func(ctx context.Context, d time.Duration) error
}

// NewHelper returns a client of the socket at path.
func NewHelper(path string) *Helper {
	return &Helper{socket: path,
		dial: func(ctx context.Context, p string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", p)
		},
		sleep: sleepCtx,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

var (
	idPattern     = regexp.MustCompile(`^[0-9a-f]{16}$`)
	reasonPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	phaseNames    = map[string]bool{"idle": true, "staging": true, "staged": true, "switching": true, "verifying": true, "committed": true, "rolling_back": true, "rolled_back": true, "rollback_failed": true,
		// The component phases of ADR 0010 U15 rule 4 (G6.10 step b).
		"c_switching": true, "c_switched": true, "c_verified": true, "c_committed": true, "c_rolling_back": true}
	outcomeNames = map[string]bool{"success": true, "rolled_back": true, "components_rolled_back": true, "rollback_failed": true, "aborted": true}
	// The eight compared files of ADR 0010 U5 (A20): the seven of the component
	// set, the broker's three since G7.3a, and oarfish.service.
	componentNames = map[string]bool{"oarfish-update-helper": true, "oarfish-update-helper.socket": true, "oarfish-update-helper.service": true, "oarfish-update-recover.service": true,
		"oarfish-broker": true, "oarfish-broker.socket": true, "oarfish-broker.service": true, "oarfish.service": true}
	helperCodes = map[Code]bool{
		CodeBadRequest: true, CodeBusy: true, CodeNotFound: true, CodeSignatureInvalid: true, CodeChecksumMismatch: true,
		CodeManifestInvalid: true, CodeDowngradeRefused: true, CodeAlreadyInstalled: true, CodeRequirementsNotMet: true,
		CodeHelperTooOld: true, CodeInstallerRequired: true, CodeConfirmationRequired: true, CodeKeyChanged: true,
		CodeUnitRejected: true, CodeComponentsDamaged: true, CodeStageExpired: true, CodeNoSpace: true,
		CodeCurrentUnhealthy: true, CodeCooldown: true, CodeIOError: true, CodeInternal: true,
		CodeKeyListInvalid: true, CodeKeyListOld: true, CodeKeyListConflict: true, CodeKeyRevoked: true,
		CodeKeyScope: true, CodeComponentSetOld: true, CodeAdminRequired: true,
	}
)

// validVersion is the version rule of ADR 0010 U2 (the same as relverify).
func validVersion(s string) bool { _, err := relverify.ParseVersion(s); return err == nil }

type envelope struct {
	V       int      `json:"v"`
	OK      bool     `json:"ok"`
	Error   Code     `json:"error"`
	Differs []string `json:"differs"`
}

// call sends line and decodes the answer into out (when ok). It returns a typed
// error: the helper's own code, unavailable when the socket cannot be reached,
// timeout when the deadline passes, internal for an answer that cannot be used.
func (h *Helper) call(ctx context.Context, timeout time.Duration, line []byte, out any) *Error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var raw []byte
	var err error
	for attempt := 0; ; attempt++ {
		raw, err = h.once(ctx, line)
		if err == nil || attempt > 0 || !(errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ENOENT)) {
			break
		}
		if h.sleep(ctx, retryPause) != nil {
			break
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, context.Canceled):
			return fail(CodeCancelled)
		case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
			return fail(CodeTimeout)
		case errors.Is(err, errBadAnswer):
			return fail(CodeInternal)
		}
		return fail(CodeUnavailable)
	}
	var env envelope
	if json.Unmarshal(raw, &env) != nil || env.V < protocolVersion || env.V > protocolGrant {
		return fail(CodeInternal)
	}
	if !env.OK {
		if !helperCodes[env.Error] {
			return fail(CodeInternal)
		}
		e := fail(env.Error)
		if env.Error == CodeInstallerRequired {
			e.Differs = closedNames(env.Differs)
		}
		return e
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return fail(CodeInternal)
	}
	return nil
}

// isComponentName says whether n may be named in a `differs` list: one of the
// eight files of the closed list of ADR 0010 U2, or a further file of the open
// set form (ADR 0014 S5, TR1b-2 review): catalogue.json or a plain name of the
// pattern oarfish-*. A release that changes only one of those files is a root
// component change like any other and asks for the second confirmation.
func isComponentName(n string) bool { return componentNames[n] || relverify.ValidSetName(n) }

// closedNames keeps the names of the closed list of ADR 0010 U2 and of the open
// set form, each once and in the order given, and drops everything else: what
// the helper names is never passed on unchecked. The confirmation also names
// what a set adds, removes or changes in mode through SetChanges.
func closedNames(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range in {
		if isComponentName(n) && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func (h *Helper) once(ctx context.Context, line []byte) ([]byte, error) {
	conn, err := h.dial(ctx, h.socket)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	// A cancelled context closes the connection, so a blocked read returns.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if _, err := conn.Write(line); err != nil {
		return nil, ctxOr(ctx, err)
	}
	raw, err := io.ReadAll(io.LimitReader(conn, maxResponse+1))
	if err != nil {
		return nil, ctxOr(ctx, err)
	}
	if len(raw) > maxResponse || len(raw) == 0 || raw[len(raw)-1] != '\n' {
		return nil, errBadAnswer
	}
	return bytes.TrimSuffix(raw, []byte("\n")), nil
}

// ctxOr prefers the context's error: a closed connection after a deadline is a
// timeout, not an unreachable helper.
func ctxOr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

var errBadAnswer = errors.New("unusable answer")

func line(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic("updater: " + err.Error()) // plain structs only
	}
	return append(b, '\n')
}

// Status asks for the helper's state. Whatever the helper reports is checked
// against the patterns and closed sets before it is used.
func (h *Helper) Status(ctx context.Context) (HelperStatus, *Error) {
	var st HelperStatus
	if e := h.call(ctx, TimeoutStatus, line(struct {
		V  int    `json:"v"`
		Op string `json:"op"`
	}{protocolVersion, "status"}), &st); e != nil {
		return HelperStatus{}, e
	}
	if !st.valid() {
		return HelperStatus{}, fail(CodeInternal)
	}
	return st, nil
}

func (st *HelperStatus) valid() bool {
	okVer := func(s string) bool { return s == "" || validVersion(s) }
	if !okVer(st.InstalledVersion) || !okVer(st.StagedVersion) || !okVer(st.PreviousVersion) || !okVer(st.CooldownVersion) ||
		!phaseNames[st.Phase] || st.ProtocolMax < st.ProtocolMin || st.ProtocolMin < 0 {
		return false
	}
	if len(st.HelperVersion) > 64 {
		st.HelperVersion = ""
	}
	st.StagedDiffers = closedNames(st.StagedDiffers)
	if r := st.LastResult; r != nil {
		if !idPattern.MatchString(r.TransactionID) || !outcomeNames[r.Outcome] || !(validVersion(r.To) || rebuiltResult(r)) || !okVer(r.From) ||
			!(r.ReasonCode == "" || reasonPattern.MatchString(r.ReasonCode)) || !(r.CorrelationID == "" || idPattern.MatchString(r.CorrelationID)) {
			return false
		}
		if _, err := time.Parse(time.RFC3339, r.FinishedAt); err != nil {
			r.FinishedAt = ""
		}
	}
	return true
}

// rebuiltResult is the one last result without a target version: the result
// that the helper writes when it rebuilds a missing or unreadable state.json
// (ADR 0010 U7): outcome aborted, reason state_rebuilt, neither to nor from.
// The other results of a rebuilt state (P11: components_rolled_back with
// state_unreadable; E5: rollback_failed with known_good_damaged) name the
// component set as to and pass the version rule (A17, F3).
func rebuiltResult(r *HelperResult) bool {
	return r.Outcome == "aborted" && r.ReasonCode == "state_rebuilt" && r.To == "" && r.From == ""
}

// Stage asks the helper to copy and verify the four cached files of version.
func (h *Helper) Stage(ctx context.Context, version, correlationID string) (StageInfo, *Error) {
	var si StageInfo
	if e := h.call(ctx, TimeoutStage, line(struct {
		V             int    `json:"v"`
		Op            string `json:"op"`
		Version       string `json:"version"`
		CorrelationID string `json:"correlation_id"`
	}{protocolVersion, "stage", version, correlationID}), &si); e != nil {
		return StageInfo{}, e
	}
	if si.Version != version {
		return StageInfo{}, fail(CodeInternal)
	}
	if len(si.Commit) > 64 {
		si.Commit = ""
	}
	si.Differs = closedNames(si.Differs)
	si.SetChanges = validSetChanges(si.SetChanges)
	return si, nil
}

// Activate starts the transaction. The helper answers at once with "accepted".
func (h *Helper) Activate(ctx context.Context, version, correlationID string, confirmed bool, grant string) (string, *Error) {
	var r struct {
		Status        string `json:"status"`
		TransactionID string `json:"transaction_id"`
	}
	req := line(struct {
		V             int    `json:"v"`
		Op            string `json:"op"`
		Version       string `json:"version"`
		CorrelationID string `json:"correlation_id"`
		Confirmed     bool   `json:"components_confirmed"`
	}{protocolVersion, "activate", version, correlationID, confirmed})
	if grant != "" {
		// Protocol 3 (ADR 0014 S3): the helper reads the broker's grant file
		// before it starts. The grant is a secret of the session: it is in this
		// one request line and nowhere else.
		req = line(struct {
			V             int    `json:"v"`
			Op            string `json:"op"`
			Version       string `json:"version"`
			CorrelationID string `json:"correlation_id"`
			Confirmed     bool   `json:"components_confirmed"`
			Grant         string `json:"grant"`
		}{protocolGrant, "activate", version, correlationID, confirmed, grant})
	}
	if e := h.call(ctx, TimeoutActivate, req, &r); e != nil {
		return "", e
	}
	if r.Status != "accepted" || !idPattern.MatchString(r.TransactionID) {
		return "", fail(CodeInternal)
	}
	return r.TransactionID, nil
}

// Discard removes a staged release.
func (h *Helper) Discard(ctx context.Context, version string) *Error {
	return h.call(ctx, TimeoutDiscard, line(struct {
		V       int    `json:"v"`
		Op      string `json:"op"`
		Version string `json:"version"`
	}{protocolVersion, "discard", version}), nil)
}

// Keys asks the helper to verify and store the key list and root changes that
// the service put into the cache.
func (h *Helper) Keys(ctx context.Context) (KeysInfo, *Error) {
	var k KeysInfo
	if e := h.call(ctx, TimeoutKeys, line(struct {
		V  int    `json:"v"`
		Op string `json:"op"`
	}{protocolKeys, "keys"}), &k); e != nil {
		return KeysInfo{}, e
	}
	if k.ListVersion < 0 || k.RootsVersion < 0 {
		return KeysInfo{}, fail(CodeInternal)
	}
	return k, nil
}

// Ack marks the last result as seen.
func (h *Helper) Ack(ctx context.Context, transactionID string) *Error {
	return h.call(ctx, TimeoutAck, line(struct {
		V             int    `json:"v"`
		Op            string `json:"op"`
		TransactionID string `json:"transaction_id"`
	}{protocolVersion, "ack", transactionID}), nil)
}
