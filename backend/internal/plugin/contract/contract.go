// Package contract is the machine-readable form of docs/PLUGIN_CONTRACT.md,
// contract version 1, revision 1 (D-C121, D-C124; contract section 14). It holds the
// tables marked "machine-checked" in that file as data: the extension points
// (C-1), the core pages that accept sections (C-2), the core objects that
// accept actions (C-3), the elements with their limits (C-4), the confirmation
// levels (C-5), the behaviour per extension point (C-6), the limits (C-7) and
// the listed exceptions (C-8).
//
// TestTablesEqualTheDocument keeps this package and the document equal in both
// directions. Nobody changes a limit here alone: a change of the contract is a
// pull request that changes both and carries a decision (contract section 13).
// The manifest decoder and the plugin SDK use this data and no second list.
package contract

import (
	"fmt"
	"time"
)

// Version and Revision of the contract this package describes (contract
// section 13, written "1.0").
const (
	Version  = 1
	Revision = 1
)

// PluginProtocol is the plugin protocol version that the core and the SDK
// speak (ADR 0015 P1). G8.3 fixed its messages (D-C124 item 5, ADR 0015 A5);
// the SDK package and the plugin host speak it.
const PluginProtocol = 1

// Since is the contract version and revision since which an entry exists.
type Since struct{ Version, Revision int }

func (s Since) String() string { return fmt.Sprintf("%d.%d", s.Version, s.Revision) }

var (
	v10 = Since{1, 0}
	v11 = Since{1, 1}
)

// Point ids (table C-1).
const (
	PointPage            = "page"
	PointSection         = "section"
	PointDashboardCard   = "dashboard.card"
	PointSettingsSection = "settings.section"
	PointProvider        = "provider"
	PointObjectAction    = "object.action"
)

// Need says what a contribution at an extension point requires of the
// plugin's capabilities (the column "Needs" of table C-1).
type Need int

const (
	// NeedAny: any granted capability.
	NeedAny Need = iota + 1
	// NeedRead: a read capability.
	NeedRead
	// NeedProviderContract: the capability the provider contract names.
	NeedProviderContract
)

// Point is one extension point. Elements lists the elements a view at this
// point may use (contract sections 2.1 to 2.4); a point without elements
// (provider, object.action) answers typed requests or opens a page view.
type Point struct {
	ID, What, Where, Needs string
	Need                   Need
	Elements               []string
}

// Element ids (table C-4).
const (
	ElemText         = "text"
	ElemStatus       = "status"
	ElemKeyValue     = "key_value"
	ElemTable        = "table"
	ElemMeter        = "meter"
	ElemNotice       = "notice"
	ElemEmpty        = "empty"
	ElemGroup        = "group"
	ElemAction       = "action"
	ElemForm         = "form"
	ElemPlan         = "plan"
	ElemProgress     = "progress"
	ElemOutput       = "output"
	ElemValueCopy    = "value_copy"
	ElemLinkExternal = "link_external"
	ElemLinkInternal = "link_internal"
)

// allElements is the order of table C-4.
var allElements = []string{
	ElemText, ElemStatus, ElemKeyValue, ElemTable, ElemMeter, ElemNotice, ElemEmpty, ElemGroup,
	ElemAction, ElemForm, ElemPlan, ElemProgress, ElemOutput, ElemValueCopy, ElemLinkExternal, ElemLinkInternal,
}

// Points is table C-1, in its order.
var Points = []Point{
	{
		ID: PointPage, What: "A page of the plugin",
		Where: "Reached with the link \"Öffnen\" in the plugin's row on the page Erweiterungen; no navigation entry of its own (D-C135)",
		Needs: "Any granted capability", Need: NeedAny,
		Elements: allElements, // contract 2.1: all of section 3
	},
	{
		ID: PointSection, What: "A section of the plugin inside a core page",
		Where: "On an accepting page (2.2), after the core's own sections, as one card with the plugin's name",
		Needs: "Any granted capability", Need: NeedAny,
		Elements: []string{ElemText, ElemStatus, ElemKeyValue, ElemTable, ElemMeter, ElemNotice, ElemEmpty, ElemGroup, ElemAction, ElemValueCopy, ElemLinkExternal, ElemLinkInternal, ElemProgress},
	},
	{
		ID: PointDashboardCard, What: "One card on the Dashboard",
		Where: "After the core cards, plugins in the order of their id",
		Needs: "A read capability", Need: NeedRead,
		Elements: []string{ElemStatus, ElemKeyValue, ElemMeter, ElemLinkInternal},
	},
	{
		ID: PointSettingsSection, What: "A section on the page Einstellungen",
		Where: "In the area \"Erweiterungen\" at the end of the page, never between the core's sections",
		Needs: "Any granted capability", Need: NeedAny,
		Elements: []string{ElemText, ElemKeyValue, ElemForm, ElemAction, ElemNotice, ElemStatus},
	},
	{
		ID: PointProvider, What: "An implementation of a core function behind a typed contract (section 11)",
		Where: "Nowhere by itself: the core shows providers in its own page, all in the same way",
		Needs: "The capability the provider contract names", Need: NeedProviderContract,
	},
	{
		ID: PointObjectAction, What: "One action on an object of a core page",
		Where: "In the object's list of further actions, after the core's own actions",
		Needs: "Any granted capability", Need: NeedAny,
	},
}

// Card rules beyond the element list (contract 2.3): at most 4 rows in a
// key_value and at most one link_internal.
const (
	CardKeyValueRows = 4
	CardLinks        = 1
)

// Navigation groups a page may name (contract table C-1, "Where it appears").
var NavGroups = []string{"workload", "system"}

// Page is one core page that accepts sections (table C-2).
type Page struct {
	ID, Name string
	Since    Since
}

// SectionPages is table C-2.
var SectionPages = []Page{
	{ID: "network", Name: "Netzwerk", Since: v10},
	{ID: "storage", Name: "Speicher", Since: v10},
	{ID: "device", Name: "Gerät", Since: v10},
}

// Object is one core object that accepts actions (table C-3). A reserved
// object is listed but not usable; Reserved holds the document's sentence.
type Object struct {
	ID, Name, Page string
	Since          Since
	Reserved       string
}

// ActionObjects is table C-3.
var ActionObjects = []Object{
	{ID: "network.interface", Name: "A network interface", Page: "Netzwerk", Since: v10},
	{ID: "storage.filesystem", Name: "A file system", Page: "Speicher", Since: v10},
	{ID: "service", Name: "A system service", Page: "Aktivität", Since: v10},
	{ID: "alert", Name: "A hint on the Dashboard", Page: "Dashboard", Since: v10},
	{ID: "file", Name: "A file or directory", Page: "Files", Reserved: "Reserved: usable when F2 exists"},
}

// ElementLimits are the numbers of the column "Limits" of table C-4. A zero
// field does not apply to the element.
type ElementLimits struct {
	MaxChars      int // text, value_copy
	MaxRows       int // key_value, table (per answer)
	MaxValueChars int // key_value value, table cell
	MaxColumns    int // table
	MaxSentences  int // notice
	MaxDepth      int // group nesting
	MaxChildren   int // group
	MaxFields     int // form
	MaxLines      int // plan, output
	MaxBytes      int // output
}

// Element is one row of table C-4.
type Element struct {
	ID, RendersAs, Fields string
	Limits                ElementLimits
}

// LimitsCell is the column "Limits" of table C-4, made from the typed
// numbers, so that a changed number in the document fails the test.
func (e Element) LimitsCell() string {
	l := e.Limits
	switch e.ID {
	case ElemText:
		return fmt.Sprintf("%d characters", l.MaxChars)
	case ElemStatus:
		return "The word carries the meaning, never the tone alone"
	case ElemKeyValue:
		return fmt.Sprintf("%d rows; a value %d characters", l.MaxRows, l.MaxValueChars)
	case ElemTable:
		return fmt.Sprintf("%d columns; %d rows per answer; a cell %d characters", l.MaxColumns, l.MaxRows, l.MaxValueChars)
	case ElemMeter:
		return "One value"
	case ElemNotice:
		return fmt.Sprintf("%d sentences", l.MaxSentences)
	case ElemEmpty:
		return "Used for \"nothing found\" and for a plugin's own error state"
	case ElemGroup:
		return fmt.Sprintf("Nesting depth %d; %d children", l.MaxDepth, l.MaxChildren)
	case ElemAction:
		return "Section 4"
	case ElemForm:
		return fmt.Sprintf("%d fields; no free regular expression: `pattern_id` names a pattern compiled into the core", l.MaxFields)
	case ElemPlan:
		return fmt.Sprintf("%d lines. Shown before the confirmation of a Change or Extra action", l.MaxLines)
	case ElemProgress:
		return "One operation; the core reads the progress, the plugin does not push it"
	case ElemOutput:
		return fmt.Sprintf("%d KiB and %d lines per answer; the core masks secrets (ORB-LOG-002) and removes control characters before it shows a line; never rendered as markup", l.MaxBytes>>10, l.MaxLines)
	case ElemValueCopy:
		return fmt.Sprintf("%d characters; for a device code or an address", l.MaxChars)
	case ElemLinkExternal:
		return "`https` only; the host must be in the list the root side holds for the plugin; section 4.4"
	case ElemLinkInternal:
		return "Never a view of another plugin"
	}
	return ""
}

// Elements is table C-4, in its order.
var Elements = []Element{
	{ID: ElemText, RendersAs: "A paragraph", Fields: "`text_key` with parameters, or `data` (plain text)", Limits: ElementLimits{MaxChars: 500}},
	{ID: ElemStatus, RendersAs: "`Badge`", Fields: "`tone` (`neutral`, `success`, `information`, `warning`, `critical`), `label_key`"},
	{ID: ElemKeyValue, RendersAs: "`KeyValueList`", Fields: "Rows of `label_key`, `value` (data or a key), optional `note_key`, `mono`", Limits: ElementLimits{MaxRows: 24, MaxValueChars: 200}},
	{ID: ElemTable, RendersAs: "A native table that becomes a list on a narrow screen", Fields: "Columns of `label_key`; rows of cells (data or a key, or one `status`); per row an optional `link_internal` and up to 3 `action`s; a cursor for the next part", Limits: ElementLimits{MaxColumns: 6, MaxRows: 50, MaxValueChars: 200}},
	{ID: ElemMeter, RendersAs: "`Meter`", Fields: "`value` from 0 to 1, `label_key`, `level` (`ok`, `relevant`, `critical`), the value as text"},
	{ID: ElemNotice, RendersAs: "`Notice`", Fields: "`tone`, `text_key` with parameters", Limits: ElementLimits{MaxSentences: 2}},
	{ID: ElemEmpty, RendersAs: "`EmptyState`", Fields: "`title_key`, optional `description_key`, optional one `action`"},
	{ID: ElemGroup, RendersAs: "A sub-heading with children", Fields: "`title_key`, children", Limits: ElementLimits{MaxDepth: 2, MaxChildren: 12}},
	{ID: ElemAction, RendersAs: "A native button", Fields: "`action` (a name of the plugin), `label_key`, typed arguments, `tone` (`default`, `critical`)"},
	{ID: ElemForm, RendersAs: "`FormField`s and one submit button", Fields: "Fields of the kinds `text`, `number`, `select` (closed options), `toggle`, `secret` (write-only); per field `label_key`, optional `help_key`, a validator of the closed set (`required`, `max_length`, `range`, `pattern_id`)", Limits: ElementLimits{MaxFields: 12}},
	{ID: ElemPlan, RendersAs: "The change preview of specification 5.2, step 4", Fields: "Lines of a closed kind (`package`, `service`, `interface`, `route`, `dns`, `firewall`, `listener`, `container`, `data`) with a `text_key` and data", Limits: ElementLimits{MaxLines: 24}},
	{ID: ElemProgress, RendersAs: "A native `progress` with a phase text", Fields: "The correlation ID of a broker operation; phase keys from the plugin's locale files"},
	{ID: ElemOutput, RendersAs: "Bounded monospace text", Fields: "`data` (plain text), a cursor for an older part", Limits: ElementLimits{MaxBytes: 64 << 10, MaxLines: 500}},
	{ID: ElemValueCopy, RendersAs: "A short value with a copy button", Fields: "`label_key`, `value`", Limits: ElementLimits{MaxChars: 128}},
	{ID: ElemLinkExternal, RendersAs: "A link that leaves Oarfish", Fields: "`label_key`, `url`"},
	{ID: ElemLinkInternal, RendersAs: "A link inside Oarfish", Fields: "A core page id, or a view of the same plugin"},
}

// Tones of the status and notice elements (table C-4, column "Fields").
var StatusTones = []string{"neutral", "success", "information", "warning", "critical"}

// Meter levels (table C-4, column "Fields").
var MeterLevels = []string{"ok", "relevant", "critical"}

// Level ids (table C-5).
const (
	LevelNone            = "none"
	LevelState           = "state"
	LevelContent         = "content"
	LevelChange          = "change"
	LevelExtra           = "extra"
	LevelCommitConfirmed = "commit_confirmed"
)

// Level is one confirmation level of table C-5.
type Level struct {
	ID, Name, When, Sees string
	// ForPlugins is false for a level that is never available to a plugin.
	ForPlugins bool
}

// Levels is table C-5.
var Levels = []Level{
	{ID: LevelNone, Name: "None", When: "The action changes only the plugin's own view or state", Sees: "No dialog", ForPlugins: true},
	{ID: LevelState, Name: "State", When: "A read without arguments that only reports a state", Sees: "No dialog; a session is enough", ForPlugins: true},
	{ID: LevelContent, Name: "Content", When: "Reading content as root (for example container logs)", Sees: "The administration mode", ForPlugins: true},
	{ID: LevelChange, Name: "Change", When: "A change that can be undone", Sees: "The administration mode and one dialog that says what happens, with the `plan` if the action has one", ForPlugins: true},
	{ID: LevelExtra, Name: "Extra", When: "A change that can cut access or is close to root (for example a root-equivalent deployment)", Sees: "The administration mode and a second, separate dialog that names the consequence", ForPlugins: true},
	{ID: LevelCommitConfirmed, Name: "Commit-confirmed", When: "Network and certificate settings of the core", Sees: "Never available to a plugin", ForPlugins: false},
}

// Behaviour is one row of table C-6.
type Behaviour struct {
	Point, Inactive, Slow, Failed string
}

// Behaviours is table C-6.
var Behaviours = []Behaviour{
	{Point: PointPage, Inactive: "No link \"Öffnen\"; the address shows the first core page", Slow: "The page frame with \"Wird geladen …\", then the error state at the deadline", Failed: "The page frame with the error state and \"Erneut versuchen\"; the navigation and every other page work"},
	{Point: PointSection, Inactive: "Nothing: no card, no placeholder", Slow: "The core page is complete without it; the card shows \"Wird geladen …\", then the error state", Failed: "A compact error state inside the card; the core page is untouched"},
	{Point: PointDashboardCard, Inactive: "Nothing", Slow: "The last answer with \"Veraltet\", or nothing if there is none", Failed: "The last answer with \"Veraltet\", then a compact \"Nicht verfügbar\""},
	{Point: PointSettingsSection, Inactive: "Nothing", Slow: "As `section`", Failed: "As `section`"},
	{Point: PointProvider, Inactive: "The core's page shows the function without this provider", Slow: "The provider's row says \"Antwortet nicht\"", Failed: "The provider's row says \"Nicht verfügbar\"; other providers and the core's own data are untouched"},
	{Point: PointObjectAction, Inactive: "The action is not listed", Slow: "The dialog or view shows \"Wird geladen …\"", Failed: "An error message; the object and the core's actions are untouched"},
}

// LimitSet is table C-7 as typed values.
type LimitSet struct {
	PageNavEntries         int // per plugin
	PageViews              int // per plugin
	SectionPerPage         int // per plugin and page
	SectionsPerCorePage    int // all plugins
	CardsPerPlugin         int
	CardsOnDashboard       int // all plugins
	SettingsPerPlugin      int
	ObjectActionsPerKind   int // per plugin and object kind
	ActionsPerObject       int // all plugins
	ProvidersPerContract   int // per plugin and contract
	ElementsPerAnswer      int
	AnswerBytes            int
	CardAnswerBytes        int
	SectionAnswerBytes     int
	CallsPerView           int
	PrivilegedReadsPerView int
	BudgetPage             time.Duration
	BudgetOther            time.Duration // section, settings.section, object.action, provider
	MinAgeCard             time.Duration
	MinAgeSection          time.Duration // section, provider
	MinAgePage             time.Duration // while it is open; a plugin may ask for longer
	RefreshWithoutViewer   bool
	LocaleBytes            int // per language
	ManifestBytes          int
}

// Limits is table C-7.
var Limits = LimitSet{
	PageNavEntries:         1,
	PageViews:              8,
	SectionPerPage:         1,
	SectionsPerCorePage:    4,
	CardsPerPlugin:         1,
	CardsOnDashboard:       4,
	SettingsPerPlugin:      1,
	ObjectActionsPerKind:   2,
	ActionsPerObject:       4,
	ProvidersPerContract:   1,
	ElementsPerAnswer:      40,
	AnswerBytes:            256 << 10,
	CardAnswerBytes:        2 << 10,
	SectionAnswerBytes:     16 << 10,
	CallsPerView:           4,
	PrivilegedReadsPerView: 1,
	BudgetPage:             5 * time.Second,
	BudgetOther:            3 * time.Second,
	MinAgeCard:             60 * time.Second,
	MinAgeSection:          10 * time.Second,
	MinAgePage:             5 * time.Second,
	RefreshWithoutViewer:   false,
	LocaleBytes:            64 << 10,
	ManifestBytes:          16 << 10,
}

func kib(n int) string { return fmt.Sprintf("%d KiB", n>>10) }
func secs(d time.Duration) string {
	return fmt.Sprintf("%d s", int(d/time.Second))
}

// Rows renders table C-7 from the typed values, in the document's order:
// pairs of the columns "Limit" and "Value".
func (l LimitSet) Rows() [][2]string {
	never := "Never"
	if l.RefreshWithoutViewer {
		never = "Allowed"
	}
	return [][2]string{
		{"`page` contributions per plugin", fmt.Sprintf("%d page, %d views", l.PageNavEntries, l.PageViews)},
		{"`section` contributions per plugin and page", fmt.Sprint(l.SectionPerPage)},
		{"Plugin sections per core page, all plugins", fmt.Sprint(l.SectionsPerCorePage)},
		{"`dashboard.card` per plugin", fmt.Sprint(l.CardsPerPlugin)},
		{"Plugin cards on the Dashboard, all plugins", fmt.Sprint(l.CardsOnDashboard)},
		{"`settings.section` per plugin", fmt.Sprint(l.SettingsPerPlugin)},
		{"`object.action` per plugin and object kind", fmt.Sprint(l.ObjectActionsPerKind)},
		{"Plugin actions shown per object, all plugins", fmt.Sprint(l.ActionsPerObject)},
		{"Providers per plugin and contract", fmt.Sprint(l.ProvidersPerContract)},
		{"Elements in one answer", fmt.Sprint(l.ElementsPerAnswer)},
		{"Size of one answer", fmt.Sprintf("%s; a `dashboard.card` %s; a `section` %s", kib(l.AnswerBytes), kib(l.CardAnswerBytes), kib(l.SectionAnswerBytes))},
		{"Calls of the plugin to the core per view", fmt.Sprintf("%d, of which at most %d privileged read", l.CallsPerView, l.PrivilegedReadsPerView)},
		{"Time budget until the placeholder becomes an error: `page`", secs(l.BudgetPage)},
		{"Time budget: `section`, `settings.section`, `object.action`, `provider`", secs(l.BudgetOther)},
		{"Minimum age before the core asks again: `dashboard.card`", secs(l.MinAgeCard)},
		{"Minimum age: `section`, `provider`", secs(l.MinAgeSection)},
		{"Minimum age: `page`, while it is open", secs(l.MinAgePage) + "; a plugin may ask for a longer one, never a shorter one"},
		{"Refresh without a viewer", never},
		{"Locale file per language", kib(l.LocaleBytes)},
		{"Manifest", kib(l.ManifestBytes)},
	}
}

// Exception is one row of table C-8: a view compiled into the core frontend.
type Exception struct{ Plugin, View, Reason, Decision string }

// Exceptions is table C-8.
var Exceptions = []Exception{
	{Plugin: "files", View: "manager", Reason: "Two panes with selection, drag and drop, upload and an editor cannot be said with the elements of C-4. The page is the core page `#/files`; no plugin process runs for it.", Decision: "D-C158"},
	{Plugin: "monitor", View: "overview", Reason: "One compact row per check with state, last run, interval and a run button, plus a settings dialog, cannot be said with the elements of C-4. The page is the core page under Erweiterungen; no plugin process runs for it, the state lives in the service.", Decision: "D-C197"},
}

// ProviderContract is a provider contract of contract section 11. It is not a
// machine-checked table; the manifest decoder needs the ids, versions and the
// capability each names. TestProviderContractsEqualTheDocument compares the
// headings of section 11 with this list.
type ProviderContract struct {
	ID      string
	Version int
	// Needs is the capability the contract names. OwnRead means that, in
	// addition, the plugin holds a read capability of its own subject.
	Needs   string
	OwnRead bool
	// Since is the contract revision that added it: a manifest that provides
	// it needs contract_revision_min at least this revision.
	Since Since
	// Diagnostic: the contract checks the plugin system itself. The core
	// never offers it to a product plugin (only DiagnosticPlugins may provide
	// it) and shows its answer only on the plugin's own entry of the page
	// "Erweiterungen" (D-C124 item 3).
	Diagnostic bool
	// Built: the core has a decoder for its answers.
	Built bool
}

// DiagnosticPlugins are the plugins that may provide a diagnostic contract.
var DiagnosticPlugins = []string{"probe"}

// ProviderContracts lists the definitions of contract section 11.
var ProviderContracts = []ProviderContract{
	{ID: "network.connectivity", Version: 1, Needs: "host.read:network", OwnRead: true, Since: v10, Built: true},
	{ID: "files.source", Version: 1, Needs: "files.source", Since: v10},
	{ID: "diagnostic.probe", Version: 1, Needs: "system.read", Since: v11, Diagnostic: true, Built: true},
}

// LookupPoint returns the extension point with this id.
func LookupPoint(id string) (Point, bool) {
	for _, p := range Points {
		if p.ID == id {
			return p, true
		}
	}
	return Point{}, false
}

// LookupElement returns the element with this id.
func LookupElement(id string) (Element, bool) {
	for _, e := range Elements {
		if e.ID == id {
			return e, true
		}
	}
	return Element{}, false
}

// AcceptsSections reports whether a core page accepts sections (C-2).
func AcceptsSections(page string) bool {
	for _, p := range SectionPages {
		if p.ID == page {
			return true
		}
	}
	return false
}

// LookupObject returns the core object with this id (C-3).
func LookupObject(id string) (Object, bool) {
	for _, o := range ActionObjects {
		if o.ID == id {
			return o, true
		}
	}
	return Object{}, false
}

// LookupProviderContract returns the provider contract with this id.
func LookupProviderContract(id string) (ProviderContract, bool) {
	for _, c := range ProviderContracts {
		if c.ID == id {
			return c, true
		}
	}
	return ProviderContract{}, false
}
