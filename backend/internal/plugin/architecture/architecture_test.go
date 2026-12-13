// Package architecture holds the import rules of the plugin packages (ADR
// 0015 P2: plugin code runs only in the plugin process).
package architecture

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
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

// The server packages and cmd/oarfish do not import any plugin package in
// G8.1: nothing is wired into the running service, and the release binary
// does not change. G8.3 changes this rule for the plugin host only.
func TestServiceDoesNotImportThePluginPackages(t *testing.T) {
	roots := []string{"cmd/oarfish", "cmd/oarfish-broker", "cmd/oarfish-update-helper", "cmd/oarfish-worker", "internal/server"}
	for _, r := range roots {
		for imp := range closure(t, r) {
			if strings.HasPrefix(imp, modulePath+"/internal/plugin") {
				t.Errorf("%s imports %s", r, imp)
			}
		}
	}
	// Positive control: the walk sees real imports.
	if !closure(t, "cmd/oarfish")[modulePath+"/internal/server"] {
		t.Fatal("the import walk is broken: cmd/oarfish must import the server")
	}
	if !closure(t, "internal/plugin/probe")[modulePath+"/internal/plugin/sdk"] {
		t.Fatal("the import walk is broken: probe must import the SDK")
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
