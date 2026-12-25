package applist

import _ "embed"

// floor is the copy of release/apps/apps.json that the programs carry (ADR 0023
// A3), so that a fresh installation works without a second download. A test
// keeps the two equal.
//
//go:embed floor.json
var floor []byte

// Floor parses the list this program carries.
func Floor() (*List, error) { return Parse(floor) }
