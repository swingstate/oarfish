package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// The class hostname (ADR 0014 A9.3; ONB2): system.hostname_set and
// system.hostname_revert set the device name through the system's own
// interface. The worker checks the name again, runs the system's program with
// a fixed argument list whose last element is the checked name, reads the
// static name again, and then lets the one line of /etc/hosts follow. It never
// sets the name itself and writes no other file.
const (
	opHostnameSet    = "system.hostname_set"
	opHostnameRevert = "system.hostname_revert"
	classHostname    = "hostname"

	hostnameProgram = "/usr/bin/hostnamectl"
	staticNameFile  = "/etc/hostname"
	hostsFile       = "/etc/hosts"

	maxHostname     = 63
	maxHostsBytes   = 64 << 10
	hostnameTimeout = 15 * time.Second
	// ownAddress starts the line of /etc/hosts that names the device itself.
	ownAddress = "127.0.1.1"

	refusalHostnameInvalid     = "hostname_invalid"
	refusalHostnameUnsupported = "hostname_unsupported"
	refusalHostnameFailed      = "hostname_failed"
)

// nameSystem is the system as the class sees it. Only tests replace it.
type nameSystem struct {
	program string // the system's program for the name
	static  string // the file of the static name
	hosts   string
	// run starts the program with args and reports whether it ended with 0.
	run func(ctx context.Context, program string, args []string) bool
}

var productionNames = nameSystem{program: hostnameProgram, static: staticNameFile, hosts: hostsFile, run: runHostnameProgram}

// names is the system the operations use.
var names = productionNames

// runHostnameProgram runs the system's program: no shell, no standard input,
// both outputs discarded, the C locale and nothing else in the environment.
func runHostnameProgram(ctx context.Context, program string, args []string) bool {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = []string{"LC_ALL=C"}
	cmd.Dir = "/"
	cmd.WaitDelay = time.Second
	return cmd.Run() == nil
}

// hostnameArgs is the fixed argument list. name is its last element.
func hostnameArgs(name string) []string {
	return []string{"--no-ask-password", "hostname", name}
}

// validHostname is the rule of ADR 0014 A9.2, the worker's copy; the vector
// internal/hostname/testdata/names.json tests it.
func validHostname(name string) bool {
	if len(name) < 1 || len(name) > maxHostname || name == "localhost" {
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

// readSmall reads a regular file of at most limit bytes without following a
// link.
func readSmall(path string, limit int) ([]byte, bool) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(data) > limit {
		return nil, false
	}
	return data, true
}

func (s nameSystem) staticName() (string, bool) {
	data, ok := readSmall(s.static, 256)
	if !ok {
		return "", false
	}
	return strings.TrimRight(string(data), "\n"), true
}

// setName carries both operations: it sets name and returns the refusal.
func (s nameSystem) setName(name string) (refusal string) {
	if !validHostname(name) {
		return refusalHostnameInvalid
	}
	if fi, err := os.Lstat(s.program); err != nil || !fi.Mode().IsRegular() {
		return refusalHostnameUnsupported
	}
	previous, _ := s.staticName()
	ctx, cancel := context.WithTimeout(context.Background(), hostnameTimeout)
	defer cancel()
	if !s.run(ctx, s.program, hostnameArgs(name)) {
		return refusalHostnameFailed
	}
	// The state is read again: the system must hold the name asked for.
	if now, ok := s.staticName(); !ok || now != name {
		return refusalHostnameFailed
	}
	if validHostname(previous) && previous != name {
		// A file of another form is left alone: the name is set either way.
		_ = followHosts(s.hosts, previous, name)
	}
	return refusalNone
}

// followHosts replaces previous by name on the line of the hosts file that
// names the device itself, when exactly one line starts with ownAddress and
// carries previous as a whole word. Every other form of the file is left
// alone. The file is written in place with one write, because the class may
// write this file and not its folder. It reports whether it wrote.
func followHosts(path, previous, name string) bool {
	data, ok := readSmall(path, maxHostsBytes)
	if !ok {
		return false
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	at := -1
	for i, line := range lines {
		if f := bytes.Fields(line); len(f) > 0 && string(f[0]) == ownAddress {
			if at >= 0 {
				return false // two such lines: not a form Oarfish knows
			}
			at = i
		}
	}
	if at < 0 {
		return false
	}
	next, changed := replaceWord(lines[at], previous, name)
	if !changed {
		return false
	}
	lines[at] = next
	out := bytes.Join(lines, nil)
	if len(out) > maxHostsBytes {
		return false
	}
	f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	if _, err := f.WriteAt(out, 0); err != nil {
		return false
	}
	if err := f.Truncate(int64(len(out))); err != nil {
		return false
	}
	return f.Sync() == nil
}

// replaceWord replaces the words of line that equal previous, up to a comment.
// A word is bounded by blanks, tabs, the line end or the start of a comment.
func replaceWord(line []byte, previous, name string) ([]byte, bool) {
	var out []byte
	changed := false
	i := 0
	for i < len(line) {
		c := line[i]
		if c == '#' {
			break
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			out = append(out, c)
			i++
			continue
		}
		j := i
		for j < len(line) && line[j] != ' ' && line[j] != '\t' && line[j] != '\n' && line[j] != '\r' && line[j] != '#' {
			j++
		}
		if string(line[i:j]) == previous {
			out = append(out, name...)
			changed = true
		} else {
			out = append(out, line[i:j]...)
		}
		i = j
	}
	return append(out, line[i:]...), changed
}
