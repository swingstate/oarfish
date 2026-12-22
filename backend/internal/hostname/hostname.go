// Package hostname holds the rule for a device name that Oarfish sets (ADR
// 0014 A9.2) and reads the static name of the system.
//
// The rule has one definition here. The privilege broker and the worker are
// root programs that import nothing of this module, so each carries a copy;
// the vector testdata/names.json is the test of all of them and of the page.
package hostname

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
)

// MaxLen is the longest name: one DNS label.
const MaxLen = 63

// StaticPath is where the system keeps its static name.
const StaticPath = "/etc/hostname"

// Valid reports whether name may be set as the device name: one DNS label of
// 1 to 63 characters from a to z, 0 to 9 and the hyphen, no hyphen at the
// start or the end, not all digits, and not localhost.
func Valid(name string) bool {
	if len(name) < 1 || len(name) > MaxLen || name == "localhost" {
		return false
	}
	if name[0] == '-' || name[len(name)-1] == '-' {
		return false
	}
	digits := true
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'z', c == '-':
			digits = false
		default:
			return false
		}
	}
	return !digits
}

// ErrStatic says that the static name could not be read or does not pass the
// rule.
var ErrStatic = errors.New("the static host name is not usable")

// ReadStatic reads the static name from path: a regular file, no link, at
// most a few hundred bytes, one line. The service reads it after an operation
// of the root side, because its own running name is a copy from its start
// (ADR 0012 A7 H-1).
func ReadStatic(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", ErrStatic
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return "", ErrStatic
	}
	data, err := io.ReadAll(io.LimitReader(f, 257))
	if err != nil || len(data) > 256 {
		return "", ErrStatic
	}
	name := strings.TrimRight(string(data), "\n")
	if !Valid(name) {
		return "", ErrStatic
	}
	return name, nil
}

// Current is the name the service uses in place of the one from its start
// (ADR 0012 A7 H-1). The service runs with its own copy of the kernel's name,
// which does not follow a change; after an operation of ADR 0014 A9 it takes
// the static name the system has just written, until its next start.
type Current struct {
	v atomic.Pointer[string]
}

// Take reads the static name from path and uses it from now on. A file that
// cannot be read, or a name that does not pass the rule, changes nothing.
func (c *Current) Take(path string) error {
	name, err := ReadStatic(path)
	if err != nil {
		return err
	}
	c.v.Store(&name)
	return nil
}

// Name is the name taken last; false when none was taken since the start.
func (c *Current) Name() (string, bool) {
	if p := c.v.Load(); p != nil {
		return *p, true
	}
	return "", false
}
