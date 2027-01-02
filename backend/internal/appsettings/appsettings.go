// Package appsettings is what a person may change of an app that is already set
// up (ADR 0019 A30). The service, the broker and the worker each check it with
// it. What is not a member here cannot be asked for.
package appsettings

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	maxEnv   = 32
	maxValue = 1024
	// maxFolders counts the folders of a person, not those of the app list.
	maxFolders = 4
	// maxEncoded keeps a change inside one request of the broker (4 KiB).
	maxEncoded = 3000

	FirstPort = 8080
	LastPort  = 8099
)

// The closed lists of a choice. Memory is how many times the limit of the app
// list.
var (
	Memory = []int{1, 2, 4}
	LogMB  = []int{1, 5, 10, 50}
)

// Var is one variable of a person. Its value is a secret whatever it holds.
type Var struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
	// Keep: the value stays as it is; it was never shown.
	Keep bool `json:"keep,omitempty"`
}

// Settings are the values of one app as a person sets them.
type Settings struct {
	Port   int   `json:"port"`
	Memory int   `json:"memory"`
	LogMB  int   `json:"log_mb"`
	Env    []Var `json:"env,omitempty"`
	// Host: the address of an app that was set up for one (SafeBucket).
	Host string `json:"host,omitempty"`
	// Folders are existing folders of the person the app gets beside its own.
	// Without the member they stay as they are; an empty list takes them out.
	Folders *[]owncontainer.Folder `json:"folders,omitempty"`
}

// ValidFolders checks folders: each an existing one below a drive, and each
// place in the container once.
func ValidFolders(folders []owncontainer.Folder) bool {
	if len(folders) > maxFolders {
		return false
	}
	for i, f := range folders {
		if !f.ValidGiven() || slices.ContainsFunc(folders[:i], func(o owncontainer.Folder) bool { return o.Inside == f.Inside }) {
			return false
		}
	}
	return true
}

// reHost is a host name or an IPv4 address.
var reHost = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

// ValidHost: "" or a name or address without a scheme, a port or a path.
func ValidHost(s string) bool { return s == "" || reHost.MatchString(s) }

var reName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// ValidValue: text without a control character or a line separator, so that a
// line of a file holds it.
func ValidValue(s string) bool {
	return len(s) <= maxValue && utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	})
}

// ValidVars checks variables: each name once, a kept one without a value.
func ValidVars(env []Var) bool {
	if len(env) > maxEnv {
		return false
	}
	seen := map[string]bool{}
	for _, v := range env {
		if !reName.MatchString(v.Name) || seen[v.Name] || !ValidValue(v.Value) || v.Keep && v.Value != "" {
			return false
		}
		seen[v.Name] = true
	}
	return true
}

// Valid: every value is one of its list or of the fixed form.
func (s Settings) Valid() bool {
	if s.Port < FirstPort || s.Port > LastPort || !slices.Contains(Memory, s.Memory) ||
		!slices.Contains(LogMB, s.LogMB) || !ValidVars(s.Env) || !ValidHost(s.Host) || s.Folders != nil && !ValidFolders(*s.Folders) {
		return false
	}
	b, err := json.Marshal(s)
	return err == nil && len(b) <= maxEncoded
}

// secretWords mark a name whose value is not shown again.
var secretWords = []string{"SECRET", "PASSWORD", "PASSWD", "KEY", "TOKEN", "CREDENTIAL", "DSN", "_URL", "_URI"}

// Secret reports whether the value of a name is hidden. An address is hidden
// too: it often carries a password.
func Secret(name string) bool {
	upper := strings.ToUpper(name)
	return slices.ContainsFunc(secretWords, func(w string) bool { return strings.Contains(upper, w) })
}

// View is the settings of one app as the page shows them.
type View struct {
	Port   int `json:"port"`
	Memory int `json:"memory"`
	// MemoryMB is the limit of the app list, one time.
	MemoryMB int `json:"memory_mb"`
	// HardwareMB is the memory of the hardware.
	HardwareMB int       `json:"hardware_mb"`
	LogMB      int       `json:"log_mb"`
	Env        []ViewVar `json:"env"`
	// Locked are the names Oarfish sets itself.
	Locked []string `json:"locked"`
	// Host is the address the app is set up for, where it has one.
	Host string `json:"host,omitempty"`
	// Folders are the folders of the person; null from a root side that does
	// not know them.
	Folders []owncontainer.Folder `json:"folders"`
}

// ViewVar is one variable as shown; the value of a secret one stays empty.
type ViewVar struct {
	Name   string `json:"name"`
	Value  string `json:"value,omitempty"`
	Secret bool   `json:"secret,omitempty"`
}

// Valid bounds what an answer of a worker may hold.
func (v *View) Valid() bool {
	if v == nil || v.Port < FirstPort || v.Port > LastPort || !slices.Contains(Memory, v.Memory) || !slices.Contains(LogMB, v.LogMB) ||
		v.MemoryMB < 1 || v.MemoryMB > 1<<20 || v.HardwareMB < 0 || v.HardwareMB > 1<<30 || len(v.Env) > maxEnv || len(v.Locked) > maxEnv || !ValidHost(v.Host) || !ValidFolders(v.Folders) {
		return false
	}
	return !slices.ContainsFunc(v.Env, func(e ViewVar) bool {
		return !reName.MatchString(e.Name) || !ValidValue(e.Value) || e.Secret && e.Value != ""
	}) && !slices.ContainsFunc(v.Locked, func(n string) bool { return !reName.MatchString(n) })
}
