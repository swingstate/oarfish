// Package plugin_test compares the broker's compiled-in plugin table with
// the vocabulary and the manifests of the plugins (ADR 0015 A4). The broker
// imports no package of this module, so it writes its table as
// backend/cmd/oarfish-broker/testdata/plugin-table.json and this test reads
// that file.
package plugin_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
)

type brokerPlugin struct {
	ID         string   `json:"id"`
	Ceiling    []string `json:"ceiling"`
	Sandbox    string   `json:"sandbox"`
	Arch       []string `json:"arch"`
	OSAdapters []string `json:"os_adapters"`
	Boards     []string `json:"boards"`
	LinkHosts  []string `json:"link_hosts"`
}

func brokerTable(t *testing.T) []brokerPlugin {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "cmd", "oarfish-broker", "testdata", "plugin-table.json"))
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f struct {
		Plugins []brokerPlugin `json:"plugins"`
	}
	if err := dec.Decode(&f); err != nil {
		t.Fatal(err)
	}
	return f.Plugins
}

// The manifests of the plugins this build knows, by id.
func manifests(t *testing.T, v *vocab.Vocabulary) map[string]*manifest.Manifest {
	t.Helper()
	out := map[string]*manifest.Manifest{}
	for _, b := range manifest.Builtins() {
		m, err := manifest.Decode(b.Manifest, b.Texts, v, manifest.Product)
		if err != nil {
			t.Fatalf("%s manifest: %v", b.ID, err)
		}
		out[b.ID] = m
	}
	return out
}

// Each plugin of the broker's table has a manifest of the same id; the
// ceiling is exactly the manifest's capabilities, every one of them in the
// vocabulary and none forbidden; the sandbox and the platforms are the
// manifest's. A plugin with a manifest and without a table entry is refused
// too: the broker could never run it.
func TestBrokerTableEqualsManifest(t *testing.T) {
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	ms := manifests(t, v)
	table := brokerTable(t)
	if len(table) != len(ms) {
		t.Fatalf("broker table has %d plugins, the build has %d manifests", len(table), len(ms))
	}
	for _, p := range table {
		m, ok := ms[p.ID]
		if !ok {
			t.Errorf("%s: in the broker's table without a manifest", p.ID)
			continue
		}
		var caps []string
		for _, c := range m.Capabilities {
			caps = append(caps, c.ID)
		}
		if !slices.Equal(slices.Sorted(slices.Values(caps)), slices.Sorted(slices.Values(p.Ceiling))) {
			t.Errorf("%s: ceiling %v, manifest %v", p.ID, p.Ceiling, caps)
		}
		for _, c := range p.Ceiling {
			if _, _, ok := v.LookupCapability(c); !ok || vocab.IsForbidden(c) {
				t.Errorf("%s: capability %q is not in the vocabulary", p.ID, c)
			}
		}
		if p.Sandbox != m.Sandbox || !slices.Contains(v.Sandboxes, p.Sandbox) {
			t.Errorf("%s: sandbox %q, manifest %q", p.ID, p.Sandbox, m.Sandbox)
		}
		for _, f := range []struct {
			name           string
			table, mf, all []string
		}{
			{"arch", p.Arch, m.Platforms.Arch, v.Arch},
			{"os_adapters", p.OSAdapters, m.Platforms.OSAdapters, v.OSAdapters},
			{"boards", p.Boards, m.Platforms.Boards, append(slices.Clone(v.Boards), "*")},
		} {
			table := f.table
			// The broker reads the distribution coarser than the core: a
			// table entry for Raspberry Pi OS also names debian_family.
			if f.name == "os_adapters" && slices.Contains(f.mf, "raspberry_pi_os") && !slices.Contains(f.mf, "debian_family") {
				table = slices.DeleteFunc(slices.Clone(table), func(x string) bool { return x == "debian_family" })
			}
			if !slices.Equal(table, f.mf) {
				t.Errorf("%s: %s %v, manifest %v", p.ID, f.name, f.table, f.mf)
			}
			for _, x := range f.table {
				if !slices.Contains(f.all, x) {
					t.Errorf("%s: %s %q is not in the vocabulary", p.ID, f.name, x)
				}
			}
		}
		// The broker reads no board: a table entry must allow every board.
		if !slices.Equal(p.Boards, []string{"*"}) {
			t.Errorf("%s: boards %v; the broker can only check *", p.ID, p.Boards)
		}
		for _, x := range []string{"container", "assist"} {
			if strings.Contains(p.ID, x) {
				t.Errorf("%s: a plugin of G10 or G11 is in the table", p.ID)
			}
		}
	}
}
