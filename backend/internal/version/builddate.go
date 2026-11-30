package version

import (
	"strconv"
	"time"
)

// BuildTime is the commit time of the build in Unix seconds, injected at link
// time (-X) by the Makefile and the release script. It is the same for every
// build of a commit, so it does not make the bundle irreproducible.
var BuildTime = ""

// floorDate is the build date a binary has when no link-time value exists (a
// plain `go build` or `go test`). It is not moved forward on purpose: a floor
// that is too old only makes the clock rule weaker, never wrong.
var floorDate = time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC)

// BuildDate is the date of the binary. A device clock before it is wrong
// (ADR 0012 N3, clock rule).
func BuildDate() time.Time {
	if sec, err := strconv.ParseInt(BuildTime, 10, 64); err == nil && sec > floorDate.Unix() {
		return time.Unix(sec, 0).UTC()
	}
	return floorDate
}
