package operating_system

import (
	"io/fs"
	"slices"
)

// ubuntu is the adapter boundary for Ubuntu Server LTS ARM64 (ORB-HW-010). It
// carries no Ubuntu-specific behaviour. Only the releases in
// qualifiedUbuntuVersions are qualified (D-C168); every other release, and every
// Ubuntu derivative, stays "not yet qualified".
type ubuntu struct{}

// qualifiedUbuntuVersions lists the VERSION_ID values with device evidence
// (docs/UBUNTU_QUALIFICATION.md).
var qualifiedUbuntuVersions = []string{"26.04"}

func (ubuntu) Name() string { return "ubuntu" }
func (ubuntu) Status(rel Release) string {
	if rel.ID == "ubuntu" && slices.Contains(qualifiedUbuntuVersions, rel.VersionID) {
		return StatusQualified
	}
	return StatusNotYetQualified
}
func (ubuntu) Matches(rel Release, _ fs.FS) bool {
	return hasID(rel, "ubuntu")
}
