package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/relverify"
)

// The component comparison (ADR 0010 U5 "releases that change the helper or a
// unit", U2, A20; the open set form of ADR 0014 S5 since TR1a). A release whose component files (the helper,
// the broker and their units) differ from the installed ones brings a component
// set and is applied by the component transaction of U15; a difference of
// oarfish.service alone needs the second confirmation and no component set
// (D6). Since G6.10 step b stage no longer answers installer_required for a
// difference (A16, E1). The staged file is read from the staging tree; the
// installed component files are read through components/active and the
// installed oarfish.service through current/oarfish.service.

// componentFile is one file of the component set: its name from the closed
// list of U2 and whether it is a unit text that the lint checks (U15 rule 3) or
// a program, which is compared by its digest only.
type componentFile struct {
	name string
	unit bool
}

// componentSet is the part of a component set that the links of U5 and A21
// name, in a fixed order: the update helper and its three units, then the
// privilege broker and its two units (A19.1). It is relverify's list of linked
// files, with the unit flag. Since TR1a a set has the open form (ADR 0014 S5):
// these seven and at most nine more files of the pattern oarfish-* and
// catalogue.json; the extra files are compared and hashed like the others and
// are not linked anywhere in TR1a.
var componentSet = []componentFile{
	{helperBinary, false},
	{unitHelperSocket, true},
	{unitHelperService, true},
	{unitRecover, true},
	{brokerBinary, false},
	{unitBrokerSocket, true},
	{unitBrokerService, true},
}

// The two programs of the component set.
const (
	helperBinary = "oarfish-update-helper"
	brokerBinary = "oarfish-broker"
)

// componentNames is the ordered list of the linked files of the set and
// oarfish.service, which travels with the release: the order of the record of
// D6 for these names. Other set files come between the two, sorted by name
// (differsRank).
var componentNames = func() []string {
	out := make([]string, 0, len(componentSet)+1)
	for _, f := range componentSet {
		out = append(out, f.name)
	}
	return append(out, unitService)
}()

// linkedUnit reports whether name is one of the unit texts of the set that
// the lint checks (U15 rule 3).
func linkedUnit(name string) bool {
	for _, f := range componentSet {
		if f.name == name {
			return f.unit
		}
	}
	return false
}

// differsRank orders the names of the record of D6: the linked files in the
// order of componentSet, then other set files by name, then oarfish.service.
// ok is false for a name that can not be in the record.
func differsRank(name string) (rank int, ok bool) {
	for i, f := range componentSet {
		if f.name == name {
			return i, true
		}
	}
	switch {
	case name == unitService:
		return len(componentSet) + 1, true
	case relverify.ValidSetName(name):
		return len(componentSet), true
	}
	return 0, false
}

// differsBefore reports whether a comes before b in the record of D6.
func differsBefore(a, b string) bool {
	ra, _ := differsRank(a)
	rb, _ := differsRank(b)
	if ra != rb {
		return ra < rb
	}
	return a < b
}

// digest is the SHA-256 of one file.
type digest = [sha256.Size]byte

const maxCompareBytes = 128 << 20

// fileDigest streams the SHA-256 of a regular file below root through a
// bounded buffer. Opening is O_NONBLOCK|O_NOFOLLOW so that a FIFO can not
// block it and a final link is not followed.
func fileDigest(root *os.Root, name string) (digest, error) {
	var sum digest
	f, fi, err := openRegular(root, name)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	if fi.Size() > maxCompareBytes {
		return sum, errNotRegular
	}
	h := sha256.New()
	buf := make([]byte, chunk)
	if _, err := io.CopyBuffer(h, io.LimitReader(f, maxCompareBytes+1), buf); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

// fileDigestMode is fileDigest with the permission bits of the file.
func fileDigestMode(root *os.Root, name string) (digest, uint32, error) {
	var sum digest
	f, fi, err := openRegular(root, name)
	if err != nil {
		return sum, 0, err
	}
	defer f.Close()
	if fi.Size() > maxCompareBytes {
		return sum, 0, errNotRegular
	}
	h := sha256.New()
	if _, err := io.CopyBuffer(h, io.LimitReader(f, maxCompareBytes+1), make([]byte, chunk)); err != nil {
		return sum, 0, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, uint32(fi.Mode().Perm()), nil
}

// setFile is one file of a component set as it is on disk.
type setFile struct {
	name string
	mode uint32
	sum  digest
}

// readSet reads every file of a component set directory (components/<id>, or
// the components/ part of a staging directory): each entry must be a regular
// file with a set name and the mode 0644 or 0755, at most 16 of them, and the
// seven linked files must be there. Anything else makes the set unreadable,
// which every caller treats as damaged or as a failure.
func (e *env) readSet(dir string) ([]setFile, error) { return e.readSetWith(dir, nil) }

// readSetWith is readSet that, when onUnit is set, hands the text of each
// linked unit to onUnit, read once: the bytes onUnit sees are the bytes that
// are hashed (U15 rule 3 at activate). A text larger than a unit may be is
// handed over as nil with tooLarge.
func (e *env) readSetWith(dir string, onUnit func(name string, text []byte, tooLarge bool) error) ([]setFile, error) {
	d, err := e.opt.Open(dir)
	if err != nil {
		return nil, err
	}
	entries, err := d.ReadDir(relverify.MaxSetFiles + 1)
	d.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > relverify.MaxSetFiles {
		return nil, errNotRegular
	}
	var out []setFile
	have := map[string]bool{}
	for _, ent := range entries {
		n := ent.Name()
		if !relverify.ValidSetName(n) {
			return nil, errNotRegular
		}
		var sum digest
		var mode uint32
		if onUnit != nil && linkedUnit(n) {
			text, tooLarge, m, err := readUnitMode(e.opt, dir+"/"+n)
			if err != nil {
				return nil, err
			}
			if err := onUnit(n, text, tooLarge); err != nil {
				return nil, err
			}
			sum, mode = sha256.Sum256(text), m
		} else if sum, mode, err = fileDigestMode(e.opt, dir+"/"+n); err != nil {
			return nil, err
		}
		if mode != 0o644 && mode != 0o755 {
			return nil, errNotRegular
		}
		out = append(out, setFile{name: n, mode: mode, sum: sum})
		have[n] = true
	}
	for _, f := range componentSet {
		if !have[f.name] {
			return nil, errNotRegular
		}
	}
	return out, nil
}

// setHash is the set hash of ADR 0013 R1 (relverify.SetHash) of the files, as
// 64 lowercase hexadecimal digits; "" when the files have none, and "" never
// equals a recorded hash.
func setHash(files []setFile) string {
	in := make([]relverify.SetFile, 0, len(files))
	for _, f := range files {
		in = append(in, relverify.SetFile{Name: f.name, Mode: f.mode, SHA256: hex.EncodeToString(f.sum[:])})
	}
	h, err := relverify.SetHash(in)
	if err != nil {
		return ""
	}
	return h
}

// comparison is the result of compareComponents.
type comparison struct {
	// differs are the differing names in the order of differsBefore: a set
	// file whose name, mode or bytes differ, or that only one side has, and
	// oarfish.service.
	differs []string
	// changes are the files the staged set adds, removes or changes in mode
	// compared with the installed set (TR1b-2): names and modes only, by name.
	changes []setChange
	// set: a file of the component set differs, so the release brings a
	// component set (U15 rule 2); oarfish.service alone is not one (D6).
	set bool
	// staged are the files of the staged set, helper the digest of the staged
	// helper binary (D1) and service the digest of the staged oarfish.service.
	staged  []setFile
	helper  digest
	service digest
}

// compareComponents compares the staged set with the active one, and the
// staged oarfish.service with the installed one. It returns
// components_damaged when the installed side can not be read (the active set
// is unreadable or lacks a linked file). Reading the installed side first
// means a damaged set is reported before a difference.
func (r *stageRun) compareComponents(stageDir string) (comparison, errorCode) {
	var c comparison
	installed, err := r.e.readSet("components/" + linkActive)
	if err != nil {
		return c, codeComponentsDamaged
	}
	instService, err := fileDigest(r.e.opt, "current/"+unitService)
	if err != nil {
		return c, codeComponentsDamaged
	}
	staged, err := r.e.readSet(stageDir + "/" + dirComponents)
	if err != nil {
		return c, codeIOError
	}
	if c.service, err = fileDigest(r.e.opt, stageDir+"/"+dirRelease+"/"+unitService); err != nil {
		return c, codeIOError
	}
	c.staged = staged
	old := map[string]setFile{}
	for _, f := range installed {
		old[f.name] = f
	}
	seen := map[string]bool{}
	for _, f := range staged {
		seen[f.name] = true
		if f.name == helperBinary {
			c.helper = f.sum
		}
		o, ok := old[f.name]
		if !ok || o.mode != f.mode || o.sum != f.sum {
			c.differs = append(c.differs, f.name)
		}
		switch {
		case !ok:
			c.changes = append(c.changes, setChange{Name: f.name, Change: changeAdded, Mode: modeText(f.mode)})
		case o.mode != f.mode:
			c.changes = append(c.changes, setChange{Name: f.name, Change: changeMode, Mode: modeText(f.mode)})
		}
	}
	for _, f := range installed {
		if !seen[f.name] {
			c.differs = append(c.differs, f.name) // gone from the new set
			c.changes = append(c.changes, setChange{Name: f.name, Change: changeRemoved, Mode: modeText(f.mode)})
		}
	}
	slices.SortFunc(c.changes, func(a, b setChange) int { return strings.Compare(a.Name, b.Name) })
	c.set = len(c.differs) > 0
	if c.service != instService {
		c.differs = append(c.differs, unitService)
	}
	slices.SortFunc(c.differs, func(a, b string) int {
		switch {
		case differsBefore(a, b):
			return -1
		case differsBefore(b, a):
			return 1
		}
		return 0
	})
	return c, ""
}
