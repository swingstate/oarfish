package relverify

// Code is one of the error codes of the closed list in ADR 0010 U2. Only the
// codes this package can return are declared here; a test reads the ADR and
// requires every declared code to be in its list, so a code cannot be invented
// by accident.
type Code string

const (
	CodeBadRequest         Code = "bad_request"
	CodeSignatureInvalid   Code = "signature_invalid"
	CodeChecksumMismatch   Code = "checksum_mismatch"
	CodeManifestInvalid    Code = "manifest_invalid"
	CodeDowngradeRefused   Code = "downgrade_refused"
	CodeAlreadyInstalled   Code = "already_installed"
	CodeRequirementsNotMet Code = "requirements_not_met"
	CodeHelperTooOld       Code = "helper_too_old"
	CodeIOError            Code = "io_error"
	CodeInternal           Code = "internal"

	// The codes of the key list and the component set (ADR 0013, TR1a).
	CodeKeyListInvalid  Code = "key_list_invalid"
	CodeKeyListOld      Code = "key_list_old"
	CodeKeyListConflict Code = "key_list_conflict"
	CodeKeyRevoked      Code = "key_revoked"
	CodeKeyScope        Code = "key_scope"
	CodeComponentSetOld Code = "component_set_old"
)

// Text returns the fixed text of a code. The texts are the ones of the update
// helper's protocol (cmd/oarfish-update-helper), so that a caller can pass them
// on unchanged. An unknown code gets the text of CodeInternal.
func Text(c Code) string {
	switch c {
	case CodeBadRequest:
		return "The request is not valid."
	case CodeSignatureInvalid:
		return "The release signature is not valid."
	case CodeChecksumMismatch:
		return "A checksum does not match."
	case CodeManifestInvalid:
		return "The release manifest is not valid."
	case CodeDowngradeRefused:
		return "The release is older than the installed version."
	case CodeAlreadyInstalled:
		return "This version is already installed."
	case CodeRequirementsNotMet:
		return "This device does not meet the release requirements."
	case CodeHelperTooOld:
		return "The installed helper is too old for this release."
	case CodeIOError:
		return "A storage error occurred."
	case CodeKeyListInvalid:
		return "The list of release keys is not valid."
	case CodeKeyListOld:
		return "The list of release keys is older than the one in use."
	case CodeKeyListConflict:
		return "The list of release keys conflicts with the one in use."
	case CodeKeyRevoked:
		return "The release was signed with a revoked key."
	case CodeKeyScope:
		return "The release was signed with a key that may not sign this."
	case CodeComponentSetOld:
		return "The release brings an older component set."
	}
	return "An internal error occurred."
}

// Error is the one error type of this package. Error() returns the code and
// its fixed text; Detail() returns a short fixed sentence for the log that says
// which rule failed. Neither ever contains bytes of the verified files, a file
// name taken from them, a path or an operating-system error string: every
// detail is a string literal (a test checks the source for that).
type Error struct {
	Code   Code
	detail string
}

func (e *Error) Error() string  { return string(e.Code) + ": " + Text(e.Code) }
func (e *Error) Detail() string { return e.detail }

// fail builds an *Error. The detail must be a string literal.
func fail(c Code, detail string) *Error { return &Error{Code: c, detail: detail} }
