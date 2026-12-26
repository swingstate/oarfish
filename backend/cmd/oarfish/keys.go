package main

import (
	"os"

	"github.com/swingstate/oarfish/backend/internal/keystore"
	"github.com/swingstate/oarfish/backend/internal/relverify"
	"github.com/swingstate/oarfish/backend/internal/trustkey"
)

// storedKeys is the key list in effect: the built-in one or a newer one the
// update helper stored. nil when none verifies, and then no list is accepted.
func storedKeys() *relverify.KeyList {
	roots, err := trustkey.EmbeddedRoots()
	if err != nil {
		return nil
	}
	var store *os.Root
	if r, err := os.OpenRoot(keystore.Dir); err == nil {
		defer r.Close()
		store = r
	}
	floor, byRoot, _ := trustkey.Floor()
	var sigs [][]byte
	for _, s := range byRoot {
		sigs = append(sigs, s)
	}
	return keystore.List(store, roots, floor, sigs)
}
