package manifest

import (
	"embed"
	"io/fs"
)

// The manifests and locale files of the plugins this build carries (D1a,
// ADR 0015 P2). They are embedded here, in the decoder's package, so that the
// plugin host of the service can read them without importing a plugin's code
// (architecture_test.go: the service path never imports the SDK or a plugin);
// the plugin's own package reads the same files.
//
//go:embed builtin/probe/manifest.json builtin/probe/de.json builtin/probe/en.json
//go:embed builtin/tailscale/manifest.json builtin/tailscale/de.json builtin/tailscale/en.json
//go:embed builtin/backup/manifest.json builtin/backup/de.json builtin/backup/en.json
//go:embed builtin/files/manifest.json builtin/files/de.json builtin/files/en.json
//go:embed builtin/containers/manifest.json builtin/containers/de.json builtin/containers/en.json
//go:embed builtin/publish/manifest.json builtin/publish/de.json builtin/publish/en.json
var builtinFiles embed.FS

// Builtin is the embedded files of one plugin of this build.
type Builtin struct {
	ID       string
	Manifest []byte
	// Texts holds the locale files de.json and en.json.
	Texts fs.FS
}

// builtinIDs are the plugins of this build: Backup (ADR 0022), Containers (G10.1), Files (ADR 0017 A4), Publish
// (ADR 0030, PUB2), the example probe (G8) and Tailscale (G9.1).
var builtinIDs = []string{"backup", "containers", "files", "probe", "publish", "tailscale"}

// Builtins returns the embedded files of every plugin of this build, in the
// order of their id.
func Builtins() []Builtin {
	out := make([]Builtin, 0, len(builtinIDs))
	for _, id := range builtinIDs {
		b, _ := BuiltinFiles(id)
		out = append(out, b)
	}
	return out
}

// BuiltinFiles returns the embedded files of one plugin.
func BuiltinFiles(id string) (Builtin, bool) {
	data, err := builtinFiles.ReadFile("builtin/" + id + "/manifest.json")
	if err != nil {
		return Builtin{}, false
	}
	sub, err := fs.Sub(builtinFiles, "builtin/"+id)
	if err != nil {
		return Builtin{}, false
	}
	return Builtin{ID: id, Manifest: data, Texts: sub}, true
}
