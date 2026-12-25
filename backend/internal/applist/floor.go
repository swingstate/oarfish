package applist

import (
	"bytes"
	_ "embed"
)

// floor is the copy of release/apps/apps.json that the programs carry (ADR 0023
// A3), so that a fresh installation works without a second download. A test
// keeps the two equal.
//
//go:embed floor.json
var floor []byte

// FloorBytes are the exact bytes of the carried list.
func FloorBytes() []byte { return bytes.Clone(floor) }

// Floor parses the list this program carries.
func Floor() (*List, error) { return Parse(floor) }

// FloorIDs are the ids of the offered apps of the carried list, sorted as the
// list has them.
func FloorIDs() []string {
	l, err := Floor()
	if err != nil {
		return nil
	}
	var ids []string
	for _, a := range l.Apps {
		if a.State == Offered {
			ids = append(ids, a.ID)
		}
	}
	return ids
}
