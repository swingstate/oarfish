// Package boardlist reads, checks and keeps the signed list of board profiles
// (ADR 0026) that can be installed apart from a release. The list is data only:
// a profile names handlers that are compiled into the program. Board profiles
// are used by the unprivileged service alone, so the service verifies and
// stores them itself; every use verifies the stored bytes again.
package boardlist

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/swingstate/oarfish/backend/internal/platform/profiles"
	"github.com/swingstate/oarfish/backend/internal/relverify"
)

const (
	// ListName and SigName are the file names in the repository
	// (release/boards/) and in the store.
	ListName = "boards.json"
	SigName  = "boards.json.sig"

	// MaxList and MaxSig bound the two files.
	MaxList = 256 << 10
	MaxSig  = 4 << 10

	maxProfiles = 128
	dirPrefix   = "list."
	tmpDir      = "incoming"
)

// The refusals of Install, beside the errors of the file system.
var (
	ErrInvalid   = errors.New("the board list is not valid")
	ErrSignature = errors.New("the signature of the board list does not verify")
	ErrOld       = errors.New("the board list is older than the one in use")
	ErrConflict  = errors.New("the board list has the number of the one in use and other bytes")
)

// List is a parsed list.
type List struct {
	Number int
	// Profiles are the board and SoC profiles this program understands.
	Profiles []*profiles.Profile
	// Skipped counts the profiles it does not understand, typically because
	// they need a newer Oarfish.
	Skipped int
}

// Parse decodes a list strictly. A profile that this program does not accept
// is left out and counted, so that one new board does not stop the others.
func Parse(data []byte) (*List, error) {
	var doc struct {
		SchemaVersion int               `json:"schema_version"`
		ListNumber    int               `json:"list_number"`
		Profiles      []json.RawMessage `json:"profiles"`
	}
	if len(data) == 0 || len(data) > MaxList {
		return nil, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, ErrInvalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, ErrInvalid
	}
	if doc.SchemaVersion != 1 || doc.ListNumber < 1 || doc.ListNumber > 1<<30 || len(doc.Profiles) == 0 || len(doc.Profiles) > maxProfiles {
		return nil, ErrInvalid
	}
	l := &List{Number: doc.ListNumber}
	seen := map[string]bool{}
	for _, raw := range doc.Profiles {
		p, err := profiles.Parse(raw)
		if err != nil || (p.Kind != profiles.KindBoard && p.Kind != profiles.KindSoCFamily) {
			l.Skipped++
			continue
		}
		if seen[p.ProfileID] {
			return nil, ErrInvalid
		}
		seen[p.ProfileID] = true
		l.Profiles = append(l.Profiles, p)
	}
	return l, nil
}

// Manager holds the list in use.
type Manager struct {
	// Store is the service's folder for installed lists.
	Store *os.Root
	// Keys is the key list in effect; nil when none verifies.
	Keys func() *relverify.KeyList

	mu sync.Mutex
}

// Current is the newest stored list that verifies, nil when there is none.
func (m *Manager) Current() *List {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, _ := m.current()
	return l
}

func (m *Manager) current() (*List, []byte) {
	var best *List
	var bytesOf []byte
	for _, n := range m.stored() {
		if best != nil && n <= best.Number {
			continue
		}
		dir := dirPrefix + strconv.Itoa(n)
		raw, err1 := m.read(dir+"/"+ListName, MaxList)
		sig, err2 := m.read(dir+"/"+SigName, MaxSig)
		if err1 != nil || err2 != nil {
			continue
		}
		if l, err := m.verify(raw, sig); err == nil && l.Number == n {
			best, bytesOf = l, raw
		}
	}
	return best, bytesOf
}

// Install verifies a list and stores it when its number is higher than that of
// the list in use. changed is false for the list in use itself.
func (m *Manager) Install(raw, sig []byte) (changed bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cand, err := m.verify(raw, sig)
	if err != nil {
		return false, err
	}
	if cur, curRaw := m.current(); cur != nil {
		switch {
		case cand.Number < cur.Number:
			return false, ErrOld
		case cand.Number == cur.Number:
			if !bytes.Equal(raw, curRaw) {
				return false, ErrConflict
			}
			return false, nil
		}
	}
	if err := m.write(dirPrefix+strconv.Itoa(cand.Number), raw, sig); err != nil {
		return false, err
	}
	for _, n := range m.stored() {
		if n < cand.Number {
			_ = m.Store.RemoveAll(dirPrefix + strconv.Itoa(n))
		}
	}
	return true, nil
}

func (m *Manager) verify(raw, sig []byte) (*List, error) {
	if len(sig) > MaxSig {
		return nil, ErrSignature
	}
	l, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	if m.Keys == nil || relverify.VerifyBoardList(int64(l.Number), raw, sig, m.Keys()) != nil {
		return nil, ErrSignature
	}
	return l, nil
}

// write puts both files into a folder of their own and renames it into place,
// so that a power cut leaves the whole list or none.
func (m *Manager) write(dir string, raw, sig []byte) error {
	if m.Store == nil {
		return fs.ErrPermission
	}
	if err := m.Store.RemoveAll(tmpDir); err != nil {
		return err
	}
	if err := m.Store.Mkdir(tmpDir, 0o700); err != nil {
		return err
	}
	for name, data := range map[string][]byte{ListName: raw, SigName: sig} {
		f, err := m.Store.OpenFile(tmpDir+"/"+name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
		if c := f.Close(); err == nil {
			err = c
		}
		if err != nil {
			return err
		}
	}
	if err := m.Store.RemoveAll(dir); err != nil {
		return err
	}
	if err := m.Store.Rename(tmpDir, dir); err != nil {
		return err
	}
	d, err := m.Store.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func (m *Manager) stored() []int {
	if m.Store == nil {
		return nil
	}
	entries, err := fs.ReadDir(m.Store.FS(), ".")
	if err != nil {
		return nil
	}
	var out []int
	for _, e := range entries {
		s, ok := strings.CutPrefix(e.Name(), dirPrefix)
		if n, err := strconv.Atoi(s); ok && err == nil && n > 0 && e.IsDir() && len(out) < 16 && strconv.Itoa(n) == s {
			out = append(out, n)
		}
	}
	return out
}

func (m *Manager) read(name string, limit int) ([]byte, error) {
	f, err := m.Store.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(b) > limit {
		return nil, ErrInvalid
	}
	return b, nil
}
