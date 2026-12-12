package manifest

import (
	"errors"

	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
)

// Code is the typed reason of a refusal. The set is closed; TestEveryCodeHasATest
// keeps one test per code.
type Code string

// The refusal codes. Form and JSON:
const (
	CodeTooLarge       Code = "too_large"        // more than 16 KiB (C-7)
	CodeUTF8           Code = "not_utf8"         // not valid UTF-8
	CodeSyntax         Code = "syntax"           // not one well-formed JSON value
	CodeTrailing       Code = "trailing_data"    // data after the object
	CodeNull           Code = "null_value"       // null anywhere
	CodeDuplicate      Code = "duplicate_member" // a member twice in one object
	CodeDepth          Code = "too_deep"         // nested deeper than the schema
	CodeWrongType      Code = "wrong_type"       // a value of the wrong kind, or a number that is not an integer in range
	CodeUnknownMember  Code = "unknown_member"   // a member the schema does not have
	CodeMemberCase     Code = "member_case"      // a known member in the wrong letter case
	CodeMissingMember  Code = "missing_member"   // a required member is absent
	CodeTooMany        Code = "too_many"         // a list longer than its bound
	CodeEmptyList      Code = "empty_list"       // a list that must not be empty is
	CodeDuplicateEntry Code = "duplicate_entry"  // the same entry twice in a list
)

// The members:
const (
	CodeSchema              Code = "schema_unsupported" // manifest_schema is not 1 (incompatible, P6)
	CodeID                  Code = "id_invalid"         // id is not ^[a-z][a-z0-9]{1,23}$
	CodeIDReserved          Code = "id_reserved_form"   // id of the form <publisher>.<name>, reserved for external plugins (P11)
	CodeVersion             Code = "version_invalid"    // version is not MAJOR.MINOR.PATCH
	CodePublisher           Code = "publisher_unknown"  // publisher is not first_party
	CodeKey                 Code = "key_invalid"        // a text key not of the form plg.<id>.<name>
	CodeContractRange       Code = "contract_range_invalid"
	CodeContractUnsupported Code = "contract_unsupported" // the core's contract is not in the range (section 13 rule 4)
	CodeProtocolRange       Code = "protocol_range_invalid"
	CodeProtocolUnsupported Code = "protocol_unsupported"
	CodeArch                Code = "platform_arch_unknown"
	CodeOSAdapter           Code = "platform_os_adapter_unknown"
	CodeBoard               Code = "platform_board_unknown" // a board that is not a profile id, or "*" with others
	CodeDetected            Code = "platform_capability_unknown"
	CodeCapabilityUnknown   Code = "capability_unknown"   // not in the vocabulary, or a bad parameter
	CodeCapabilityForbidden Code = "capability_forbidden" // never given to a plugin (P4)
	CodePackageRef          Code = "package_ref_unknown"  // not in the package table
	CodePackageNeed         Code = "package_need_invalid"
	CodeSoftwareRef         Code = "software_ref_unknown" // not in the software table
	CodeTouch               Code = "host_touch_unknown"
	CodeEffect              Code = "effect_unknown"
	CodeNarrowerThanPackage Code = "effects_narrower_than_package" // F7
	CodePointUnknown        Code = "contribution_point_unknown"
	CodeNavGroup            Code = "contribution_group_unknown"
	CodePageNotAccepting    Code = "contribution_page_not_accepting" // C-2
	CodeObjectUnknown       Code = "contribution_object_unknown"     // C-3
	CodeObjectReserved      Code = "contribution_object_reserved"    // C-3, file until F2
	CodeProviderContract    Code = "contribution_provider_contract_unknown"
	CodeContributionShape   Code = "contribution_shape" // object.action with both or neither of view and action
	CodeContributionLimit   Code = "contribution_limit" // more than C-7 allows per plugin
	CodeContributionNeeds   Code = "contribution_needs" // the capability the point needs (C-1) is not declared
	CodeName                Code = "name_invalid"       // a view or action name
	CodeTexts               Code = "texts_invalid"      // texts must name de.json and en.json
	CodeSandbox             Code = "sandbox_unknown"
	CodeStateTooLarge       Code = "state_too_large" // above 1 MiB
	CodeRemoval             Code = "removal_invalid" // keeps_system_packages must be true
)

// The locale files:
const (
	CodeLocaleMissing    Code = "locale_missing"
	CodeLocaleTooLarge   Code = "locale_too_large" // more than 64 KiB (C-7)
	CodeLocaleInvalid    Code = "locale_invalid"   // not a flat object of plain texts
	CodeLocaleKeysDiffer Code = "locale_keys_differ"
	CodeLocaleKeyMissing Code = "locale_key_missing" // a key the manifest names is in neither file
)

// AllCodes is the closed set, in declaration order.
var AllCodes = []Code{
	CodeTooLarge, CodeUTF8, CodeSyntax, CodeTrailing, CodeNull, CodeDuplicate, CodeDepth, CodeWrongType,
	CodeUnknownMember, CodeMemberCase, CodeMissingMember, CodeTooMany, CodeEmptyList, CodeDuplicateEntry,
	CodeSchema, CodeID, CodeIDReserved, CodeVersion, CodePublisher, CodeKey, CodeContractRange,
	CodeContractUnsupported, CodeProtocolRange, CodeProtocolUnsupported, CodeArch, CodeOSAdapter, CodeBoard,
	CodeDetected, CodeCapabilityUnknown, CodeCapabilityForbidden, CodePackageRef, CodePackageNeed,
	CodeSoftwareRef, CodeTouch, CodeEffect, CodeNarrowerThanPackage, CodePointUnknown, CodeNavGroup,
	CodePageNotAccepting, CodeObjectUnknown, CodeObjectReserved, CodeProviderContract, CodeContributionShape,
	CodeContributionLimit, CodeContributionNeeds, CodeName, CodeTexts, CodeSandbox, CodeStateTooLarge,
	CodeRemoval, CodeLocaleMissing, CodeLocaleTooLarge, CodeLocaleInvalid, CodeLocaleKeysDiffer,
	CodeLocaleKeyMissing,
}

// Incompatible reports whether a code means "incompatible" (ADR 0015 P6:
// unknown manifest_schema, contract or plugin_protocol) rather than "invalid".
func (c Code) Incompatible() bool {
	switch c {
	case CodeSchema, CodeContractUnsupported, CodeProtocolUnsupported:
		return true
	}
	return false
}

// Refusal is the error of Decode. Path names the member ("" is the
// document); it holds member names and indexes, never values.
type Refusal struct {
	Code Code
	Path string
}

func (r *Refusal) Error() string {
	if r.Path == "" {
		return "manifest refused: " + string(r.Code)
	}
	return "manifest refused: " + string(r.Code) + " at " + r.Path
}

func refuse(c Code, path string) error { return &Refusal{Code: c, Path: path} }

// refuseAt moves a refusal of a locale file to the file's member.
func refuseAt(err error, path string) error {
	var r *Refusal
	if errors.As(err, &r) {
		return &Refusal{Code: r.Code, Path: path}
	}
	return err
}

// fromJSON turns an error of the strict parser or its schema helpers into a
// Refusal.
func fromJSON(err error) error {
	if err == nil {
		return nil
	}
	if r, ok := err.(*Refusal); ok {
		return r
	}
	e, ok := strictjson.AsError(err)
	if !ok {
		return &Refusal{Code: CodeSyntax}
	}
	c := map[string]Code{
		strictjson.CodeSyntax:    CodeSyntax,
		strictjson.CodeTrailing:  CodeTrailing,
		strictjson.CodeNull:      CodeNull,
		strictjson.CodeDuplicate: CodeDuplicate,
		strictjson.CodeDepth:     CodeDepth,
		strictjson.CodeUTF8:      CodeUTF8,
		strictjson.CodeWrongType: CodeWrongType,
		strictjson.CodeUnknown:   CodeUnknownMember,
		strictjson.CodeCase:      CodeMemberCase,
		strictjson.CodeMissing:   CodeMissingMember,
		strictjson.CodeTooMany:   CodeTooMany,
	}[e.Code]
	if c == "" {
		c = CodeSyntax
	}
	return &Refusal{Code: c, Path: e.Path}
}

// CodeOf returns the code of a refusal, or "" for another error.
func CodeOf(err error) Code {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}
