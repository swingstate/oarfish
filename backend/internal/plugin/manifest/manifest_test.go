package manifest

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
)

const probeDir = "builtin/probe"

func product(t testing.TB) *vocab.Vocabulary {
	t.Helper()
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func readFile(t testing.TB, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(rel)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func probeFiles(t testing.TB) (manifest []byte, texts fstest.MapFS) {
	t.Helper()
	return readFile(t, filepath.Join(probeDir, "manifest.json")), fstest.MapFS{
		"de.json": {Data: readFile(t, filepath.Join(probeDir, "de.json"))},
		"en.json": {Data: readFile(t, filepath.Join(probeDir, "en.json"))},
	}
}

// edit decodes data loosely, applies f and encodes it again.
func edit(t testing.TB, data []byte, f func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	f(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func obj(m map[string]any, k string) map[string]any { return m[k].(map[string]any) }

func TestProbeManifestDecodes(t *testing.T) {
	data, texts := probeFiles(t)
	m, err := Decode(data, texts, product(t), Product)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "probe" || len(m.Contributions) != 7 || m.Contributions[0].View != "start" || m.Contributions[2].Point != "dashboard.card" ||
		m.Contributions[4].Contract != "diagnostic.probe" || m.Contributions[5].Object != "service" {
		t.Fatalf("unexpected %+v", m)
	}
	if len(m.Texts["de"]) != len(m.Texts["en"]) || m.Texts["de"]["plg.probe.name"] == "" {
		t.Fatal("texts")
	}
}

// The example of PLUGIN_AUTHORING.md section 3 is the probe manifest.
func TestAuthoringGuideShowsTheProbeManifest(t *testing.T) {
	doc := string(readFile(t, "../../../../docs/PLUGIN_AUTHORING.md"))
	block := jsonBlocks(doc)
	if len(block) != 1 {
		t.Fatalf("found %d json blocks in the guide, want 1", len(block))
	}
	data, _ := probeFiles(t)
	var a, b any
	if err := json.Unmarshal([]byte(block[0]), &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &b); err != nil {
		t.Fatal(err)
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Errorf("the guide's manifest differs from builtin/probe/manifest.json:\n%s\n%s", ja, jb)
	}
}

func jsonBlocks(doc string) []string {
	re := regexp.MustCompile("(?s)```json\n(.*?)```")
	var out []string
	for _, m := range re.FindAllStringSubmatch(doc, -1) {
		out = append(out, m[1])
	}
	return out
}

// testVocabulary adds, for this test only, the ids that the examples of ADR
// 0015 name and that belong to G9, G10 and G11, and the package and software
// entries and the detected capability that the Tailscale example needs. The product vocabulary does
// not have them (AGENT_RULES 6.3).
func testVocabulary(t testing.TB) *vocab.Vocabulary {
	v := product(t)
	v.Capabilities = append(v.Capabilities,
		vocab.Capability{ID: "tailscale.read", Read: true, Privileged: true},
		vocab.Capability{ID: "tailscale.control", Privileged: true},
		vocab.Capability{ID: "container.read", Read: true, Privileged: true},
		vocab.Capability{ID: "container.control", Privileged: true},
		vocab.Capability{ID: "container.deploy", Privileged: true},
		vocab.Capability{ID: "container.create", Privileged: true},
		vocab.Capability{ID: "registry.credentials", Privileged: true},
		vocab.Capability{ID: "ai.context.read", Read: true},
	)
	v.Packages = append(v.Packages, vocab.Package{
		Ref:     "tailscale",
		Touches: []string{"package", "unit_state", "interface", "routes", "dns", "firewall"},
		Effects: []string{"network_interface", "outbound_connections", "routes", "dns", "firewall", "system_service"},
	})
	v.Software = append(v.Software, vocab.Software{Ref: "tailscale"})
	return v
}

// localesFor makes two locale files with every key a manifest names.
func localesFor(t testing.TB, data []byte) fstest.MapFS {
	t.Helper()
	re := regexp.MustCompile(`"(plg\.[a-z0-9_.]+)"`)
	m := map[string]string{}
	for _, k := range re.FindAllStringSubmatch(string(data), -1) {
		m[k[1]] = "Text"
	}
	b, _ := json.Marshal(m)
	return fstest.MapFS{"de.json": {Data: b}, "en.json": {Data: b}}
}

// The example manifest of ADR 0015 P3 decodes with the test vocabulary and,
// since G9.2 built its ids, with the product vocabulary.
func TestADRExampleDecodes(t *testing.T) {
	doc := string(readFile(t, "../../../../docs/adr/0015-plugin-system.md"))
	blocks := jsonBlocks(doc)
	if len(blocks) != 1 {
		t.Fatalf("found %d json blocks in ADR 0015, want 1", len(blocks))
	}
	data := []byte(blocks[0])
	if _, err := Decode(data, localesFor(t, data), testVocabulary(t), Product); err != nil {
		t.Fatalf("the ADR's example does not decode with the test vocabulary: %v", err)
	}
	if _, err := Decode(data, localesFor(t, data), product(t), Product); err != nil {
		t.Fatalf("the ADR's example does not decode with the product vocabulary: %v", err)
	}
	// The F7 rule: the same manifest without "firewall" in effects is
	// narrower than its package.
	narrow := edit(t, data, func(m map[string]any) {
		m["effects"] = []any{"network_interface", "outbound_connections", "routes", "dns", "system_service"}
	})
	if c := codeOf(t, narrow, localesFor(t, narrow), testVocabulary(t)); c != CodeNarrowerThanPackage {
		t.Fatalf("got %s", c)
	}
}

func codeOf(t testing.TB, data []byte, texts fs.FS, v *vocab.Vocabulary) Code {
	t.Helper()
	m, err := Decode(data, texts, v, Product)
	if err == nil {
		if m == nil {
			t.Fatal("nil manifest without error")
		}
		return ""
	}
	c := CodeOf(err)
	if c == "" {
		t.Fatalf("error is not a refusal: %v", err)
	}
	return c
}

type refusalCase struct {
	name string
	code Code
	data func(t testing.TB, base []byte) []byte
	// texts changes the locale files; nil keeps probe's.
	texts func(t testing.TB, de, en []byte) (newDE, newEN []byte, drop string)
	// vocab changes the vocabulary; nil keeps the product's.
	vocab func(v *vocab.Vocabulary)
	// supported changes the core's versions.
	supported *Supported
}

func set(path string, val any) func(testing.TB, []byte) []byte {
	return func(t testing.TB, base []byte) []byte {
		return edit(t, base, func(m map[string]any) {
			parts := strings.Split(path, ".")
			cur := m
			for _, p := range parts[:len(parts)-1] {
				cur = obj(cur, p)
			}
			if val == nil {
				delete(cur, parts[len(parts)-1])
			} else {
				cur[parts[len(parts)-1]] = val
			}
		})
	}
}

func raw(f func(s string) string) func(testing.TB, []byte) []byte {
	return func(_ testing.TB, base []byte) []byte { return []byte(f(string(base))) }
}

func contributions(c ...any) func(testing.TB, []byte) []byte { return set("contributions", c) }

func capabilities(ids ...string) func(testing.TB, []byte) []byte {
	var list []any
	for _, id := range ids {
		list = append(list, map[string]any{"id": id, "reason_key": "plg.probe.why.system_read"})
	}
	if list == nil {
		list = []any{}
	}
	return set("capabilities", list)
}

func page() map[string]any {
	return map[string]any{"point": "page", "group": "system", "view": "start"}
}

var refusalCases = []refusalCase{
	// Form and JSON.
	{name: "too large", code: CodeTooLarge, data: raw(func(s string) string { return s + strings.Repeat(" ", 16<<10) })},
	{name: "not utf8", code: CodeUTF8, data: raw(func(s string) string { return strings.Replace(s, "0.2.0", "0.2.\xff", 1) })},
	{name: "syntax", code: CodeSyntax, data: raw(func(s string) string { return strings.Replace(s, `"id":`, `"id"`, 1) })},
	{name: "trailing data", code: CodeTrailing, data: raw(func(s string) string { return s + "{}" })},
	{name: "null", code: CodeNull, data: set("sandbox", json.RawMessage("null"))},
	{name: "duplicate member", code: CodeDuplicate, data: raw(func(s string) string { return strings.Replace(s, `"id": "probe",`, `"id": "probe", "id": "probe",`, 1) })},
	{name: "too deep", code: CodeDepth, data: set("state", map[string]any{"max_bytes": []any{[]any{[]any{[]any{[]any{1}}}}}})},
	{name: "wrong type", code: CodeWrongType, data: set("manifest_schema", "1")},
	{name: "fraction", code: CodeWrongType, data: set("state.max_bytes", 1.5)},
	{name: "unknown member", code: CodeUnknownMember, data: set("plugins", []any{})},
	{name: "wrong case", code: CodeMemberCase, data: raw(func(s string) string { return strings.Replace(s, `"sandbox":`, `"Sandbox":`, 1) })},
	{name: "missing member", code: CodeMissingMember, data: set("removal", nil)},
	{name: "too many", code: CodeTooMany, data: func(t testing.TB, b []byte) []byte {
		var list []any
		for i := 0; i < 17; i++ {
			list = append(list, page())
		}
		return set("contributions", list)(t, b)
	}},
	{name: "empty contributions", code: CodeEmptyList, data: set("contributions", []any{})},
	{name: "empty os adapters", code: CodeEmptyList, data: set("platforms.os_adapters", []any{})},
	{name: "duplicate entry", code: CodeDuplicateEntry, data: set("platforms.arch", []any{"arm64", "arm64"})},
	// Members.
	{name: "schema 2", code: CodeSchema, data: set("manifest_schema", 2)},
	{name: "id upper case", code: CodeID, data: set("id", "Probe")},
	{name: "id too short", code: CodeID, data: set("id", "p")},
	{name: "id reserved form", code: CodeIDReserved, data: set("id", "acme.probe")},
	{name: "version", code: CodeVersion, data: set("version", "0.1")},
	{name: "version leading zero", code: CodeVersion, data: set("version", "0.01.0")},
	{name: "publisher", code: CodePublisher, data: set("publisher", "acme")},
	{name: "key of the core", code: CodeKey, data: set("name_key", "nav.dashboard")},
	{name: "key of another plugin", code: CodeKey, data: set("summary_key", "plg.other.summary")},
	{name: "contract range", code: CodeContractRange, data: set("api.contract_min", 2)},
	{name: "contract too new", code: CodeContractUnsupported, data: func(t testing.TB, b []byte) []byte {
		return set("api.contract_max", 2)(t, set("api.contract_min", 2)(t, b))
	}},
	{name: "contract revision too new", code: CodeContractUnsupported, data: set("api.contract_revision_min", contract.Revision+1)},
	{name: "contract too old for the core", code: CodeContractUnsupported, supported: &Supported{Contract: 2, Revision: 0, Protocol: 1}},
	{name: "protocol range", code: CodeProtocolRange, data: set("api.plugin_protocol_min", 0)},
	{name: "protocol unsupported", code: CodeProtocolUnsupported, data: func(t testing.TB, b []byte) []byte {
		return set("api.plugin_protocol_max", 3)(t, set("api.plugin_protocol_min", 2)(t, b))
	}},
	{name: "arch", code: CodeArch, data: set("platforms.arch", []any{"riscv64"})},
	{name: "os adapter", code: CodeOSAdapter, data: set("platforms.os_adapters", []any{"armbian"})},
	{name: "board", code: CodeBoard, data: set("platforms.boards", []any{"rock-5b"})},
	{name: "star with a board", code: CodeBoard, data: set("platforms.boards", []any{"*", "raspberry-pi-zero-2-w"})},
	{name: "detected capability", code: CodeDetected, data: set("platforms.requires", []any{"wlan"})},
	{name: "capability unknown", code: CodeCapabilityUnknown, data: capabilities("containers.read")},
	{name: "capability G11", code: CodeCapabilityUnknown, data: capabilities("ai.context.read")},
	{name: "capability bad domain", code: CodeCapabilityUnknown, data: capabilities("host.read:everything")},
	{name: "capability bad unit", code: CodeCapabilityUnknown, data: capabilities("service.control:../x")},
	{name: "capability missing parameter", code: CodeCapabilityUnknown, data: capabilities("host.read")},
	{name: "capability with a parameter it has not", code: CodeCapabilityUnknown, data: capabilities("system.read:x")},
	{name: "capability never for a plugin", code: CodeCapabilityForbidden, data: capabilities("system.power")},
	{name: "capability admin", code: CodeCapabilityForbidden, data: capabilities("admin.grant")},
	{name: "capability files", code: CodeCapabilityForbidden, data: capabilities("files.source")},
	{name: "capability not in the MVP", code: CodeCapabilityForbidden, data: capabilities("network.routes.write")},
	{name: "capability twice", code: CodeDuplicateEntry, data: capabilities("system.read", "system.read")},
	{name: "package capability, empty table", code: CodePackageRef, vocab: func(v *vocab.Vocabulary) { v.Packages = nil }, data: capabilities("package.install:tailscale")},
	{name: "package capability of another package", code: CodePackageRef, data: capabilities("package.install:nginx")},
	{name: "package ref", code: CodePackageRef, vocab: func(v *vocab.Vocabulary) { v.Packages = nil }, data: set("system_packages", []any{map[string]any{"ref": "tailscale", "need": "required"}})},
	{name: "package need", code: CodePackageNeed, vocab: func(v *vocab.Vocabulary) { v.Packages = []vocab.Package{{Ref: "demo"}} },
		data: set("system_packages", []any{map[string]any{"ref": "demo", "need": "always"}})},
	{name: "software ref", code: CodeSoftwareRef, data: set("host.software", []any{"docker"})},
	{name: "touch", code: CodeTouch, data: set("host.touches", []any{"kernel"})},
	{name: "effect", code: CodeEffect, data: set("effects", []any{"reboot"})},
	{name: "narrower than package", code: CodeNarrowerThanPackage,
		vocab: func(v *vocab.Vocabulary) {
			v.Packages = []vocab.Package{{Ref: "demo", Touches: []string{"package"}, Effects: []string{"system_service"}}}
		},
		data: set("system_packages", []any{map[string]any{"ref": "demo", "need": "required"}})},
	{name: "point", code: CodePointUnknown, data: contributions(map[string]any{"point": "toolbar", "view": "start"})},
	{name: "nav group", code: CodeNavGroup, data: contributions(map[string]any{"point": "page", "group": "admin", "view": "start"})},
	{name: "page not accepting", code: CodePageNotAccepting, data: contributions(map[string]any{"point": "section", "page": "dashboard", "view": "s"})},
	{name: "object unknown", code: CodeObjectUnknown, data: contributions(map[string]any{"point": "object.action", "object": "user", "label_key": "plg.probe.name", "view": "v"})},
	{name: "object reserved", code: CodeObjectReserved, data: contributions(map[string]any{"point": "object.action", "object": "file", "label_key": "plg.probe.name", "view": "v"})},
	{name: "provider contract", code: CodeProviderContract, data: contributions(map[string]any{"point": "provider", "contract": "storage.backup", "contract_version": 1})},
	{name: "provider contract version", code: CodeProviderContract, data: contributions(map[string]any{"point": "provider", "contract": "network.connectivity", "contract_version": 2})},
	{name: "diagnostic contract below its revision", code: CodeProviderContract, data: func(t testing.TB, b []byte) []byte {
		return contributions(map[string]any{"point": "provider", "contract": "diagnostic.probe", "contract_version": 1})(t, set("api.contract_revision_min", 0)(t, b))
	}},
	{name: "object action with view and action", code: CodeContributionShape, data: contributions(map[string]any{"point": "object.action", "object": "service", "label_key": "plg.probe.name", "view": "v", "action": "a"})},
	{name: "object action with neither", code: CodeContributionShape, data: contributions(map[string]any{"point": "object.action", "object": "service", "label_key": "plg.probe.name"})},
	{name: "member of another point", code: CodeUnknownMember, data: contributions(map[string]any{"point": "dashboard.card", "view": "card", "page": "network"})},
	{name: "two pages", code: CodeContributionLimit, data: contributions(page(), map[string]any{"point": "page", "group": "workload", "view": "other"})},
	{name: "two cards", code: CodeContributionLimit, data: contributions(map[string]any{"point": "dashboard.card", "view": "a"}, map[string]any{"point": "dashboard.card", "view": "b"})},
	{name: "two sections on one page", code: CodeContributionLimit, data: contributions(map[string]any{"point": "section", "page": "network", "view": "a"}, map[string]any{"point": "section", "page": "network", "view": "b"})},
	{name: "two settings sections", code: CodeContributionLimit, data: contributions(map[string]any{"point": "settings.section", "view": "a"}, map[string]any{"point": "settings.section", "view": "b"})},
	{name: "three object actions", code: CodeContributionLimit, data: contributions(
		map[string]any{"point": "object.action", "object": "service", "label_key": "plg.probe.name", "view": "a"},
		map[string]any{"point": "object.action", "object": "service", "label_key": "plg.probe.name", "view": "b"},
		map[string]any{"point": "object.action", "object": "service", "label_key": "plg.probe.name", "view": "c"})},
	{name: "two providers of one contract", code: CodeContributionLimit,
		data: func(t testing.TB, b []byte) []byte {
			b = capabilities("host.read:network", "system.read")(t, b)
			p := map[string]any{"point": "provider", "contract": "network.connectivity", "contract_version": 1}
			return contributions(p, p)(t, b)
		}},
	{name: "page without a capability", code: CodeContributionNeeds, data: capabilities()},
	{name: "card without a read capability", code: CodeContributionNeeds, data: func(t testing.TB, b []byte) []byte {
		return contributions(map[string]any{"point": "dashboard.card", "view": "card"})(t, capabilities("service.control:demo.service")(t, b))
	}},
	{name: "provider without its capability", code: CodeContributionNeeds, data: contributions(map[string]any{"point": "provider", "contract": "network.connectivity", "contract_version": 1})},
	{name: "provider without its own read", code: CodeContributionNeeds, data: func(t testing.TB, b []byte) []byte {
		return contributions(map[string]any{"point": "provider", "contract": "network.connectivity", "contract_version": 1})(t, capabilities("host.read:network")(t, b))
	}},
	{name: "view name", code: CodeName, data: contributions(map[string]any{"point": "page", "group": "system", "view": "Start/../x"})},
	{name: "texts", code: CodeTexts, data: set("texts", map[string]any{"de": "deutsch.json", "en": "en.json"})},
	{name: "sandbox", code: CodeSandbox, data: set("sandbox", "host")},
	{name: "state too large", code: CodeStateTooLarge, data: set("state.max_bytes", 1<<20+1)},
	{name: "removal", code: CodeRemoval, data: set("removal.keeps_system_packages", false)},
	// Locale files.
	{name: "locale missing", code: CodeLocaleMissing, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) { return de, en, "en.json" }},
	{name: "locale too large", code: CodeLocaleTooLarge, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) {
		return append(de, []byte(strings.Repeat(" ", 64<<10))...), en, ""
	}},
	{name: "locale nested", code: CodeLocaleInvalid, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) {
		return []byte(`{"plg.probe.name":{"x":"y"}}`), en, ""
	}},
	{name: "locale markup", code: CodeLocaleInvalid, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) {
		return []byte(strings.Replace(string(de), "Antwortet", "<b>Antwortet</b>", 1)), en, ""
	}},
	{name: "locale control character", code: CodeLocaleInvalid, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) {
		return []byte(strings.Replace(string(de), "Antwortet", `Antw\u0007ortet`, 1)), en, ""
	}},
	{name: "locale empty text", code: CodeLocaleInvalid, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) {
		return []byte(strings.Replace(string(de), `"Antwortet"`, `""`, 1)), en, ""
	}},
	{name: "locale duplicate key", code: CodeDuplicate, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) {
		return []byte(strings.Replace(string(de), "{", `{"plg.probe.name": "x",`, 1)), en, ""
	}},
	{name: "locale foreign key", code: CodeKey, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) {
		return []byte(strings.Replace(string(de), "plg.probe.row.version", "nav.version", 1)), en, ""
	}},
	{name: "locale keys differ", code: CodeLocaleKeysDiffer, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) {
		return []byte(strings.Replace(string(de), "plg.probe.row.version", "plg.probe.row.release", 1)), en, ""
	}},
	{name: "locale key missing", code: CodeLocaleKeyMissing, texts: func(_ testing.TB, de, en []byte) ([]byte, []byte, string) {
		de = []byte(strings.Replace(string(de), "plg.probe.summary", "plg.probe.summary_old", 1))
		en = []byte(strings.Replace(string(en), "plg.probe.summary", "plg.probe.summary_old", 1))
		return de, en, ""
	}},
}

func TestRefusals(t *testing.T) {
	base, texts := probeFiles(t)
	for _, c := range refusalCases {
		t.Run(c.name, func(t *testing.T) {
			data := base
			if c.data != nil {
				data = c.data(t, base)
			}
			tx := fstest.MapFS{"de.json": texts["de.json"], "en.json": texts["en.json"]}
			if c.texts != nil {
				de, en, drop := c.texts(t, texts["de.json"].Data, texts["en.json"].Data)
				tx = fstest.MapFS{"de.json": {Data: de}, "en.json": {Data: en}}
				if drop != "" {
					delete(tx, drop)
				}
			}
			v := product(t)
			if c.vocab != nil {
				c.vocab(v)
			}
			s := Product
			if c.supported != nil {
				s = *c.supported
			}
			_, err := Decode(data, tx, v, s)
			if got := CodeOf(err); got != c.code {
				t.Fatalf("got %q (%v), want %q", got, err, c.code)
			}
			if strings.Contains(err.Error(), "Antwortet") || strings.Contains(err.Error(), "\xff") {
				t.Error("the refusal repeats data")
			}
		})
	}
}

// Every code of the closed set has at least one refusal test, and every
// test names a code of the set.
func TestEveryCodeHasATest(t *testing.T) {
	tested := map[Code]bool{}
	for _, c := range refusalCases {
		if !slices.Contains(AllCodes, c.code) {
			t.Errorf("case %q names a code outside the set: %s", c.name, c.code)
		}
		tested[c.code] = true
	}
	for _, c := range AllCodes {
		if !tested[c] {
			t.Errorf("code %s has no refusal test", c)
		}
	}
	seen := map[Code]bool{}
	for _, c := range AllCodes {
		if seen[c] {
			t.Errorf("code %s twice", c)
		}
		seen[c] = true
	}
}

func TestIncompatibleCodes(t *testing.T) {
	for _, c := range AllCodes {
		want := c == CodeSchema || c == CodeContractUnsupported || c == CodeProtocolUnsupported
		if c.Incompatible() != want {
			t.Errorf("%s: Incompatible() = %v", c, !want)
		}
	}
}

// Accepted variants: what the rules allow must still decode.
func TestAcceptedVariants(t *testing.T) {
	base, texts := probeFiles(t)
	for name, f := range map[string]func(testing.TB, []byte) []byte{
		"a board profile":           set("platforms.boards", []any{"raspberry-pi-zero-2-w"}),
		"a section":                 contributions(page(), map[string]any{"point": "section", "page": "network", "view": "status"}),
		"object action with action": contributions(page(), map[string]any{"point": "object.action", "object": "service", "label_key": "plg.probe.name", "action": "explain"}),
		"settings":                  contributions(page(), map[string]any{"point": "settings.section", "view": "settings"}),
		"contract range 1 to 2":     set("api.contract_max", 2),
		"egress":                    set("sandbox", "egress"),
		"state 1 MiB":               set("state.max_bytes", 1<<20),
		"unit capability":           capabilities("system.read", "service.control:demo.service"),
		"host read":                 capabilities("system.read", "host.read:network"),
	} {
		if c := codeOf(t, f(t, base), texts, product(t)); c != "" {
			t.Errorf("%s: refused with %s", name, c)
		}
	}
}

// The decoder does not depend on the member order.
func TestMemberOrderDoesNotMatter(t *testing.T) {
	base, texts := probeFiles(t)
	reordered := edit(t, base, func(map[string]any) {}) // json.Marshal sorts the members
	if c := codeOf(t, reordered, texts, product(t)); c != "" {
		t.Fatal(c)
	}
}

// A diagnostic provider contract is never offered to a product plugin
// (D-C124 item 3): the probe's files under another id are refused for that
// contribution alone.
func TestDiagnosticContractOnlyForDiagnosticPlugins(t *testing.T) {
	data, texts := probeFiles(t)
	rename := func(b []byte) []byte { return []byte(strings.ReplaceAll(string(b), "plg.probe.", "plg.other.")) }
	other := []byte(strings.Replace(string(rename(data)), `"id": "probe"`, `"id": "other"`, 1))
	otherTexts := fstest.MapFS{}
	for name, f := range texts {
		otherTexts[name] = &fstest.MapFile{Data: rename(f.Data)}
	}
	_, err := Decode(other, otherTexts, product(t), Product)
	if r, ok := err.(*Refusal); !ok || r.Code != CodeProviderContract {
		t.Fatalf("got %v, want %s", err, CodeProviderContract)
	}
	// positive control: without the provider the same files decode
	without := edit(t, other, func(m map[string]any) {
		var keep []any
		for _, c := range m["contributions"].([]any) {
			if c.(map[string]any)["point"] != "provider" {
				keep = append(keep, c)
			}
		}
		m["contributions"] = keep
	})
	if _, err := Decode(without, otherTexts, product(t), Product); err != nil {
		t.Fatal(err)
	}
}
