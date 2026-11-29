package relverify

// layoutFile is one file a bundle may hold, below its top-level directory.
type layoutFile struct {
	name string
	// mode is the one mode of the file, or 0 for a file of the open set form
	// that may be 0644 or 0755.
	mode uint32
	// elf marks the programs, which must be ELF64 little-endian executables
	// for machine 0xB7. A set file of the open form is a program exactly when
	// its mode is 0755.
	elf bool
}

// releaseLayout is the release itself (U5): the files every bundle has. A
// bundle without a component set (the legacy shape) has exactly these.
func releaseLayout() []layoutFile {
	return []layoutFile{
		{name: "LICENSE", mode: 0o644},
		{name: "THIRD_PARTY_NOTICES.txt", mode: 0o644},
		{name: "oarfish", mode: 0o755, elf: true},
		{name: "oarfish.service", mode: 0o644},
	}
}

// linkedSet is the part of a component set that the links of U5 and A21 name:
// the update helper and its three units, the privilege broker and its two
// units. A set of the open form (ADR 0014 S5) has these and may have more
// files of the pattern oarfish-* and catalogue.json, at most 16 in all.
func linkedSet() []layoutFile {
	return []layoutFile{
		{name: "oarfish-update-helper", mode: 0o755, elf: true},
		{name: "oarfish-update-helper.service", mode: 0o644},
		{name: "oarfish-update-helper.socket", mode: 0o644},
		{name: "oarfish-update-recover.service", mode: 0o644},
		{name: "oarfish-broker", mode: 0o755, elf: true},
		{name: "oarfish-broker.service", mode: 0o644},
		{name: "oarfish-broker.socket", mode: 0o644},
	}
}

// LinkedSetFiles returns the names of linkedSet in its fixed order.
func LinkedSetFiles() []string {
	var out []string
	for _, f := range linkedSet() {
		out = append(out, f.name)
	}
	return out
}

// rule returns the rule of a file name in the bundle that m declares: a
// release file, a file of its component set, or the set signature (only when
// the set carries a number).
func (m *Manifest) rule(name string) (layoutFile, bool) {
	for _, f := range releaseLayout() {
		if f.name == name {
			return f, true
		}
	}
	c := m.Components
	if c == nil {
		return layoutFile{}, false
	}
	if name == SetSignatureName {
		return layoutFile{name: name, mode: 0o644}, c.SetNumber > 0
	}
	for _, n := range c.Files {
		if n != name {
			continue
		}
		for _, f := range linkedSet() {
			if f.name == name {
				return f, true
			}
		}
		return layoutFile{name: name}, true
	}
	return layoutFile{}, false
}

// fileCount is the number of files the bundle that m declares has.
func (m *Manifest) fileCount() int {
	n := len(releaseLayout())
	if c := m.Components; c != nil {
		n += len(c.Files)
		if c.SetNumber > 0 {
			n++
		}
	}
	return n
}

// isELFArm64 applies the installer's check_binary (install/install.sh) to the
// first bytes of a file: the magic "\x7fELF", class 64-bit (2), data
// little-endian (1), and machine 0xB7 (AArch64) in e_machine at offset 18.
func isELFArm64(head []byte) bool {
	return len(head) >= 20 && string(head[:6]) == "\x7fELF\x02\x01" && head[18] == 0xb7 && head[19] == 0x00
}
