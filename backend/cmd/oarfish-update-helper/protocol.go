package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
)

// Protocol P is 2 and the accepted range is {1, 2} (U2, U15 rule 6). Protocol
// 2 (TR1a) adds the request `keys`, which is accepted with v 2 only; the other
// requests are the same in both. `status` is the one request that is answered
// for every positive `v` (D5): the answer carries the helper's own `v` and the
// accepted range, so that a service learns the range first.
const (
	protocolMin = 1
	protocolMax = 3
	// protocolKeys is the first protocol with the request keys.
	protocolKeys = 2
	// protocolGrant is the first protocol whose activate request carries the
	// administration grant (ADR 0014 S3, TR1b-1). A request of an earlier
	// protocol is still read, and refused with admin_required: it has no grant.
	protocolGrant = 3

	// maxRequestBytes is the whole request including its newline (U2).
	maxRequestBytes = 4 << 10
	// maxResponseBytes bounds every response including its newline (U2).
	maxResponseBytes = 8 << 10
)

// The closed list of requests (U2).
const (
	opStatus   = "status"
	opStage    = "stage"
	opActivate = "activate"
	opDiscard  = "discard"
	opAck      = "ack"
	opKeyList  = "keys"
)

// errMalformed is the one decode failure. Every cause maps to bad_request, and
// the cause is not kept: an error must never echo the request.
var errMalformed = errors.New("malformed request")

// request is a decoded request. Only the members that the op takes are set.
type request struct {
	V             int
	Op            string
	Version       string // stage, activate, discard
	CorrelationID string // stage, activate
	Confirmed     bool   // activate: components_confirmed
	Grant         string // activate from protocol 3: 64 lowercase hexadecimal digits
	TransactionID string // ack
}

// readRequest reads one newline-terminated request of at most maxRequestBytes
// (newline included). It stops reading at the newline. Anything after the
// newline, a missing newline, an end of input or an error before the newline
// and an oversize request are all errMalformed. The buffer is fixed; the
// deadline is set by the caller on the connection.
func readRequest(r io.Reader) ([]byte, error) {
	buf := make([]byte, 0, maxRequestBytes+1)
	for len(buf) <= maxRequestBytes {
		n, err := r.Read(buf[len(buf):cap(buf)])
		prev := len(buf)
		buf = buf[:prev+n]
		if i := bytes.IndexByte(buf[prev:], '\n'); i >= 0 {
			end := prev + i // index of the newline
			if end+1 > maxRequestBytes || end+1 != len(buf) {
				return nil, errMalformed // too long, or data after the newline
			}
			return buf[:end], nil
		}
		if err != nil {
			return nil, errMalformed
		}
	}
	return nil, errMalformed
}

// opKeys is the exact member set of each op (U2): a request has these members
// and no others.
var opKeys = map[string][]string{
	opStatus:   {"v", "op"},
	opStage:    {"v", "op", "version", "correlation_id"},
	opActivate: {"v", "op", "version", "correlation_id", "components_confirmed"}, // from protocol 3 also "grant"
	opDiscard:  {"v", "op", "version"},
	opAck:      {"v", "op", "transaction_id"},
	opKeyList:  {"v", "op"},
}

// decodeRequest is the strict decoder of U2. It rejects, with errMalformed:
// anything that is not one JSON object, a member that is not one of the four
// names (also a name in another letter case), a repeated member, trailing data
// after the object, null, a member of the wrong type, a `v` that is not an
// integer in the accepted range (for `status`: not a positive integer, U15
// rule 6 and D5), an op that is unknown, a member set that is
// not exactly the op's, a version that does not match the pattern of U2, a
// correlation_id or transaction_id that is not 16 lowercase hexadecimal digits
// and a components_confirmed that is not a JSON boolean.
func decodeRequest(line []byte) (request, error) {
	if len(line) >= maxRequestBytes {
		return request{}, errMalformed
	}
	m, err := requestMembers(line)
	if err != nil {
		return request{}, err
	}
	var r request
	var v *int
	var op *string
	if json.Unmarshal(m["v"], &v) != nil || v == nil || *v < 1 {
		return request{}, errMalformed
	}
	if json.Unmarshal(m["op"], &op) != nil || op == nil {
		return request{}, errMalformed
	}
	if *op != opStatus && (*v < protocolMin || *v > protocolMax) {
		return request{}, errMalformed
	}
	if *op == opKeyList && *v < protocolKeys {
		return request{}, errMalformed
	}
	r.V, r.Op = *v, *op
	want, ok := opKeys[r.Op]
	if ok && r.Op == opActivate && r.V >= protocolGrant {
		want = append(slices.Clone(want), "grant")
	}
	if !ok || len(m) != len(want) {
		return request{}, errMalformed
	}
	for _, k := range want {
		if _, present := m[k]; !present {
			return request{}, errMalformed
		}
	}
	if _, has := m["version"]; has {
		var ver *string
		if json.Unmarshal(m["version"], &ver) != nil || ver == nil || !validVersion(*ver) {
			return request{}, errMalformed
		}
		r.Version = *ver
	}
	if _, has := m["correlation_id"]; has {
		var cid *string
		if json.Unmarshal(m["correlation_id"], &cid) != nil || cid == nil || !isHex(16)(*cid) {
			return request{}, errMalformed
		}
		r.CorrelationID = *cid
	}
	if _, has := m["transaction_id"]; has {
		var tid *string
		if json.Unmarshal(m["transaction_id"], &tid) != nil || tid == nil || !isHex(16)(*tid) {
			return request{}, errMalformed
		}
		r.TransactionID = *tid
	}
	if _, has := m["grant"]; has {
		var g *string
		if json.Unmarshal(m["grant"], &g) != nil || g == nil || !isHex(grantHexLen)(*g) {
			return request{}, errMalformed
		}
		r.Grant = *g
	}
	if _, has := m["components_confirmed"]; has {
		var c *bool
		if json.Unmarshal(m["components_confirmed"], &c) != nil || c == nil {
			return request{}, errMalformed
		}
		r.Confirmed = *c
	}
	return r, nil
}

// requestMembers splits the line into its members. It closes two gaps of
// encoding/json: it matches object keys case-insensitively ("OP" would set
// `op`) and lets the last of two equal keys win. The request must be one
// object whose keys are exactly known names, each at most once, with nothing
// after it.
func requestMembers(line []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errMalformed
	}
	m := map[string]json.RawMessage{}
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok {
			return nil, errMalformed
		}
		switch key {
		case "v", "op", "version", "correlation_id", "components_confirmed", "transaction_id", "grant":
		default:
			return nil, errMalformed
		}
		if _, dup := m[key]; dup {
			return nil, errMalformed
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, errMalformed
		}
		m[key] = value
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, errMalformed
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errMalformed // trailing data
	}
	if _, ok := m["v"]; !ok {
		return nil, errMalformed
	}
	if _, ok := m["op"]; !ok {
		return nil, errMalformed
	}
	return m, nil
}

// errorCode is one of the closed codes of U2.
type errorCode string

// The closed set of error codes (U2). TestErrorCodesMatchTheADR compares the
// list with the ADR.
const (
	codeBadRequest           errorCode = "bad_request"
	codeBusy                 errorCode = "busy"
	codeNotFound             errorCode = "not_found"
	codeSignatureInvalid     errorCode = "signature_invalid"
	codeChecksumMismatch     errorCode = "checksum_mismatch"
	codeManifestInvalid      errorCode = "manifest_invalid"
	codeDowngradeRefused     errorCode = "downgrade_refused"
	codeAlreadyInstalled     errorCode = "already_installed"
	codeRequirementsNotMet   errorCode = "requirements_not_met"
	codeHelperTooOld         errorCode = "helper_too_old"
	codeInstallerRequired    errorCode = "installer_required"
	codeConfirmationRequired errorCode = "confirmation_required"
	codeKeyChanged           errorCode = "key_changed"
	codeUnitRejected         errorCode = "unit_rejected"
	codeComponentsDamaged    errorCode = "components_damaged"
	codeStageExpired         errorCode = "stage_expired"
	codeNoSpace              errorCode = "no_space"
	codeCurrentUnhealthy     errorCode = "current_unhealthy"
	codeCooldown             errorCode = "cooldown"
	codeIOError              errorCode = "io_error"
	codeInternal             errorCode = "internal"
	// codeAdminRequired: activate without a live grant of the administration
	// mode (ADR 0014 S3, TR1b-1).
	codeAdminRequired errorCode = "admin_required"
	// TR1a (ADR 0013).
	codeKeyListInvalid  errorCode = "key_list_invalid"
	codeKeyListOld      errorCode = "key_list_old"
	codeKeyListConflict errorCode = "key_list_conflict"
	codeKeyRevoked      errorCode = "key_revoked"
	codeKeyScope        errorCode = "key_scope"
	codeComponentSetOld errorCode = "component_set_old"
)

// errorTexts are the fixed texts. They are constants: no text contains the
// request, a path or an operating-system error string.
var errorTexts = map[errorCode]string{
	codeBadRequest:           "The request is not valid.",
	codeBusy:                 "The helper is busy with another operation.",
	codeNotFound:             "The requested item was not found.",
	codeSignatureInvalid:     "The release signature is not valid.",
	codeChecksumMismatch:     "A checksum does not match.",
	codeManifestInvalid:      "The release manifest is not valid.",
	codeDowngradeRefused:     "The release is older than the installed version.",
	codeAlreadyInstalled:     "This version is already installed.",
	codeRequirementsNotMet:   "This device does not meet the release requirements.",
	codeHelperTooOld:         "The installed helper is too old for this release.",
	codeInstallerRequired:    "This release must be installed with the installer.",
	codeConfirmationRequired: "An explicit confirmation is required.",
	codeKeyChanged:           "The release changes the trusted key.",
	codeUnitRejected:         "A unit file was rejected.",
	codeComponentsDamaged:    "The installed helper components are damaged.",
	codeStageExpired:         "The verified release has expired.",
	codeNoSpace:              "There is not enough free space.",
	codeCurrentUnhealthy:     "The installed version is not healthy.",
	codeCooldown:             "Try again later.",
	codeIOError:              "A storage error occurred.",
	codeInternal:             "An internal error occurred.",
	codeAdminRequired:        "The administration mode is not open.",
	codeKeyListInvalid:       "The list of release keys is not valid.",
	codeKeyListOld:           "The list of release keys is older than the one in use.",
	codeKeyListConflict:      "The list of release keys conflicts with the one in use.",
	codeKeyRevoked:           "The release was signed with a revoked key.",
	codeKeyScope:             "The release was signed with a key that may not sign this.",
	codeComponentSetOld:      "The release brings an older component set.",
}

// errorResponse is the answer to a request that failed.
type errorResponse struct {
	V       int       `json:"v"`
	OK      bool      `json:"ok"`
	Error   errorCode `json:"error"`
	Message string    `json:"message"`
}

// statusResponse is the answer to `status`: the members of the stub and the
// additive members of G6.5. Field names follow the ADR text (state.json,
// manifest) and may only be extended additively (U15 rule 6). See
// docs/ARCHITECTURE.md for each field.
type statusResponse struct {
	V             int    `json:"v"`
	OK            bool   `json:"ok"`
	ProtocolMin   int    `json:"protocol_min"`
	ProtocolMax   int    `json:"protocol_max"`
	HelperVersion string `json:"helper_version"`
	// KeyID was the id of the embedded release key. Since TR1a the helper
	// embeds none (ADR 0013 R7), and the member is kept empty, because
	// status only grows (U15 rule 6); RootsVersion, KeyListVersion and
	// SetNumber below say what the helper trusts.
	KeyID            string          `json:"key_id"`
	InstalledVersion string          `json:"installed_version"`
	Phase            string          `json:"phase"`
	StagedVersion    string          `json:"staged_version"`
	PreviousVersion  string          `json:"previous_version"`
	LastResult       *jsonLastResult `json:"last_result"`
	NeedsAttention   bool            `json:"needs_attention"`
	FreeBytes        uint64          `json:"free_bytes"`
	// Cooldown (G6.6): the version that is refused and the seconds left of the
	// longer of the two markers; 0 when no marker holds.
	CooldownVersion    string `json:"cooldown_version"`
	CooldownRemainingS int64  `json:"cooldown_remaining_s"`
	// G6.10 step b, additive. StagedDiffers names the files of the staged
	// release that differ from the installed ones (the record of D6), from the
	// closed list of U2. SocketRestartPending: a committed component update
	// changed the socket unit text, which takes effect at the next boot; the
	// flag is void after a reboot (D4).
	StagedDiffers        []string `json:"staged_differs"`
	SocketRestartPending bool     `json:"socket_restart_pending"`
	// TR1a, additive (ADR 0013): the roots and the key list in effect (0: no
	// list verifies) and the highest accepted component set number.
	RootsVersion   int   `json:"roots_version"`
	KeyListVersion int   `json:"key_list_version"`
	SetNumber      int64 `json:"set_number"`
}

// stageResponse is the answer to a successful `stage`. ComponentsDiffer is true
// when any of the eight compared files (A20) differs from the installed one, and
// Differs names them, from the closed list of U2 in its fixed order (D6). Both
// say that `activate` needs components_confirmed.
//
// TR1b-2, additive (ADR 0010 U15 rule 6): SetChanges lists the files the staged
// component set adds, removes or changes in mode compared with the installed
// set, by name, with the mode of the new file (of the removed file for a
// removal). Names and modes only, taken from the signed manifest's set; the
// service validates them again before it shows them.
type stageResponse struct {
	V                int         `json:"v"`
	OK               bool        `json:"ok"`
	Version          string      `json:"version"`
	Commit           string      `json:"commit"`
	ComponentsDiffer bool        `json:"components_differ"`
	Differs          []string    `json:"differs"`
	SetChanges       []setChange `json:"set_changes"`
}

// setChange is one entry of SetChanges. Change is added, removed or mode; Mode
// is 0644 or 0755 in four characters.
type setChange struct {
	Name   string `json:"name"`
	Change string `json:"change"`
	Mode   string `json:"mode"`
}

const (
	changeAdded   = "added"
	changeRemoved = "removed"
	changeMode    = "mode"
)

// modeText is the four-character octal spelling of a set file's mode (0644 or
// 0755; readSet refuses every other mode).
func modeText(m uint32) string {
	if m == 0o755 {
		return "0755"
	}
	return "0644"
}

// activateResponse is the answer to an accepted `activate`: the transaction
// continues in the helper without the caller.
type activateResponse struct {
	V             int    `json:"v"`
	OK            bool   `json:"ok"`
	Status        string `json:"status"`
	TransactionID string `json:"transaction_id"`
}

// okResponse is the answer to a successful `discard`.
type okResponse struct {
	V  int  `json:"v"`
	OK bool `json:"ok"`
}

// encode returns the newline-terminated JSON of v. The values it is used for
// are plain structs, so Marshal cannot fail.
func encode(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic("encode: " + err.Error())
	}
	return append(b, '\n')
}

func errorBody(c errorCode) []byte {
	return encode(errorResponse{V: protocolMax, OK: false, Error: c, Message: errorTexts[c]})
}
