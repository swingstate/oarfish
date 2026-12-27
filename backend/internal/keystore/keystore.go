// Package keystore reads the key list in effect from the update helper's store
// (ADR 0013 R4, R8): the roots the program embeds and the stored changes of
// them, then the higher of the embedded list and the stored ones. It only reads.
// The helper writes the store and keeps its own code for this; a test of this
// package keeps the layout the same.
package keystore

import (
	"errors"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

const (
	// Dir is the helper's state directory.
	Dir = "/var/lib/oarfish-update"

	keysDir     = "keys"
	listPrefix  = "list."
	rootsPrefix = "roots."

	maxRootSteps = 8
	maxEntries   = 64
	maxSig       = 4 << 10
)

// List is the key list in effect: nil when neither the floor nor a stored list
// verifies. store may be nil, then only the floor counts.
func List(store *os.Root, roots trustkey.Roots, floor []byte, floorSigs [][]byte) *relverify.KeyList {
	if store != nil {
		for i := 0; i < maxRootSteps; i++ {
			n := roots.Version + 1
			data, sigs, ok := signed(store, keysDir+"/"+rootsPrefix+strconv.Itoa(n), relverify.RootChangeName(n))
			if !ok {
				break
			}
			next, err := relverify.VerifyRootChange(roots, data, sigs)
			if err != nil {
				break
			}
			roots = next
		}
	}
	var best *relverify.KeyList
	if floor != nil {
		if l, err := relverify.VerifyKeyList(floor, floorSigs, roots); err == nil {
			best = l
		}
	}
	for _, n := range versions(store) {
		if best != nil && n <= best.ListVersion {
			continue
		}
		data, sigs, ok := signed(store, keysDir+"/"+listPrefix+strconv.Itoa(n), relverify.KeyListName)
		if !ok {
			continue
		}
		if l, err := relverify.VerifyKeyList(data, sigs, roots); err == nil && l.ListVersion == n {
			best = l
		}
	}
	return best
}

func versions(store *os.Root) []int {
	if store == nil {
		return nil
	}
	d, err := store.Open(keysDir)
	if err != nil {
		return nil
	}
	defer d.Close()
	entries, err := d.ReadDir(maxEntries)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil
	}
	var out []int
	for _, e := range entries {
		s, ok := strings.CutPrefix(e.Name(), listPrefix)
		if n, err := strconv.Atoi(s); ok && e.IsDir() && err == nil && n > 0 && strconv.Itoa(n) == s {
			out = append(out, n)
		}
	}
	return out
}

// signed reads name and its signature files name.sig.<id> of a folder.
func signed(store *os.Root, dir, name string) ([]byte, [][]byte, bool) {
	data, ok := small(store, dir+"/"+name, relverify.MaxKeyListFile)
	if !ok {
		return nil, nil, false
	}
	d, err := store.Open(dir)
	if err != nil {
		return nil, nil, false
	}
	defer d.Close()
	entries, err := d.ReadDir(maxEntries)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, nil, false
	}
	var sigs [][]byte
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), name+relverify.SigSuffix) {
			if b, ok := small(store, dir+"/"+e.Name(), maxSig); ok {
				sigs = append(sigs, b)
			}
		}
	}
	return data, sigs, true
}

// small reads a regular file of at most limit bytes; a link or a pipe is not
// read.
func small(store *os.Root, name string, limit int) ([]byte, bool) {
	if fi, err := store.Lstat(name); err != nil || !fi.Mode().IsRegular() || fi.Size() > int64(limit) {
		return nil, false
	}
	f, err := store.Open(name)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	return b, err == nil && len(b) <= limit
}
