package applist

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const (
	// MaxFile and MaxApps are the limits of ADR 0023 A1.
	MaxFile = 256 << 10
	MaxApps = 64

	maxName, maxText, maxURL, maxLicence, maxVersion = 64, 200, 200, 40, 40
	maxFolders, maxPorts, maxEnv, maxEnvLine         = 8, 8, 32, 1024
	maxMarks, maxRequires                            = 16, 8
	maxMemoryMB                                      = 1 << 16
)

// The two kinds of folder: state is copied before an update, content never.
const (
	KindState   = "state"
	KindContent = "content"
)

// The two states of an entry.
const (
	Offered   = "offered"
	Withdrawn = "withdrawn"
)

// Features of the root side that an entry may require. An entry that requires
// one that this program does not know is shown as needing a newer Oarfish.
const (
	// FeatureSafebucket is the second container of Safebucket (ADR 0019 A11),
	// which stays in the code of the root side.
	FeatureSafebucket = "safebucket-store"
	// FeaturePhotoPrism is an app whose first password the person chooses.
	FeaturePhotoPrism = "photoprism-setup"
	// FeatureHTTPS is an app whose page works over HTTPS only. Its port is
	// published on loopback, and the service answers HTTPS for it on the
	// addresses of the home network (ADR 0012 A10).
	FeatureHTTPS = "https"
	// The further containers of Paperless-ngx, LibreChat and Immich
	// (ADR 0019 A25), which stay in the code of the root side.
	FeaturePaperless = "paperless-parts"
	FeatureLibreChat = "librechat-parts"
	FeatureImmich    = "immich-parts"
	// FeatureAFFiNE are the further containers of AFFiNE, its start with the
	// database migration and its first account (ADR 0019 A29).
	FeatureAFFiNE = "affine-parts"
	// FeaturePort53 is an app that answers DNS on port 53, FeatureAdGuard the
	// command of AdGuard Home and FeaturePihole the settings of Pi-hole and its
	// first password (ADR 0019 A18). Its variable names have small letters,
	// which an older reader of the list refuses, so they are not in the list.
	FeaturePort53  = "port-53"
	FeatureAdGuard = "adguard-web"
	FeaturePihole  = "pihole-setup"
)

var features = map[string]bool{FeatureSafebucket: true, FeaturePort53: true, FeatureAdGuard: true, FeaturePihole: true, FeaturePhotoPrism: true, FeatureHTTPS: true,
	FeaturePaperless: true, FeatureLibreChat: true, FeatureImmich: true, FeatureAFFiNE: true}

// List is a parsed app list.
type List struct {
	SchemaVersion int   `json:"schema_version"`
	Number        int   `json:"list_number"`
	Apps          []App `json:"apps"`
}

// App is one entry.
type App struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Summary Summary `json:"summary"`
	Website string  `json:"website"`
	Licence string  `json:"licence"`
	Version string  `json:"version"`
	// Image is repository@sha256:… of a multi-architecture index.
	Image         string   `json:"image"`
	Port          int      `json:"port"`
	ExtraPorts    []Port   `json:"extra_ports,omitempty"`
	Folders       []Folder `json:"folders,omitempty"`
	Env           []string `json:"env,omitempty"`
	MemoryMB      int      `json:"memory_mb"`
	MinMemoryMB   int      `json:"min_memory_mb,omitempty"`
	Architectures []string `json:"architectures"`
	Health        Health   `json:"health"`
	Requires      []string `json:"requires,omitempty"`
	State         string   `json:"state"`
	Reason        string   `json:"reason,omitempty"`
	Verified      []Mark   `json:"verified,omitempty"`
}

// Summary is the one line about an app, in both languages.
type Summary struct {
	DE string `json:"de"`
	EN string `json:"en"`
}

// Port is a further port with a fixed number.
type Port struct {
	Port  int    `json:"port"`
	Proto string `json:"proto"`
}

// Folder is a folder of the app: its name on the hardware, its path inside the
// container and its kind.
type Folder struct {
	Name   string `json:"name"`
	Inside string `json:"inside"`
	Kind   string `json:"kind"`
}

// Health is the path that answers and the time for it.
type Health struct {
	Path    string `json:"path"`
	Seconds int    `json:"seconds"`
}

// Mark is one "Verified" mark (ADR 0023 C): one version on one board with one
// system, from an Oarfish version on. The image digest ties it to the version.
type Mark struct {
	Image   string `json:"image"`
	Board   string `json:"board"`
	System  string `json:"system"`
	Oarfish string `json:"oarfish"`
	Date    string `json:"date"`
}

// Needs reports the first requirement this program does not know, or "".
func (a App) Needs() string {
	for _, r := range a.Requires {
		if !features[r] {
			return r
		}
	}
	return ""
}

// Find returns the entry with the id.
func (l *List) Find(id string) (App, bool) {
	if l != nil {
		for _, a := range l.Apps {
			if a.ID == id {
				return a, true
			}
		}
	}
	return App{}, false
}

// ErrInvalid is every failure of Parse.
var ErrInvalid = errors.New("the app list is not valid")

// Parse decodes a list strictly: at most MaxFile bytes, one JSON object, no
// unknown member, no member twice or in another letter case, nothing after the
// object, and every value inside its bounds.
func Parse(data []byte) (*List, error) {
	if len(data) == 0 || len(data) > MaxFile || !noDuplicates(data) {
		return nil, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var l List
	if err := dec.Decode(&l); err != nil {
		return nil, ErrInvalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, ErrInvalid
	}
	if !l.valid() {
		return nil, ErrInvalid
	}
	return &l, nil
}

// members are the only member names, so that another letter case is refused:
// encoding/json would accept it.
var members = map[string]bool{
	"schema_version": true, "list_number": true, "apps": true, "id": true, "name": true, "summary": true,
	"de": true, "en": true, "website": true, "licence": true, "version": true, "image": true, "port": true,
	"extra_ports": true, "proto": true, "folders": true, "inside": true, "kind": true, "env": true,
	"memory_mb": true, "min_memory_mb": true, "architectures": true, "health": true, "path": true,
	"seconds": true, "requires": true, "state": true, "reason": true, "verified": true, "board": true,
	"system": true, "oarfish": true, "date": true,
}

// noDuplicates walks the tokens: every object has each member once and only
// known names, and the nesting is shallow.
func noDuplicates(data []byte) bool {
	type level struct {
		object, key bool
		seen        map[string]bool
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var stack []*level
	for {
		t, err := dec.Token()
		if err == io.EOF {
			return len(stack) == 0
		}
		if err != nil {
			return false
		}
		var top *level
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if top != nil && top.object && top.key {
			if s, ok := t.(string); ok {
				if !members[s] || top.seen[s] {
					return false
				}
				top.seen[s], top.key = true, false
				continue
			}
		}
		switch t {
		case json.Delim('{'), json.Delim('['):
			if len(stack) >= 8 {
				return false
			}
			obj := t == json.Delim('{')
			stack = append(stack, &level{object: obj, key: obj, seen: map[string]bool{}})
			continue
		case json.Delim('}'), json.Delim(']'):
			stack = stack[:len(stack)-1]
		}
		if len(stack) > 0 && stack[len(stack)-1].object {
			stack[len(stack)-1].key = true
		}
	}
}

func (l *List) valid() bool {
	if l.SchemaVersion != 1 || l.Number < 1 || l.Number > 1<<31 || len(l.Apps) == 0 || len(l.Apps) > MaxApps {
		return false
	}
	seen := map[string]bool{}
	for _, a := range l.Apps {
		if seen[a.ID] || !a.valid() {
			return false
		}
		seen[a.ID] = true
	}
	return true
}

func (a App) valid() bool {
	switch {
	case !word(a.ID, 31), !text(a.Name, maxName), !text(a.Summary.DE, maxText), !text(a.Summary.EN, maxText),
		!strings.HasPrefix(a.Website, "https://"), !text(a.Website, maxURL), !text(a.Licence, maxLicence),
		!text(a.Version, maxVersion), !validImage(a.Image), !port(a.Port),
		a.MemoryMB < 16 || a.MemoryMB > maxMemoryMB, a.MinMemoryMB < 0 || a.MinMemoryMB > maxMemoryMB,
		len(a.ExtraPorts) > maxPorts, len(a.Folders) > maxFolders, len(a.Env) > maxEnv,
		len(a.Requires) > maxRequires, len(a.Verified) > maxMarks,
		len(a.Architectures) == 0 || len(a.Architectures) > 4,
		!strings.HasPrefix(a.Health.Path, "/") || !text(a.Health.Path, maxText), a.Health.Seconds < 1 || a.Health.Seconds > 900,
		a.State != Offered && a.State != Withdrawn,
		a.State == Withdrawn && !text(a.Reason, maxText), a.State == Offered && a.Reason != "":
		return false
	}
	for _, p := range a.ExtraPorts {
		if !port(p.Port) || p.Proto != "tcp" && p.Proto != "udp" {
			return false
		}
	}
	names, inside := map[string]bool{}, map[string]bool{}
	for _, f := range a.Folders {
		if !word(f.Name, 31) || names[f.Name] || !validInside(f.Inside) || inside[f.Inside] || f.Kind != KindState && f.Kind != KindContent {
			return false
		}
		names[f.Name], inside[f.Inside] = true, true
	}
	for _, e := range a.Env {
		k, v, ok := strings.Cut(e, "=")
		if !ok || !envName(k) || len(e) > maxEnvLine || v != "" && !text(v, maxEnvLine) {
			return false
		}
	}
	for _, s := range a.Architectures {
		if s != "arm64" && s != "amd64" {
			return false
		}
	}
	for _, r := range a.Requires {
		if !word(r, 31) {
			return false
		}
	}
	for _, m := range a.Verified {
		if !validImage(m.Image) || !text(m.Board, maxName) || !text(m.System, maxName) || !text(m.Oarfish, maxVersion) || !validDate(m.Date) {
			return false
		}
	}
	return true
}

func port(n int) bool { return n >= 1 && n <= 65535 }

// word is a lower-case word of letters, digits and hyphens that starts with a
// letter.
func word(s string, max int) bool {
	if s == "" || len(s) > max || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// text is shown as text: not empty, bounded, no control characters.
func text(s string, max int) bool {
	if s == "" || len(s) > max {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return false
		}
	}
	return true
}

func envName(s string) bool {
	if s == "" || len(s) > 64 || s[0] >= '0' && s[0] <= '9' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

// validImage is host/path@sha256:digest: a registry host is named, never a tag
// alone, and nothing that could be read as an option.
func validImage(s string) bool {
	repo, digest, ok := strings.Cut(s, "@sha256:")
	if !ok || len(digest) != 64 || len(repo) > maxText {
		return false
	}
	for i := 0; i < len(digest); i++ {
		if c := digest[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	parts := strings.Split(repo, "/")
	if len(parts) < 2 || !strings.Contains(parts[0], ".") {
		return false
	}
	for _, p := range parts {
		if p == "" || p[0] == '.' || p[0] == '-' {
			return false
		}
		for i := 0; i < len(p); i++ {
			if c := p[i]; (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '-' && c != '_' {
				return false
			}
		}
	}
	return true
}

// validInside is a clean absolute path in the container, without the ':' that
// would split a volume argument, and not one of the system's own.
func validInside(s string) bool {
	if !strings.HasPrefix(s, "/") || s == "/" || !text(s, maxText) || strings.ContainsAny(s, ":,") {
		return false
	}
	seg := strings.Split(s[1:], "/")
	for _, p := range seg {
		if p == "" || p == "." || p == ".." {
			return false
		}
	}
	switch seg[0] {
	case "proc", "sys", "dev", "run":
		return false
	}
	return true
}

func validDate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i != 4 && i != 7 && (s[i] < '0' || s[i] > '9') {
			return false
		}
	}
	return true
}
