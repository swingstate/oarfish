package host

import "regexp"

// HostUnknown is the state of an object whose facts could not be read: never
// absent (ADR 0015 P10 H4 rule 4).
const HostUnknown = "unknown"

// Object is what the host holds of one software of the table, with its state
// of ADR 0015 P10 H3.
type Object struct {
	Ref   string `json:"ref"`
	State string `json:"state"`
	// Install and Version are those of the package fact.
	Install string `json:"install,omitempty"`
	Version string `json:"version,omitempty"`
	// Unit is systemd's ActiveState word of the software's unit, "" when
	// there is none.
	Unit      string `json:"unit,omitempty"`
	Interface string `json:"interface,omitempty"`
	// Confirmable: the person can confirm the use of this foreign object.
	Confirmable bool `json:"confirmable"`
	// Memory is the state of the memory limits of a container engine: "on",
	// "off" (the kernel can be told to turn them on), "restart" (told, the next
	// start turns them on) or "" (not asked, or not known).
	Memory string `json:"memory,omitempty"`
	// Preflight is the id of the facts shown (H4 rule 3).
	Preflight string `json:"preflight"`
}

// startMasked is the start mode of a masked unit.
const startMasked = "masked"

// ObjectKind is the kind under which a software of the table is recorded in
// the ledger and named in a preflight id.
const ObjectKind = KindPackage

// ObjectOf derives the object of s from the inventory and from recorded, the
// state the ledger holds for it (HostManaged, HostInUse or "").
func ObjectOf(inv Inventory, s Software, recorded string) Object {
	o := Object{Ref: s.Ref}
	known := map[Kind]bool{}
	present, unsure := false, false
	patterns := make([]*regexp.Regexp, 0, len(s.Interfaces))
	for _, p := range s.Interfaces {
		patterns = append(patterns, regexp.MustCompile(p))
	}
	for _, kr := range inv.Kinds {
		known[kr.Kind] = kr.Status == StatusOK
		for _, f := range kr.Facts {
			switch kr.Kind {
			case KindPackage:
				if f.Ref == s.Ref && f.State == StateInstalled {
					o.Install, o.Version, present = f.Install, f.Version, true
				}
			case KindUnit:
				for _, u := range s.Units {
					switch {
					case f.Ref != u:
					// A masked unit with nothing else is what a removal leaves
					// behind: it cannot start and is no installation.
					case f.State == StatePresent && f.StartMode != startMasked:
						o.Unit, present = f.Active, true
					case f.State == StateUnknown:
						unsure = true
					}
				}
			case KindInterface:
				for _, re := range patterns {
					if o.Interface == "" && re.MatchString(f.Ref) {
						o.Interface, present = f.Ref, true
					}
				}
			}
		}
	}
	switch {
	case !present && (unsure || !(known[KindPackage] && known[KindUnit] && known[KindInterface])):
		o.State = HostUnknown
	case recorded == HostManaged && (!present || o.Install != InstallPackage):
		o.State = HostDrifted
	case !present:
		o.State = HostAbsent
	case recorded == HostManaged:
		o.State = HostManaged
	case recorded == HostInUse:
		o.State = HostInUse
	default:
		o.State = HostForeign
	}
	// Only a program that the package or the vendor's binary brings can be
	// used; a snap or an interface alone cannot.
	o.Confirmable = o.State == HostForeign && (o.Install == InstallPackage || o.Install == InstallBinary)
	o.Preflight = PreflightID(string(ObjectKind), s.Ref, o.State)
	return o
}
