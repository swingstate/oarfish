package main

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// The bundle has two shapes (ADR 0010, U14 row G6.2, A20; ADR 0014 S5):
//
//	legacy:     the root directory and LICENSE, THIRD_PARTY_NOTICES.txt, oarfish,
//	            oarfish.service (five entries). For tests and comparison.
//	components: the five above plus a component set of the open form: the
//	            update helper and its three unit files and the privilege broker
//	            and its two unit files (componentLayout, the files the
//	            installed links name), and up to nine further files named
//	            oarfish-* or catalogue.json; at most sixteen set files. With a
//	            set number, the set signature component-set.sig as well. The
//	            manifest then carries the object "components".
const (
	helperName         = "oarfish-update-helper"
	helperServiceName  = "oarfish-update-helper.service"
	helperSocketName   = "oarfish-update-helper.socket"
	recoverServiceName = "oarfish-update-recover.service"
	brokerName         = "oarfish-broker"
	brokerServiceName  = "oarfish-broker.service"
	brokerSocketName   = "oarfish-broker.socket"
)

type layoutFile struct {
	name string
	mode int64
}

var legacyLayout = []layoutFile{
	{"LICENSE", 0o644},
	{"THIRD_PARTY_NOTICES.txt", 0o644},
	{"oarfish", 0o755},
	{"oarfish.service", 0o644},
}

var componentLayout = []layoutFile{
	{helperName, 0o755},
	{helperServiceName, 0o644},
	{helperSocketName, 0o644},
	{recoverServiceName, 0o644},
	{brokerName, 0o755},
	{brokerServiceName, 0o644},
	{brokerSocketName, 0o644},
}

func isComponentFile(name string) bool {
	for _, f := range componentLayout {
		if f.name == name {
			return true
		}
	}
	return false
}

// expectedLayout is the exact set of files, with modes, that a bundle of the
// given shape holds.
func expectedLayout(components bool) []layoutFile {
	l := append([]layoutFile(nil), legacyLayout...)
	if components {
		l = append(l, componentLayout...)
	}
	return l
}

var keyIDPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// unsignedKeyID is components.key_id of a set that nobody signed (set_number
// 0, the dry run and local builds).
const unsignedKeyID = "0000000000000000"

// Components is the manifest object that describes the component set a bundle
// delivers (ADR 0013 R1, R7; ADR 0014 S5). It is present if and only if the
// bundle carries a set.
type Components struct {
	// KeyID is the 16-digit id (lowercase) of the component key that signed
	// the set, unsignedKeyID when SetNumber is 0.
	KeyID string `json:"key_id"`
	// Protocol is the highest protocol the delivered helper implements.
	Protocol int `json:"protocol"`
	// RootsVersion is the version of the roots the delivered helper embeds.
	RootsVersion int `json:"roots_version"`
	// SetNumber is the number of the signed set line, 0 for an unsigned set.
	SetNumber int64 `json:"set_number"`
	// Files are the names of the files of the set, sorted.
	Files []string `json:"files"`
}

// componentsInput is the component set of a bundle: its files (every set name
// with its mode) and what the manifest says about it.
type componentsInput struct {
	Files        []setFile
	Data         map[string][]byte
	KeyID        string
	Protocol     int
	RootsVersion int
	SetNumber    int64
	SetSig       []byte
}

func (c *componentsInput) validate() error {
	have := map[string]setFile{}
	for _, f := range c.Files {
		have[f.name] = f
		if len(c.Data[f.name]) == 0 {
			return fmt.Errorf("components: %s must not be empty", f.name)
		}
		if f.mode == 0o755 {
			if err := checkARM64ELF(c.Data[f.name]); err != nil {
				return fmt.Errorf("components: %s: %w", f.name, err)
			}
		}
	}
	for _, f := range componentLayout {
		got, ok := have[f.name]
		if !ok {
			return fmt.Errorf("components: the set lacks %s, which the installed links name", f.name)
		}
		if got.mode != f.mode {
			return fmt.Errorf("components: %s has mode %04o, want %04o", f.name, got.mode, f.mode)
		}
	}
	if _, err := setHash(c.Files); err != nil {
		return fmt.Errorf("components: %w", err)
	}
	if (c.SetNumber == 0) != (c.SetSig == nil) || c.SetNumber < 0 {
		return errors.New("components: a set number and a set signature come together")
	}
	if c.SetNumber == 0 && c.KeyID != unsignedKeyID {
		return errors.New("components: an unsigned set has the key id 0000000000000000")
	}
	return nil
}

// checkARM64ELF applies the installer's check_binary (install/install.sh): ELF
// magic, 64-bit class, little-endian data, machine 0xB7 (AArch64).
func checkARM64ELF(b []byte) error {
	if len(b) < 20 {
		return errors.New("too short for an ELF header")
	}
	if string(b[:6]) != "\x7fELF\x02\x01" {
		return errors.New("not a 64-bit little-endian ELF file")
	}
	if b[18] != 0xb7 || b[19] != 0x00 {
		return errors.New("not a 64-bit ARM (aarch64) executable")
	}
	return nil
}

// checkContents requires the manifest's contents to be exactly the files, with
// exactly the modes, of the shape the manifest declares through "components":
// the four release files, and with a set its files (the seven linked ones with
// their modes, further set names with 0644 or 0755) and, when it has a number,
// the set signature.
func checkContents(mf *Manifest) error {
	root := strings.TrimSuffix(mf.Bundle.File, ".tar.gz")
	want := map[string]string{} // path -> mode ("" for 0644 or 0755)
	for _, f := range legacyLayout {
		want[root+"/"+f.name] = fmt.Sprintf("%04o", f.mode)
	}
	if c := mf.Components; c != nil {
		for _, n := range c.Files {
			want[root+"/"+n] = ""
		}
		for _, f := range componentLayout {
			if _, ok := want[root+"/"+f.name]; !ok {
				return fmt.Errorf("manifest: components.files lacks %s", f.name)
			}
			want[root+"/"+f.name] = fmt.Sprintf("%04o", f.mode)
		}
		if c.SetNumber > 0 {
			want[root+"/"+setSignatureName] = "0644"
		}
	}
	seen := map[string]bool{}
	for _, e := range mf.Contents {
		mode, ok := want[e.Path]
		if !ok {
			if mf.Components == nil && isComponentFile(strings.TrimPrefix(e.Path, root+"/")) {
				return fmt.Errorf("manifest: contents lists %s but there is no components object", e.Path)
			}
			return fmt.Errorf("manifest: contents lists unexpected entry %s", e.Path)
		}
		if seen[e.Path] {
			return fmt.Errorf("manifest: contents lists %s twice", e.Path)
		}
		seen[e.Path] = true
		if (mode != "" && e.Mode != mode) || (mode == "" && e.Mode != "0644" && e.Mode != "0755") {
			return fmt.Errorf("manifest: %s has mode %s, want %s", e.Path, e.Mode, mode)
		}
	}
	for p := range want {
		if !seen[p] {
			if mf.Components != nil && isComponentFile(strings.TrimPrefix(p, root+"/")) {
				return fmt.Errorf("manifest: components object is present but contents does not list %s", p)
			}
			return fmt.Errorf("manifest: contents does not list %s", p)
		}
	}
	return nil
}

// setFilesOf returns the set files of a manifest from its contents.
func setFilesOf(mf *Manifest) []setFile {
	root := strings.TrimSuffix(mf.Bundle.File, ".tar.gz") + "/"
	in := map[string]bool{}
	for _, n := range mf.Components.Files {
		in[n] = true
	}
	var out []setFile
	for _, e := range mf.Contents {
		n := strings.TrimPrefix(e.Path, root)
		if in[n] {
			mode := int64(0o644)
			if e.Mode == "0755" {
				mode = 0o755
			}
			out = append(out, setFile{name: n, mode: mode, sha: e.SHA256})
		}
	}
	return out
}

// checkExtras validates the additive manifest fields of ADR 0010 (U4). The
// version of the manifest must already be valid.
func checkExtras(mf *Manifest) error {
	r := mf.Requirements
	if r.MinInstalledVersion != nil {
		v := *r.MinInstalledVersion
		if !versionPattern.MatchString(v) {
			return fmt.Errorf("manifest: requirements.min_installed_version %q is not a SemVer version", v)
		}
		if compareSemver(v, mf.Version) > 0 {
			return fmt.Errorf("manifest: requirements.min_installed_version %s is newer than version %s", v, mf.Version)
		}
	}
	if r.HelperProtocol != nil && *r.HelperProtocol < 1 {
		return fmt.Errorf("manifest: requirements.helper_protocol is %d, want at least 1", *r.HelperProtocol)
	}
	if c := mf.Components; c != nil {
		if !keyIDPattern.MatchString(c.KeyID) {
			return fmt.Errorf("manifest: components.key_id %q is not 16 lowercase hexadecimal digits", c.KeyID)
		}
		if c.Protocol < 1 || c.RootsVersion < 1 || c.SetNumber < 0 {
			return fmt.Errorf("manifest: components.protocol, roots_version or set_number is out of range")
		}
		if c.SetNumber == 0 && c.KeyID != unsignedKeyID {
			return fmt.Errorf("manifest: an unsigned set (set_number 0) has the key id %s", unsignedKeyID)
		}
		if len(c.Files) == 0 || len(c.Files) > maxSetFiles || !sort.StringsAreSorted(c.Files) {
			return fmt.Errorf("manifest: components.files names %d files or is not sorted", len(c.Files))
		}
		for i, n := range c.Files {
			if !validSetName(n) || (i > 0 && c.Files[i-1] == n) {
				return fmt.Errorf("manifest: components.files names %q, not a set name or twice", n)
			}
		}
		if r.HelperProtocol != nil && *r.HelperProtocol > c.Protocol {
			return fmt.Errorf("manifest: requirements.helper_protocol %d is greater than components.protocol %d", *r.HelperProtocol, c.Protocol)
		}
	}
	return nil
}

// compareSemver orders two versions that match versionPattern by SemVer 2.0
// precedence: -1, 0 or 1. Numeric parts are compared as digit strings (length,
// then text), so no integer can overflow.
func compareSemver(a, b string) int {
	core := func(v string) (string, string) {
		c, pre, _ := strings.Cut(v, "-")
		return c, pre
	}
	ac, ap := core(a)
	bc, bp := core(b)
	as, bs := strings.Split(ac, "."), strings.Split(bc, ".")
	for i := range as {
		if c := compareNumeric(as[i], bs[i]); c != 0 {
			return c
		}
	}
	switch {
	case ap == bp:
		return 0
	case ap == "":
		return 1 // a release is newer than its own prereleases
	case bp == "":
		return -1
	}
	ai, bi := strings.Split(ap, "."), strings.Split(bp, ".")
	for i := 0; i < len(ai) && i < len(bi); i++ {
		if c := compareIdentifier(ai[i], bi[i]); c != 0 {
			return c
		}
	}
	return compareInt(len(ai), len(bi))
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func compareNumeric(a, b string) int {
	if c := compareInt(len(a), len(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

func compareIdentifier(a, b string) int {
	an, bn := isDigits(a), isDigits(b)
	switch {
	case an && bn:
		return compareNumeric(a, b)
	case an:
		return -1 // numeric identifiers sort below alphanumeric ones
	case bn:
		return 1
	}
	return strings.Compare(a, b)
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
