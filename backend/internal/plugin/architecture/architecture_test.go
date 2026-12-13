// Package architecture holds the import rules of the plugin packages (ADR
// 0015 P2: plugin code runs only in the plugin process).
package architecture

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "github.com/swingstate/oarfish/backend"

func backendDir(t *testing.T) string {
	dir, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatalf("backend/go.mod not found at %s", dir)
	}
	return dir
}

func imports(t *testing.T, rel string) []string {
	files, _ := filepath.Glob(filepath.Join(backendDir(t), rel, "*.go"))
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			out = append(out, p)
		}
	}
	return out
}

// closure is every module package that rel imports, directly or indirectly.
func closure(t *testing.T, rel string) map[string]bool {
	seen := map[string]bool{}
	var walk func(string)
	walk = func(rel string) {
		for _, imp := range imports(t, rel) {
			if seen[imp] {
				continue
			}
			seen[imp] = true
			if sub, ok := strings.CutPrefix(imp, modulePath+"/"); ok {
				walk(sub)
			}
		}
	}
	walk(rel)
	return seen
}

// importsOfFiles is imports for the named files of a directory only.
func importsOfFiles(t *testing.T, rel string, keep func(name string) bool) []string {
	files, _ := filepath.Glob(filepath.Join(backendDir(t), rel, "*.go"))
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || !keep(filepath.Base(f)) {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			out = append(out, p)
		}
	}
	return out
}

// closureFrom is the closure of a list of direct imports.
func closureFrom(t *testing.T, direct []string) map[string]bool {
	seen := map[string]bool{}
	for _, imp := range direct {
		seen[imp] = true
		if sub, ok := strings.CutPrefix(imp, modulePath+"/"); ok {
			for k := range closure(t, sub) {
				seen[k] = true
			}
		}
	}
	return seen
}

// pluginModeFile is the one file of cmd/oarfish that runs a plugin (G8.3,
// ADR 0015 A5): only it imports the SDK and the plugins.
const pluginModeFile = "plugin.go"

// The service path (the server, the plugin host and every file of
// cmd/oarfish but the plugin mode) imports of the plugin packages only the
// contract, the strict reader, the vocabulary and the manifest decoder: never
// the SDK or a plugin's code, which runs only in the plugin process (P2).
// The root-side programs import no plugin package at all.
func TestServiceDoesNotImportPluginCode(t *testing.T) {
	allowed := map[string]bool{}
	for _, p := range []string{"contract", "strictjson", "vocab", "manifest"} {
		allowed[modulePath+"/internal/plugin/"+p] = true
	}
	service := map[string]map[string]bool{
		"cmd/oarfish (service files)": closureFrom(t, importsOfFiles(t, "cmd/oarfish", func(n string) bool { return n != pluginModeFile })),
		"internal/server":             closure(t, "internal/server"),
		"internal/pluginhost":         closure(t, "internal/pluginhost"),
	}
	for name, c := range service {
		for imp := range c {
			if strings.HasPrefix(imp, modulePath+"/internal/plugin/") && !allowed[imp] {
				t.Errorf("%s imports %s", name, imp)
			}
		}
	}
	for _, r := range []string{"cmd/oarfish-broker", "cmd/oarfish-update-helper", "cmd/oarfish-worker"} {
		for imp := range closure(t, r) {
			if strings.HasPrefix(imp, modulePath+"/internal/plugin") {
				t.Errorf("%s imports %s", r, imp)
			}
		}
	}
	// The plugin mode is one file and imports the SDK and the probe.
	mode := importsOfFiles(t, "cmd/oarfish", func(n string) bool { return n == pluginModeFile })
	if !slices.Contains(mode, modulePath+"/internal/plugin/sdk") || !slices.Contains(mode, modulePath+"/internal/plugin/probe") {
		t.Fatalf("the plugin mode %s does not import the SDK and the probe: %v", pluginModeFile, mode)
	}
	// Positive controls: the walk sees real imports.
	if !service["cmd/oarfish (service files)"][modulePath+"/internal/server"] {
		t.Fatal("the import walk is broken: cmd/oarfish must import the server")
	}
	if !service["internal/pluginhost"][modulePath+"/internal/plugin/manifest"] {
		t.Fatal("the import walk is broken: the plugin host must import the manifest decoder")
	}
	if !closure(t, "internal/plugin/probe")[modulePath+"/internal/plugin/sdk"] {
		t.Fatal("the import walk is broken: probe must import the SDK")
	}
	if closureFrom(t, mode)[modulePath+"/internal/server"] {
		t.Error("the plugin mode imports the server")
	}
	// The host speaks to the broker through its client only and runs no
	// program; it does not know the HTTP layer.
	for _, bad := range []string{"os/exec", "net/http", "plugin", "unsafe", modulePath + "/internal/server"} {
		if service["internal/pluginhost"][bad] {
			t.Errorf("internal/pluginhost imports %s", bad)
		}
	}
}

// The plugin side runs no program and does not know the HTTP layer.
func TestPluginPackagesRunNoProgram(t *testing.T) {
	for _, r := range []string{"internal/plugin/contract", "internal/plugin/strictjson", "internal/plugin/vocab", "internal/plugin/manifest", "internal/plugin/sdk", "internal/plugin/probe"} {
		c := closure(t, r)
		for _, bad := range []string{"os/exec", "net/http", "plugin", "unsafe", modulePath + "/internal/server", modulePath + "/internal/brokerclient"} {
			if c[bad] {
				t.Errorf("%s imports %s", r, bad)
			}
		}
	}
}
