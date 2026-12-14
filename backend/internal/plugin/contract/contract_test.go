package contract

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func readContract(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "PLUGIN_CONTRACT.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// docTables returns the tables marked "machine-checked", by their name
// ("C-1" ...), each as its header row followed by its body rows.
func docTables(doc string) map[string][][]string {
	lines := strings.Split(doc, "\n")
	re := regexp.MustCompile(`^Table (C-\d+) \(machine-checked\)`)
	out := map[string][][]string{}
	for i, l := range lines {
		m := re.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		j := i + 1
		for j < len(lines) && !strings.HasPrefix(lines[j], "|") {
			j++
		}
		var rows [][]string
		for ; j < len(lines) && strings.HasPrefix(lines[j], "|"); j++ {
			inner := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(lines[j]), "|"), "|")
			var cells []string
			for _, c := range strings.Split(inner, "|") {
				cells = append(cells, strings.TrimSpace(c))
			}
			rows = append(rows, cells)
		}
		if len(rows) >= 2 {
			rows = append(rows[:1], rows[2:]...) // drop the separator row
		}
		out[m[1]] = rows
	}
	return out
}

func tick(s string) string { return "`" + s + "`" }

// dataTables renders the data of this package in the document's shape.
func dataTables() map[string][][]string {
	t := map[string][][]string{}
	t["C-1"] = [][]string{{"Id", "What it is", "Where it appears", "Needs"}}
	for _, p := range Points {
		t["C-1"] = append(t["C-1"], []string{tick(p.ID), p.What, p.Where, p.Needs})
	}
	t["C-2"] = [][]string{{"Page id", "Page", "Accepts sections since"}}
	for _, p := range SectionPages {
		t["C-2"] = append(t["C-2"], []string{tick(p.ID), p.Name, p.Since.String()})
	}
	t["C-3"] = [][]string{{"Object id", "Object", "Page", "Accepts actions since"}}
	for _, o := range ActionObjects {
		since := o.Since.String()
		if o.Reserved != "" {
			since = o.Reserved
		}
		t["C-3"] = append(t["C-3"], []string{tick(o.ID), o.Name, o.Page, since})
	}
	t["C-4"] = [][]string{{"Element", "Renders as", "Fields", "Limits"}}
	for _, e := range Elements {
		t["C-4"] = append(t["C-4"], []string{tick(e.ID), e.RendersAs, e.Fields, e.LimitsCell()})
	}
	t["C-5"] = [][]string{{"Level", "When", "What the person sees"}}
	for _, l := range Levels {
		t["C-5"] = append(t["C-5"], []string{l.Name, l.When, l.Sees})
	}
	t["C-6"] = [][]string{{"Extension point", "Inactive or not installed", "Slow (past the time budget of section 12)", "Failed or invalid answer"}}
	for _, b := range Behaviours {
		t["C-6"] = append(t["C-6"], []string{tick(b.Point), b.Inactive, b.Slow, b.Failed})
	}
	t["C-7"] = [][]string{{"Limit", "Value"}}
	for _, r := range Limits.Rows() {
		t["C-7"] = append(t["C-7"], []string{r[0], r[1]})
	}
	t["C-8"] = [][]string{{"Plugin", "View", "Reason", "Decision"}}
	if len(Exceptions) == 0 {
		t["C-8"] = append(t["C-8"], []string{fmt.Sprintf("(none in version %d.%d)", Version, Revision), "", "", ""})
	}
	for _, e := range Exceptions {
		t["C-8"] = append(t["C-8"], []string{e.Plugin, e.View, e.Reason, e.Decision})
	}
	return t
}

// compare lists every difference between the document and the data, in both
// directions: a table, a row or a cell that is only on one side.
func compare(doc string) []string {
	var diffs []string
	got, want := docTables(doc), dataTables()
	for name := range want {
		if _, ok := got[name]; !ok {
			diffs = append(diffs, name+": table missing in the document")
		}
	}
	for name, rows := range got {
		w, ok := want[name]
		if !ok {
			diffs = append(diffs, name+": machine-checked table without data")
			continue
		}
		if len(rows) != len(w) {
			diffs = append(diffs, fmt.Sprintf("%s: %d rows in the document, %d in the data", name, len(rows), len(w)))
		}
		for i := 0; i < len(rows) && i < len(w); i++ {
			if !slices.Equal(rows[i], w[i]) {
				diffs = append(diffs, fmt.Sprintf("%s row %d:\n doc  %q\n data %q", name, i, rows[i], w[i]))
			}
		}
	}
	// The version line.
	if !strings.Contains(doc, fmt.Sprintf("Contract version **%d**, revision **%d**", Version, Revision)) {
		diffs = append(diffs, "the status line does not name the version and revision of the data")
	}
	return diffs
}

func TestTablesEqualTheDocument(t *testing.T) {
	doc := readContract(t)
	if n := len(docTables(doc)); n != 8 {
		t.Fatalf("found %d machine-checked tables, want 8 (C-1 to C-8)", n)
	}
	for _, d := range compare(doc) {
		t.Error(d)
	}
}

// Negative controls: a changed limit, a changed prose cell, an added row and
// a removed row in the document each fail the comparison.
func TestChangedDocumentFails(t *testing.T) {
	doc := readContract(t)
	for _, c := range []struct{ name, old, new string }{
		{"limit", "| `page` contributions per plugin | 1 navigation entry, 8 views |", "| `page` contributions per plugin | 1 navigation entry, 9 views |"},
		{"manifest size", "| Manifest | 16 KiB |", "| Manifest | 32 KiB |"},
		{"element limit", "| 24 rows; a value 200 characters |", "| 24 rows; a value 300 characters |"},
		{"prose", "| Nothing: no card, no placeholder |", "| Nothing |"},
		{"added row", "| `device` | Gerät | 1.0 |", "| `device` | Gerät | 1.0 |\n| `files` | Dateien | 1.1 |"},
		{"removed row", "| `alert` | A hint on the Dashboard | Dashboard | 1.0 |\n", ""},
		{"exception", "| (none in version 1.1) | | | |", "| `probe` | `start` | test | D-C0 |"},
		{"version", "Contract version **1**, revision **1**", "Contract version **1**, revision **2**"},
	} {
		if !strings.Contains(doc, c.old) {
			t.Fatalf("%s: the control text is not in the document; update the test", c.name)
		}
		mutated := strings.Replace(doc, c.old, c.new, 1)
		if len(compare(mutated)) == 0 {
			t.Errorf("%s: a changed document passed the comparison", c.name)
		}
	}
}

// The other direction: a changed value in the data fails too.
func TestChangedDataFails(t *testing.T) {
	doc := readContract(t)
	saved := Limits
	defer func() { Limits = saved }()
	Limits.CallsPerView = 5
	if len(compare(doc)) == 0 {
		t.Error("a changed limit in the data passed the comparison")
	}
	Limits = saved
	savedE := Elements[0]
	Elements[0].Limits.MaxChars = 501
	if len(compare(doc)) == 0 {
		t.Error("a changed element limit in the data passed the comparison")
	}
	Elements[0] = savedE
	if d := compare(doc); len(d) != 0 {
		t.Fatalf("restoring the data did not restore equality: %v", d)
	}
}

// The element lists of the extension points are those of contract sections
// 2.1 to 2.4 ("**Elements:**" bullets); 2.1 says "all of section 3".
func TestPointElementsMatchTheSections(t *testing.T) {
	doc := readContract(t)
	sec := map[string]string{
		PointSection:         "### 2.2 `section`",
		PointDashboardCard:   "### 2.3 `dashboard.card`",
		PointSettingsSection: "### 2.4 `settings.section`",
	}
	code := regexp.MustCompile("`([a-z_]+)`")
	for point, heading := range sec {
		_, rest, ok := strings.Cut(doc, heading)
		if !ok {
			t.Fatalf("heading %q not found", heading)
		}
		_, line, ok := strings.Cut(rest, "**Elements:**")
		if !ok {
			t.Fatalf("%s: no Elements bullet", point)
		}
		line, _, _ = strings.Cut(line, "\n")
		line, _, _ = strings.Cut(line, ". ") // the list ends at the first sentence end
		var ids []string
		for _, m := range code.FindAllStringSubmatch(line, -1) {
			if _, ok := LookupElement(m[1]); ok && !slices.Contains(ids, m[1]) {
				ids = append(ids, m[1])
			}
		}
		p, _ := LookupPoint(point)
		a, b := slices.Clone(ids), slices.Clone(p.Elements)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("%s: document %v, data %v", point, a, b)
		}
	}
	if !strings.Contains(doc, "### 2.1 `page`\n\n- **Elements:** all of section 3.") {
		t.Error("2.1 no longer says that a page has all elements")
	}
	p, _ := LookupPoint(PointPage)
	if len(p.Elements) != len(Elements) {
		t.Error("page does not allow every element")
	}
	if !strings.Contains(doc, "`key_value` (at most 4 rows)") || CardKeyValueRows != 4 {
		t.Error("the card's key_value limit differs from 2.3")
	}
}

// Every id is unique and the lookups find what the tables hold.
func TestIDsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range Elements {
		if seen["e"+e.ID] {
			t.Errorf("element %s twice", e.ID)
		}
		seen["e"+e.ID] = true
	}
	for _, p := range Points {
		if seen["p"+p.ID] {
			t.Errorf("point %s twice", p.ID)
		}
		seen["p"+p.ID] = true
		for _, e := range p.Elements {
			if _, ok := LookupElement(e); !ok {
				t.Errorf("point %s names unknown element %s", p.ID, e)
			}
		}
	}
	if len(Behaviours) != len(Points) {
		t.Error("the behaviour table must have one row per extension point")
	}
	if _, ok := LookupObject("file"); !ok || !AcceptsSections("network") || AcceptsSections("dashboard") {
		t.Error("lookup")
	}
}

// Section 11 is not a machine-checked table, but its headings name each
// provider contract with its version, and the data must list exactly those
// (D-C124 item 3): a contract in one place only fails.
func TestProviderContractsEqualTheDocument(t *testing.T) {
	doc := readContract(t)
	re := regexp.MustCompile("(?m)^### 11\\.[0-9]+ `([a-z.]+)`, version ([0-9]+)")
	inDoc := map[string]string{}
	for _, m := range re.FindAllStringSubmatch(doc, -1) {
		inDoc[m[1]] = m[2]
	}
	if len(inDoc) != len(ProviderContracts) {
		t.Fatalf("section 11 names %d contracts, the data %d", len(inDoc), len(ProviderContracts))
	}
	for _, c := range ProviderContracts {
		if inDoc[c.ID] != fmt.Sprint(c.Version) {
			t.Errorf("%s version %d: not in section 11 as such", c.ID, c.Version)
		}
		if c.Diagnostic && !strings.Contains(doc, "### 11.3 `"+c.ID+"`") {
			t.Errorf("%s: a diagnostic contract is section 11.3", c.ID)
		}
		if c.Since.Revision > Revision || c.Since.Version != Version {
			t.Errorf("%s: since %s is not in this contract", c.ID, c.Since)
		}
	}
	if !strings.Contains(doc, "only the plugins of the core's own list of diagnostic plugins (in version 1.1: `"+strings.Join(DiagnosticPlugins, "`, `")+"`)") {
		t.Error("section 11.3 does not name the diagnostic plugins of the data")
	}
}
