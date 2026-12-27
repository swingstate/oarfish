// Package appstore keeps the accepted app list (ADR 0023 A3): a newer signed
// list is verified, stored by the root side and used from then on; the list the
// program carries is the floor. The files the service downloaded are not
// trusted: they are bytes to verify.
package appstore

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/applist"
	"github.com/swingstate/oarfish/backend/internal/relverify"
)

const (
	// ListName and SigName are the file names in the repository
	// (release/apps/), in the download folder and in the store.
	ListName = "apps.json"
	SigName  = "apps.json.sig"

	maxSig    = 4 << 10
	dirPrefix = "list."
	tmpDir    = "incoming"
)

// The refusals of Accept, beside the errors of the file system.
var (
	ErrInvalid   = errors.New("the app list is not valid")
	ErrSignature = errors.New("the signature of the app list does not verify")
	ErrOld       = errors.New("the app list is older than the one in use")
	ErrConflict  = errors.New("the app list has the number of the one in use and other bytes")
)

// Current is the list in use and where it came from.
type Current struct {
	List *applist.List
	// Raw holds its exact bytes.
	Raw []byte
	// Stored: a signed list that was accepted, not the carried one.
	Stored bool
}

// Load is the list in use: the newest stored list whose signature verifies with
// keys and whose number is above the carried one, else the carried one. A
// stored list of a key that was revoked since is not used.
func Load(store *os.Root, floor []byte, keys *relverify.KeyList) (Current, error) {
	l, err := applist.Parse(floor)
	if err != nil {
		return Current{}, ErrInvalid
	}
	best := Current{List: l, Raw: floor}
	for _, n := range storedNumbers(store) {
		if n <= best.List.Number {
			continue
		}
		dir := dirPrefix + strconv.Itoa(n)
		raw, err1 := read(store, dir+"/"+ListName, applist.MaxFile)
		sig, err2 := read(store, dir+"/"+SigName, maxSig)
		if err1 != nil || err2 != nil {
			continue
		}
		if l, err := verify(raw, sig, keys); err == nil && l.Number == n {
			best = Current{List: l, Raw: raw, Stored: true}
		}
	}
	return best, nil
}

// Accept verifies a candidate and, when its number is higher than that of the
// list in use, stores it. changed is false for the list in use itself.
func Accept(store *os.Root, floor, raw, sig []byte, keys *relverify.KeyList) (changed bool, err error) {
	cur, err := Load(store, floor, keys)
	if err != nil {
		return false, err
	}
	// The exact bytes in use are trusted already, whatever signature came with
	// them: a release can carry a list before its own signature is published.
	if bytes.Equal(raw, cur.Raw) {
		return false, nil
	}
	cand, err := verify(raw, sig, keys)
	if err != nil {
		return false, err
	}
	switch {
	case cand.Number < cur.List.Number:
		return false, ErrOld
	case cand.Number == cur.List.Number:
		return false, ErrConflict
	}
	if err := write(store, dirPrefix+strconv.Itoa(cand.Number), raw, sig); err != nil {
		return false, err
	}
	// Older lists are not needed: there is no way back to them.
	for _, n := range storedNumbers(store) {
		if n < cand.Number {
			_ = store.RemoveAll(dirPrefix + strconv.Itoa(n))
		}
	}
	return true, nil
}

// verify parses before it checks the signature: the signed line carries the
// number that the list names.
func verify(raw, sig []byte, keys *relverify.KeyList) (*applist.List, error) {
	if len(sig) > maxSig {
		return nil, ErrSignature
	}
	l, err := applist.Parse(raw)
	if err != nil {
		return nil, ErrInvalid
	}
	if err := relverify.VerifyAppList(int64(l.Number), raw, sig, keys); err != nil {
		return nil, ErrSignature
	}
	return l, nil
}

// write puts the two files into a folder of their own and renames it into
// place, so that a power cut leaves the whole list or none.
func write(store *os.Root, dir string, raw, sig []byte) error {
	if err := store.RemoveAll(tmpDir); err != nil {
		return err
	}
	if err := store.Mkdir(tmpDir, 0o755); err != nil {
		return err
	}
	for name, data := range map[string][]byte{ListName: raw, SigName: sig} {
		f, err := store.OpenFile(tmpDir+"/"+name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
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
	if err := store.RemoveAll(dir); err != nil {
		return err
	}
	if err := store.Rename(tmpDir, dir); err != nil {
		return err
	}
	d, err := store.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func storedNumbers(store *os.Root) []int {
	if store == nil {
		return nil
	}
	entries, err := fs.ReadDir(store.FS(), ".")
	if err != nil {
		return nil
	}
	var out []int
	for _, e := range entries {
		s, ok := strings.CutPrefix(e.Name(), dirPrefix)
		if !ok || !e.IsDir() || len(out) >= 16 {
			continue
		}
		if n, err := strconv.Atoi(s); err == nil && n > 0 && strconv.Itoa(n) == s {
			out = append(out, n)
		}
	}
	return out
}

func read(store *os.Root, name string, limit int) ([]byte, error) {
	f, err := store.Open(name)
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
