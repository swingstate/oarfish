// Package manifest is the strict decoder of a plugin manifest (ADR 0015 P3,
// manifest_schema 1) and of the plugin's two locale files (contract section
// 5). A manifest is a request, not an authority: the decoder only says
// whether it is well formed and within the contract and the vocabulary. Every
// refusal has a typed code (see codes.go); the decoder never cuts, repairs or
// guesses.
//
// Nothing in the running service uses this package yet (G8.1); the plugin
// host of G8.3 does.
package manifest

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
	"github.com/swingstate/oarfish/backend/internal/unitname"
)

// Schema is the manifest_schema this decoder knows.
const Schema = 1

// Bounds that the documents do not fix; each is a choice of G8.1 (ADR 0015
// A3) and refused with CodeTooMany when exceeded.
const (
	maxDepth          = 6
	maxCapabilities   = 16
	maxPackages       = 8
	maxSoftware       = 8
	maxContributions  = 16
	maxPlatformList   = 16
	maxKeyLen         = 96
	maxLocaleKeys     = 512
	maxTextChars      = 500 // a locale value; the longest element text (C-4)
	maxVersionLen     = 32
	maxStateBytes     = 1 << 20 // ADR 0015 P6: at most 1 MiB
	localeFileGerman  = "de.json"
	localeFileEnglish = "en.json"
)

// Manifest is a decoded, valid manifest.
type Manifest struct {
	Schema        int
	ID            string
	Version       string
	Publisher     string
	NameKey       string
	SummaryKey    string
	API           API
	Platforms     Platforms
	Capabilities  []CapabilityRequest
	Packages      []PackageRequest
	HostSoftware  []string
	HostTouches   []string
	Effects       []string
	Contributions []Contribution
	Sandbox       string
	StateMaxBytes int
	KeepsPackages bool
	// Texts are the two locale files, by language ("de", "en").
	Texts map[string]map[string]string
}

// API is the member api.
type API struct {
	ContractMin, ContractMax, ContractRevisionMin int
	ProtocolMin, ProtocolMax                      int
}

// Platforms is the member platforms.
type Platforms struct {
	Arch, OSAdapters, Boards, Requires []string
}

// CapabilityRequest is one entry of capabilities.
type CapabilityRequest struct{ ID, ReasonKey string }

// PackageRequest is one entry of system_packages.
type PackageRequest struct{ Ref, Need string }

// Contribution is one entry of contributions. Which fields are set depends on
// Point: page (Group, View), section (Page, View), dashboard.card and
// settings.section (View), provider (Contract, ContractVersion), object.action
// (Object, LabelKey and either View or Action).
type Contribution struct {
	Point           string
	Group           string
	Page            string
	View            string
	Contract        string
	ContractVersion int
	Object          string
	LabelKey        string
	Action          string
}

// Supported is what the decoding core supports; Product is this build.
type Supported struct {
	Contract, Revision, Protocol int
}

// Product is the contract and protocol of this build.
var Product = Supported{Contract: contract.Version, Revision: contract.Revision, Protocol: contract.PluginProtocol}

var (
	reID      = regexp.MustCompile(`^[a-z][a-z0-9]{1,23}$`)
	reVersion = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)
	reName    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)  // view, action
	reRef     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`) // package and software refs
	reKeyTail = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)*$`)
)

// Decode decodes the manifest data and the locale files it names, which are
// read from texts (the plugin's embedded files). v is the vocabulary and s
// the contract and protocol of the core.
func Decode(data []byte, texts fs.FS, v *vocab.Vocabulary, s Supported) (*Manifest, error) {
	if len(data) > contract.Limits.ManifestBytes {
		return nil, refuse(CodeTooLarge, "")
	}
	root, err := strictjson.Parse(data, maxDepth)
	if err != nil {
		return nil, fromJSON(err)
	}
	d := &decoder{v: v, s: s}
	m, err := d.manifest(root)
	if err != nil {
		return nil, err
	}
	if err := d.locales(m, texts); err != nil {
		return nil, err
	}
	return m, nil
}

type decoder struct {
	v *vocab.Vocabulary
	s Supported
}

var topMembers = []string{
	"manifest_schema", "id", "version", "publisher", "name_key", "summary_key", "api", "platforms",
	"capabilities", "system_packages", "host", "effects", "contributions", "texts", "sandbox", "state", "removal",
}

func (d *decoder) manifest(root *strictjson.Value) (*Manifest, error) {
	f, err := root.Fields("", topMembers, topMembers)
	if err != nil {
		return nil, fromJSON(err)
	}
	m := &Manifest{}

	// The schema first: a manifest of an unknown schema is incompatible, and
	// nothing else of it is read.
	schema, err := f["manifest_schema"].Int(".manifest_schema", 0, 1<<31)
	if err != nil {
		return nil, fromJSON(err)
	}
	if schema != Schema {
		return nil, refuse(CodeSchema, ".manifest_schema")
	}
	m.Schema = int(schema)

	if m.ID, err = text(f["id"], ".id"); err != nil {
		return nil, err
	}
	if strings.Contains(m.ID, ".") {
		return nil, refuse(CodeIDReserved, ".id") // <publisher>.<name> is for external plugins (P11)
	}
	if !reID.MatchString(m.ID) {
		return nil, refuse(CodeID, ".id")
	}
	if m.Version, err = text(f["version"], ".version"); err != nil {
		return nil, err
	}
	if len(m.Version) > maxVersionLen || !reVersion.MatchString(m.Version) {
		return nil, refuse(CodeVersion, ".version")
	}
	if m.Publisher, err = text(f["publisher"], ".publisher"); err != nil {
		return nil, err
	}
	if !slices.Contains(vocab.Publishers, m.Publisher) {
		return nil, refuse(CodePublisher, ".publisher")
	}
	if m.NameKey, err = d.key(m, f["name_key"], ".name_key"); err != nil {
		return nil, err
	}
	if m.SummaryKey, err = d.key(m, f["summary_key"], ".summary_key"); err != nil {
		return nil, err
	}
	if err := d.api(m, f["api"]); err != nil {
		return nil, err
	}
	if err := d.platforms(m, f["platforms"]); err != nil {
		return nil, err
	}
	if err := d.capabilities(m, f["capabilities"]); err != nil {
		return nil, err
	}
	if err := d.packages(m, f["system_packages"]); err != nil {
		return nil, err
	}
	if err := d.host(m, f["host"]); err != nil {
		return nil, err
	}
	if m.Effects, err = d.closedList(f["effects"], ".effects", d.v.Effects, len(d.v.Effects), CodeEffect); err != nil {
		return nil, err
	}
	if err := d.packageEffects(m); err != nil {
		return nil, err
	}
	if err := d.contributions(m, f["contributions"]); err != nil {
		return nil, err
	}
	if err := d.texts(f["texts"]); err != nil {
		return nil, err
	}
	if m.Sandbox, err = text(f["sandbox"], ".sandbox"); err != nil {
		return nil, err
	}
	if !slices.Contains(d.v.Sandboxes, m.Sandbox) {
		return nil, refuse(CodeSandbox, ".sandbox")
	}
	st, err := f["state"].Fields(".state", []string{"max_bytes"}, []string{"max_bytes"})
	if err != nil {
		return nil, fromJSON(err)
	}
	n, err := st["max_bytes"].Int(".state.max_bytes", 0, 1<<40)
	if err != nil {
		return nil, fromJSON(err)
	}
	if n > maxStateBytes {
		return nil, refuse(CodeStateTooLarge, ".state.max_bytes")
	}
	m.StateMaxBytes = int(n)
	rm, err := f["removal"].Fields(".removal", []string{"keeps_system_packages"}, []string{"keeps_system_packages"})
	if err != nil {
		return nil, fromJSON(err)
	}
	if m.KeepsPackages, err = flag(rm["keeps_system_packages"], ".removal.keeps_system_packages"); err != nil {
		return nil, err
	}
	// A system package is never removed with the plugin (ADR 0015 P6,
	// ORB-TS-008); false would promise what the core never does.
	if !m.KeepsPackages {
		return nil, refuse(CodeRemoval, ".removal.keeps_system_packages")
	}
	return m, nil
}

var apiMembers = []string{"contract_min", "contract_max", "contract_revision_min", "plugin_protocol_min", "plugin_protocol_max"}

func (d *decoder) api(m *Manifest, v *strictjson.Value) error {
	f, err := v.Fields(".api", apiMembers, apiMembers)
	if err != nil {
		return fromJSON(err)
	}
	get := func(name string) (int, error) {
		n, err := f[name].Int(".api."+name, 0, 1<<20)
		return int(n), fromJSON(err)
	}
	a := &m.API
	for _, x := range []struct {
		name string
		dst  *int
	}{{"contract_min", &a.ContractMin}, {"contract_max", &a.ContractMax}, {"contract_revision_min", &a.ContractRevisionMin}, {"plugin_protocol_min", &a.ProtocolMin}, {"plugin_protocol_max", &a.ProtocolMax}} {
		n, err := get(x.name)
		if err != nil {
			return err
		}
		*x.dst = n
	}
	if a.ContractMin < 1 || a.ContractMin > a.ContractMax {
		return refuse(CodeContractRange, ".api")
	}
	// Contract section 13 rule 4: the core's version is in the range, and if
	// it is contract_max, its revision is at least contract_revision_min.
	if d.s.Contract < a.ContractMin || d.s.Contract > a.ContractMax ||
		(d.s.Contract == a.ContractMax && d.s.Revision < a.ContractRevisionMin) {
		return refuse(CodeContractUnsupported, ".api")
	}
	if a.ProtocolMin < 1 || a.ProtocolMin > a.ProtocolMax {
		return refuse(CodeProtocolRange, ".api")
	}
	if d.s.Protocol < a.ProtocolMin || d.s.Protocol > a.ProtocolMax {
		return refuse(CodeProtocolUnsupported, ".api")
	}
	return nil
}

var platformMembers = []string{"arch", "os_adapters", "boards", "requires"}

func (d *decoder) platforms(m *Manifest, v *strictjson.Value) error {
	f, err := v.Fields(".platforms", platformMembers, platformMembers)
	if err != nil {
		return fromJSON(err)
	}
	p := &m.Platforms
	if p.Arch, err = d.closedList(f["arch"], ".platforms.arch", d.v.Arch, maxPlatformList, CodeArch); err != nil {
		return err
	}
	if p.OSAdapters, err = d.closedList(f["os_adapters"], ".platforms.os_adapters", d.v.OSAdapters, maxPlatformList, CodeOSAdapter); err != nil {
		return err
	}
	if p.Requires, err = d.closedList(f["requires"], ".platforms.requires", d.v.Detected, maxPlatformList, CodeDetected); err != nil {
		return err
	}
	boards, err := strings1(f["boards"], ".platforms.boards", maxPlatformList)
	if err != nil {
		return err
	}
	if len(boards) == 1 && boards[0] == "*" {
		p.Boards = boards
	} else {
		for i, b := range boards {
			if !slices.Contains(d.v.Boards, b) {
				return refuse(CodeBoard, ".platforms.boards["+itoa(i)+"]")
			}
		}
		p.Boards = boards
	}
	// A plugin that runs nowhere is not a plugin.
	if len(p.Arch) == 0 || len(p.OSAdapters) == 0 || len(p.Boards) == 0 {
		return refuse(CodeEmptyList, ".platforms")
	}
	return nil
}

func (d *decoder) capabilities(m *Manifest, v *strictjson.Value) error {
	items, err := v.List(".capabilities", maxCapabilities)
	if err != nil {
		return fromJSON(err)
	}
	seen := map[string]bool{}
	for i, it := range items {
		path := ".capabilities[" + itoa(i) + "]"
		f, err := it.Fields(path, []string{"id", "reason_key"}, []string{"id", "reason_key"})
		if err != nil {
			return fromJSON(err)
		}
		id, err := text(f["id"], path+".id")
		if err != nil {
			return err
		}
		if vocab.IsForbidden(id) {
			return refuse(CodeCapabilityForbidden, path+".id")
		}
		c, param, ok := d.v.LookupCapability(id)
		if !ok {
			return refuse(CodeCapabilityUnknown, path+".id")
		}
		switch c.Param {
		case vocab.ParamDomain:
			if !slices.Contains(vocab.HostDomains, param) {
				return refuse(CodeCapabilityUnknown, path+".id")
			}
		case vocab.ParamUnit:
			if !unitname.Valid(param) {
				return refuse(CodeCapabilityUnknown, path+".id")
			}
		case vocab.ParamPackage:
			if _, ok := d.v.LookupPackage(param); !ok {
				return refuse(CodePackageRef, path+".id")
			}
		}
		if seen[id] {
			return refuse(CodeDuplicateEntry, path+".id")
		}
		seen[id] = true
		reason, err := d.key(m, f["reason_key"], path+".reason_key")
		if err != nil {
			return err
		}
		m.Capabilities = append(m.Capabilities, CapabilityRequest{ID: id, ReasonKey: reason})
	}
	return nil
}

func (d *decoder) packages(m *Manifest, v *strictjson.Value) error {
	items, err := v.List(".system_packages", maxPackages)
	if err != nil {
		return fromJSON(err)
	}
	seen := map[string]bool{}
	for i, it := range items {
		path := ".system_packages[" + itoa(i) + "]"
		f, err := it.Fields(path, []string{"ref", "need"}, []string{"ref", "need"})
		if err != nil {
			return fromJSON(err)
		}
		ref, err := text(f["ref"], path+".ref")
		if err != nil {
			return err
		}
		if _, ok := d.v.LookupPackage(ref); !ok {
			return refuse(CodePackageRef, path+".ref")
		}
		if seen[ref] {
			return refuse(CodeDuplicateEntry, path+".ref")
		}
		seen[ref] = true
		need, err := text(f["need"], path+".need")
		if err != nil {
			return err
		}
		if !slices.Contains(vocab.PackageNeeds, need) {
			return refuse(CodePackageNeed, path+".need")
		}
		m.Packages = append(m.Packages, PackageRequest{Ref: ref, Need: need})
	}
	return nil
}

func (d *decoder) host(m *Manifest, v *strictjson.Value) error {
	f, err := v.Fields(".host", []string{"software", "touches"}, []string{"software", "touches"})
	if err != nil {
		return fromJSON(err)
	}
	sw, err := strings1(f["software"], ".host.software", maxSoftware)
	if err != nil {
		return err
	}
	for i, s := range sw {
		if !reRef.MatchString(s) || !d.v.HasSoftware(s) {
			return refuse(CodeSoftwareRef, ".host.software["+itoa(i)+"]")
		}
		if slices.Contains(sw[:i], s) {
			return refuse(CodeDuplicateEntry, ".host.software["+itoa(i)+"]")
		}
	}
	m.HostSoftware = sw
	m.HostTouches, err = d.closedList(f["touches"], ".host.touches", d.v.Touches, len(d.v.Touches), CodeTouch)
	return err
}

// packageEffects: effects and touches are checked against the package table,
// not only declared (ADR 0015 P3, F7). A manifest that is narrower than a
// package it installs is invalid.
func (d *decoder) packageEffects(m *Manifest) error {
	for i, p := range m.Packages {
		entry, _ := d.v.LookupPackage(p.Ref)
		for _, t := range entry.Touches {
			if !slices.Contains(m.HostTouches, t) {
				return refuse(CodeNarrowerThanPackage, ".system_packages["+itoa(i)+"]")
			}
		}
		for _, e := range entry.Effects {
			if !slices.Contains(m.Effects, e) {
				return refuse(CodeNarrowerThanPackage, ".system_packages["+itoa(i)+"]")
			}
		}
	}
	return nil
}

var contributionMembers = map[string][]string{
	contract.PointPage:            {"point", "group", "view"},
	contract.PointSection:         {"point", "page", "view"},
	contract.PointDashboardCard:   {"point", "view"},
	contract.PointSettingsSection: {"point", "view"},
	contract.PointProvider:        {"point", "contract", "contract_version"},
}

var objectActionMembers = []string{"point", "object", "label_key", "view", "action"}

func (d *decoder) contributions(m *Manifest, v *strictjson.Value) error {
	items, err := v.List(".contributions", maxContributions)
	if err != nil {
		return fromJSON(err)
	}
	if len(items) == 0 {
		return refuse(CodeEmptyList, ".contributions")
	}
	count := map[string]int{}
	for i, it := range items {
		path := ".contributions[" + itoa(i) + "]"
		if it.Kind != strictjson.Object {
			return refuse(CodeWrongType, path)
		}
		var pv *strictjson.Value
		for _, mem := range it.Members {
			if mem.Name == "point" {
				pv = mem.Value
			}
		}
		if pv == nil {
			return refuse(CodeMissingMember, path+".point")
		}
		point, err := text(pv, path+".point")
		if err != nil {
			return err
		}
		pt, ok := contract.LookupPoint(point)
		if !ok {
			return refuse(CodePointUnknown, path+".point")
		}
		c := Contribution{Point: point}
		if point == contract.PointObjectAction {
			f, err := it.Fields(path, objectActionMembers, []string{"point", "object", "label_key"})
			if err != nil {
				return fromJSON(err)
			}
			if c.Object, err = text(f["object"], path+".object"); err != nil {
				return err
			}
			o, ok := contract.LookupObject(c.Object)
			if !ok {
				return refuse(CodeObjectUnknown, path+".object")
			}
			if o.Reserved != "" {
				return refuse(CodeObjectReserved, path+".object")
			}
			if c.LabelKey, err = d.key(m, f["label_key"], path+".label_key"); err != nil {
				return err
			}
			_, hasView := f["view"]
			_, hasAction := f["action"]
			if hasView == hasAction {
				return refuse(CodeContributionShape, path) // exactly one of view and action
			}
			if hasView {
				if c.View, err = name(f["view"], path+".view"); err != nil {
					return err
				}
			} else if c.Action, err = name(f["action"], path+".action"); err != nil {
				return err
			}
			count[point+"/"+c.Object]++
			if count[point+"/"+c.Object] > contract.Limits.ObjectActionsPerKind {
				return refuse(CodeContributionLimit, path)
			}
		} else {
			names := contributionMembers[point]
			f, err := it.Fields(path, names, names)
			if err != nil {
				return fromJSON(err)
			}
			if vv, ok := f["view"]; ok {
				if c.View, err = name(vv, path+".view"); err != nil {
					return err
				}
			}
			key := point
			switch point {
			case contract.PointPage:
				if c.Group, err = text(f["group"], path+".group"); err != nil {
					return err
				}
				if !slices.Contains(contract.NavGroups, c.Group) {
					return refuse(CodeNavGroup, path+".group")
				}
				if count[point]+1 > contract.Limits.PageNavEntries {
					return refuse(CodeContributionLimit, path)
				}
			case contract.PointSection:
				if c.Page, err = text(f["page"], path+".page"); err != nil {
					return err
				}
				if !contract.AcceptsSections(c.Page) {
					return refuse(CodePageNotAccepting, path+".page")
				}
				key = point + "/" + c.Page
				if count[key]+1 > contract.Limits.SectionPerPage {
					return refuse(CodeContributionLimit, path)
				}
			case contract.PointDashboardCard:
				if count[point]+1 > contract.Limits.CardsPerPlugin {
					return refuse(CodeContributionLimit, path)
				}
			case contract.PointSettingsSection:
				if count[point]+1 > contract.Limits.SettingsPerPlugin {
					return refuse(CodeContributionLimit, path)
				}
			case contract.PointProvider:
				if c.Contract, err = text(f["contract"], path+".contract"); err != nil {
					return err
				}
				n, err := f["contract_version"].Int(path+".contract_version", 0, 1<<20)
				if err != nil {
					return fromJSON(err)
				}
				c.ContractVersion = int(n)
				pc, ok := contract.LookupProviderContract(c.Contract)
				if !ok || pc.Version != c.ContractVersion {
					return refuse(CodeProviderContract, path+".contract")
				}
				// a contract of a later revision needs that revision (section 13
				// rule 4); a diagnostic contract is never offered to a product
				// plugin (D-C124 item 3)
				if m.API.ContractRevisionMin < pc.Since.Revision && m.API.ContractMax == pc.Since.Version ||
					pc.Diagnostic && !slices.Contains(contract.DiagnosticPlugins, m.ID) {
					return refuse(CodeProviderContract, path+".contract")
				}
				key = point + "/" + c.Contract
				if count[key]+1 > contract.Limits.ProvidersPerContract {
					return refuse(CodeContributionLimit, path)
				}
			}
			count[key]++
		}
		if err := d.needs(m, pt, c, path); err != nil {
			return err
		}
		m.Contributions = append(m.Contributions, c)
	}
	return nil
}

// needs checks the column "Needs" of table C-1 against the capabilities the
// manifest declares (the declaration is a request; the grant is the root
// side's).
func (d *decoder) needs(m *Manifest, pt contract.Point, c Contribution, path string) error {
	switch pt.Need {
	case contract.NeedAny:
		if len(m.Capabilities) == 0 {
			return refuse(CodeContributionNeeds, path)
		}
	case contract.NeedRead:
		if !d.hasRead(m, "") {
			return refuse(CodeContributionNeeds, path)
		}
	case contract.NeedProviderContract:
		pc, _ := contract.LookupProviderContract(c.Contract)
		has := false
		for _, r := range m.Capabilities {
			if r.ID == pc.Needs {
				has = true
			}
		}
		if !has || (pc.OwnRead && !d.hasRead(m, pc.Needs)) {
			return refuse(CodeContributionNeeds, path)
		}
	}
	return nil
}

// hasRead reports whether the manifest declares a read capability other than
// except.
func (d *decoder) hasRead(m *Manifest, except string) bool {
	for _, r := range m.Capabilities {
		if r.ID == except {
			continue
		}
		if c, _, ok := d.v.LookupCapability(r.ID); ok && c.Read {
			return true
		}
	}
	return false
}

func (d *decoder) texts(v *strictjson.Value) error {
	f, err := v.Fields(".texts", []string{"de", "en"}, []string{"de", "en"})
	if err != nil {
		return fromJSON(err)
	}
	for lang, want := range map[string]string{"de": localeFileGerman, "en": localeFileEnglish} {
		got, err := text(f[lang], ".texts."+lang)
		if err != nil {
			return err
		}
		if got != want {
			return refuse(CodeTexts, ".texts."+lang)
		}
	}
	return nil
}

// locales reads both locale files, checks them and checks that they have the
// same keys and hold every key the manifest names.
func (d *decoder) locales(m *Manifest, texts fs.FS) error {
	m.Texts = map[string]map[string]string{}
	prefix := "plg." + m.ID + "."
	for _, lang := range []string{"de", "en"} {
		path := ".texts." + lang
		data, err := fs.ReadFile(texts, lang+".json")
		if err != nil {
			return refuse(CodeLocaleMissing, path)
		}
		if len(data) > contract.Limits.LocaleBytes {
			return refuse(CodeLocaleTooLarge, path)
		}
		root, err := strictjson.Parse(data, 2)
		if err != nil {
			return refuseAt(fromJSON(err), path)
		}
		if root.Kind != strictjson.Object {
			return refuse(CodeLocaleInvalid, path)
		}
		if len(root.Members) > maxLocaleKeys {
			return refuse(CodeTooMany, path)
		}
		t := make(map[string]string, len(root.Members))
		for _, mem := range root.Members {
			if !validKey(mem.Name, prefix) {
				return refuse(CodeKey, path)
			}
			if mem.Value.Kind != strictjson.String || !validText(mem.Value.Str) {
				return refuse(CodeLocaleInvalid, path)
			}
			t[mem.Name] = mem.Value.Str
		}
		m.Texts[lang] = t
	}
	de, en := m.Texts["de"], m.Texts["en"]
	if len(de) != len(en) {
		return refuse(CodeLocaleKeysDiffer, ".texts")
	}
	for k := range de {
		if _, ok := en[k]; !ok {
			return refuse(CodeLocaleKeysDiffer, ".texts")
		}
	}
	for _, k := range m.namedKeys() {
		if _, ok := de[k]; !ok {
			return refuse(CodeLocaleKeyMissing, ".texts")
		}
	}
	return nil
}

func (m *Manifest) namedKeys() []string {
	keys := []string{m.NameKey, m.SummaryKey}
	for _, c := range m.Capabilities {
		keys = append(keys, c.ReasonKey)
	}
	for _, c := range m.Contributions {
		if c.LabelKey != "" {
			keys = append(keys, c.LabelKey)
		}
	}
	return keys
}

// key reads a text key of the plugin: plg.<id>.<tail>.
func (d *decoder) key(m *Manifest, v *strictjson.Value, path string) (string, error) {
	k, err := text(v, path)
	if err != nil {
		return "", err
	}
	if !validKey(k, "plg."+m.ID+".") {
		return "", refuse(CodeKey, path)
	}
	return k, nil
}

func validKey(k, prefix string) bool {
	tail, ok := strings.CutPrefix(k, prefix)
	return ok && len(k) <= maxKeyLen && reKeyTail.MatchString(tail)
}

// validText: plain text without control characters and without markup
// (contract section 5), at most maxTextChars characters.
func validText(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > maxTextChars {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || r == '<' || r == '>' || r == utf8.RuneError || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

// closedList reads an array of distinct strings, each from set.
func (d *decoder) closedList(v *strictjson.Value, path string, set []string, max int, code Code) ([]string, error) {
	items, err := strings1(v, path, max)
	if err != nil {
		return nil, err
	}
	for i, s := range items {
		if !slices.Contains(set, s) {
			return nil, refuse(code, path+"["+itoa(i)+"]")
		}
		if slices.Contains(items[:i], s) {
			return nil, refuse(CodeDuplicateEntry, path+"["+itoa(i)+"]")
		}
	}
	return items, nil
}

func strings1(v *strictjson.Value, path string, max int) ([]string, error) {
	items, err := v.List(path, max)
	if err != nil {
		return nil, fromJSON(err)
	}
	out := make([]string, 0, len(items))
	for i, it := range items {
		s, err := text(it, path+"["+itoa(i)+"]")
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func text(v *strictjson.Value, path string) (string, error) {
	s, err := v.Text(path)
	return s, fromJSON(err)
}

func flag(v *strictjson.Value, path string) (bool, error) {
	b, err := v.Flag(path)
	return b, fromJSON(err)
}

func name(v *strictjson.Value, path string) (string, error) {
	s, err := text(v, path)
	if err != nil {
		return "", err
	}
	if !reName.MatchString(s) {
		return "", refuse(CodeName, path)
	}
	return s, nil
}

func itoa(i int) string {
	const digits = "0123456789"
	if i < 10 {
		return digits[i : i+1]
	}
	return itoa(i/10) + digits[i%10:i%10+1]
}
