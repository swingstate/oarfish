// Package owncontainer is the description of a container a person puts together
// (ADR 0023 D): what may be set, and the one form of each field. The service,
// the broker and the worker each check a description with it. What is not a
// member here cannot be asked for: no privilege, no device, no network of the
// host, no folder of the system.
package owncontainer

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxPorts, maxFolders, maxEnv, maxArgs = 8, 4, 32, 16
	// maxAllFolders counts the folders an image asks for as well.
	maxAllFolders = 12
	maxImage      = 255
	maxValue      = 1024
	maxArg        = 256

	firstPort   = 1024
	lastPort    = 65535
	oarfishPort = 8484

	// Prefix is what the name of such a container starts with.
	Prefix = "oarfish-own-"
	// FolderPrefix is what its folder starts with, beside those of the apps.
	FolderPrefix = "own-"
	// AppsFolder holds the data of all apps on a drive.
	AppsFolder = "oarfish-apps"
)

// The closed lists of a choice.
var (
	MemoryMB  = []int{64, 128, 256, 512, 1024, 2048, 4096}
	LogMB     = []int{1, 5, 10, 50}
	MinFreeGB = []int{1, 2, 5, 10}
)

// Spec is one own container.
type Spec struct {
	Name string `json:"name"`
	// Image is the whole reference, as Reference writes it.
	Image    string   `json:"image"`
	Ports    []Port   `json:"ports,omitempty"`
	Folders  []Folder `json:"folders,omitempty"`
	Place    string   `json:"place,omitempty"` // of its own folders; "" is the system card
	Env      []Var    `json:"env,omitempty"`
	Args     []string `json:"args,omitempty"`
	MemoryMB int      `json:"memory_mb"`
	Boot     bool     `json:"boot,omitempty"` // start again after a restart of the hardware
	LogMB    int      `json:"log_mb"`
	// MinFreeGB is what has to stay free on the system card.
	MinFreeGB int `json:"min_free_gb"`
	// Change: the description replaces the one of a container that is there
	// (ADR 0019 A30). Only a plan asks for this; no record holds it.
	Change bool `json:"change,omitempty"`
}

// Port is a port of the hardware that leads into the container.
type Port struct {
	Host   int    `json:"host"`
	Inside int    `json:"inside"`
	Proto  string `json:"proto"`
}

// Folder is a path inside the container. Without Drive it is an own folder of
// the container; with it, Path below the drive is an existing folder.
type Folder struct {
	Inside string `json:"inside"`
	Drive  string `json:"drive,omitempty"`
	Path   string `json:"path,omitempty"`
	Write  bool   `json:"write,omitempty"` // of an existing folder only
}

// Var is one variable. Its value is a secret whatever it holds.
type Var struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Keep: in a change, the value stays; it was never shown.
	Keep bool `json:"keep,omitempty"`
}

var (
	reName   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
	reDrive  = regexp.MustCompile(`^[a-z][a-z0-9]{0,10}$`)
	reInside = regexp.MustCompile(`^(/[A-Za-z0-9_.-]{1,64}){1,8}$`)
	reVar    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

	reHost   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+(:[1-9][0-9]{0,4})?$`)
	rePart   = regexp.MustCompile(`^[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*$`)
	reTag    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	reDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	reNumber = regexp.MustCompile(`^[0-9.]+(:[0-9]+)?$`)
)

// ValidName reports the form of a name.
func ValidName(s string) bool { return reName.MatchString(s) }

// Reference makes the whole reference of what a person typed: "nginx" is
// docker.io/library/nginx:latest. No list of registries is searched.
func Reference(typed string) (string, bool) {
	if len(typed) > maxImage {
		return "", false
	}
	rest, digest, pinned := strings.Cut(typed, "@")
	if pinned && !reDigest.MatchString(digest) {
		return "", false
	}
	tag := ""
	if i := strings.LastIndexByte(rest, ':'); i > strings.LastIndexByte(rest, '/') {
		rest, tag = rest[:i], rest[i+1:]
		if !reTag.MatchString(tag) {
			return "", false
		}
	}
	host, path, found := strings.Cut(rest, "/")
	switch {
	case found && (strings.ContainsAny(host, ".:") || host == "localhost"):
	case found:
		host, path = "docker.io", rest
	default:
		host, path = "docker.io", "library/"+rest
	}
	switch host {
	case "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com":
		host = "docker.io"
	}
	if host == "docker.io" && !strings.Contains(path, "/") {
		path = "library/" + path
	}
	// An address in place of a name would have no certificate to check.
	if !ValidRegistry(host) {
		return "", false
	}
	for _, p := range strings.Split(path, "/") {
		if !rePart.MatchString(p) {
			return "", false
		}
	}
	ref := host + "/" + path
	switch {
	case pinned:
		ref += "@" + digest
	case tag != "":
		ref += ":" + tag
	default:
		ref += ":latest"
	}
	return ref, len(ref) <= maxImage
}

// ValidRegistry reports the form of a registry: a host name, with a port when
// it has one. An address is refused.
func ValidRegistry(host string) bool {
	return len(host) <= 253 && reHost.MatchString(host) && !reNumber.MatchString(host)
}

// Registry is the host of a reference.
func Registry(ref string) string {
	host, _, _ := strings.Cut(ref, "/")
	return host
}

// Pinned: the reference names a digest, so there is never a newer version.
func (s *Spec) Pinned() bool { return strings.Contains(s.Image, "@") }

// Container and Folder are the names of its container and of its folder.
func (s *Spec) Container() string { return Prefix + s.Name }

// Key is the name of its folder below the folder of all apps.
func (s *Spec) Key() string { return FolderPrefix + s.Name }

// Sub is the name of an own folder on the hardware. It follows from the path
// inside, so a container made again with the same name finds its data.
func (f Folder) Sub() string {
	sub := strings.ReplaceAll(strings.TrimPrefix(f.Inside, "/"), "/", "-")
	if strings.HasPrefix(sub, ".") {
		sub = "_" + sub[1:]
	}
	return sub
}

// ValidGiven reports whether it is an existing folder a container may get.
func (f Folder) ValidGiven() bool {
	return reDrive.MatchString(f.Drive) && ValidPath(f.Path) && ValidInside(f.Inside)
}

// Own are the folders that belong to the container.
func (s *Spec) Own() []Folder {
	return slices.DeleteFunc(slices.Clone(s.Folders), func(f Folder) bool { return f.Drive != "" })
}

// closedInside are the places inside a container that no folder may cover.
var closedInside = []string{"/proc", "/sys", "/dev", "/run", "/var/run"}

// ValidInside reports whether a folder may lie at the path in the container.
func ValidInside(p string) bool {
	if len(p) > 128 || !reInside.MatchString(p) {
		return false
	}
	for _, part := range strings.Split(p[1:], "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return !slices.ContainsFunc(closedInside, func(c string) bool { return p == c || strings.HasPrefix(p, c+"/") })
}

// ValidPath reports whether a path below a drive may be given to a container:
// not the drive itself, nothing hidden (the trash is), not the data of the apps
// and nothing that could end the argument it becomes a part of.
func ValidPath(p string) bool {
	if p == "" || len(p) > 512 || !clean(p) || strings.ContainsAny(p, `:\`) {
		return false
	}
	parts := strings.Split(p, "/")
	if len(parts) > 16 || parts[0] == AppsFolder || parts[0] == "lost+found" {
		return false
	}
	return !slices.ContainsFunc(parts, func(s string) bool { return s == "" || s[0] == '.' || len(s) > 255 })
}

// clean: text without a control character, a line or paragraph separator.
func clean(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	})
}

// Valid checks a description a person made.
func (s *Spec) Valid() bool { return (len(s.Folders) <= maxFolders || s.Change) && s.ValidStored() }

// ValidStored checks a description that may hold folders the image asked for.
func (s *Spec) ValidStored() bool {
	if ref, ok := Reference(s.Image); !ok || ref != s.Image {
		return false
	}
	if !ValidName(s.Name) || s.Place != "" && !reDrive.MatchString(s.Place) ||
		len(s.Ports) > maxPorts || len(s.Folders) > maxAllFolders || len(s.Env) > maxEnv || len(s.Args) > maxArgs ||
		!slices.Contains(MemoryMB, s.MemoryMB) || !slices.Contains(LogMB, s.LogMB) || !slices.Contains(MinFreeGB, s.MinFreeGB) {
		return false
	}
	taken := map[Port]bool{}
	for _, p := range s.Ports {
		at := Port{Host: p.Host, Proto: p.Proto}
		if p.Proto != "tcp" && p.Proto != "udp" || p.Host < firstPort || p.Host > lastPort || p.Host == oarfishPort ||
			p.Inside < 1 || p.Inside > lastPort || taken[at] {
			return false
		}
		taken[at] = true
	}
	inside, subs := map[string]bool{}, map[string]bool{}
	for _, f := range s.Folders {
		if !ValidInside(f.Inside) || inside[f.Inside] {
			return false
		}
		inside[f.Inside] = true
		if f.Drive == "" {
			if f.Path != "" || f.Write || subs[f.Sub()] {
				return false
			}
			subs[f.Sub()] = true
		} else if !reDrive.MatchString(f.Drive) || !ValidPath(f.Path) {
			return false
		}
	}
	names := map[string]bool{}
	for _, v := range s.Env {
		if !reVar.MatchString(v.Name) || names[v.Name] || len(v.Value) > maxValue || !clean(v.Value) || v.Keep && (!s.Change || v.Value != "") {
			return false
		}
		names[v.Name] = true
	}
	return !slices.ContainsFunc(s.Args, func(a string) bool { return a == "" || len(a) > maxArg || !clean(a) })
}

// Cover adds an own folder for every path the image wants to keep and the
// person gave no folder for. Without one, its data would go with every update.
func (s *Spec) Cover(volumes []string) {
	slices.Sort(volumes)
	for _, v := range volumes {
		v = strings.TrimSuffix(v, "/")
		covered := slices.ContainsFunc(s.Folders, func(f Folder) bool {
			return v == f.Inside || strings.HasPrefix(v, f.Inside+"/") || f.Drive == "" && f.Sub() == (Folder{Inside: v}).Sub()
		})
		if !covered && ValidInside(v) && len(s.Folders) < maxAllFolders {
			s.Folders = append(s.Folders, Folder{Inside: v})
		}
	}
}

// Parse reads a description strictly: known members only, each once, and
// nothing behind it.
func Parse(raw []byte) (*Spec, error) {
	if !onceEach(raw) {
		return nil, errors.New("a member twice")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var s Spec
	if err := dec.Decode(&s); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	return &s, nil
}

// onceEach: no object of the text names a member twice, in any letter case.
func onceEach(raw []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var value func() bool
	value = func() bool {
		t, err := dec.Token()
		if err != nil {
			return false
		}
		d, open := t.(json.Delim)
		if !open {
			return true
		}
		seen := map[string]bool{}
		for dec.More() {
			if d == '{' {
				k, err := dec.Token()
				name, ok := k.(string)
				if err != nil || !ok || seen[strings.ToLower(name)] || name != strings.ToLower(name) {
					return false
				}
				seen[name] = true
			}
			if !value() {
				return false
			}
		}
		_, err = dec.Token()
		return err == nil
	}
	return value()
}
