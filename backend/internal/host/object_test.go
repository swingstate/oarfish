package host

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"
)

// The states of Tailscale from fixtures (ADR 0015 P10 H3, ADR 0016 T5): the
// facts come from a synthetic tree and a synthetic service list.
func TestObjectStatesOfTailscale(t *testing.T) {
	sw := Product[0]
	file := func(data string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(data)} }
	status := func(pkgs string) *fstest.MapFile {
		return file("Package: base-files\nStatus: install ok installed\nVersion: 1\n\n" + pkgs)
	}
	const pkg = "Package: tailscale\nStatus: install ok installed\nVersion: 1.104.6\n\n"
	const keyring = "Package: tailscale-archive-keyring\nStatus: install ok installed\nVersion: 1.35.181\n\n"
	tun := fstest.MapFS{
		"var/lib/dpkg/status":                status(pkg),
		"sys/class/net/tailscale0/tun_flags": file("0x5001\n"),
	}
	clean := fstest.MapFS{"var/lib/dpkg/status": status("")}
	active := []UnitRow{{Name: "tailscaled.service", LoadState: "loaded", ActiveState: "active", StartMode: "enabled"}}
	for _, c := range []struct {
		name     string
		fs       fstest.MapFS
		units    []UnitRow
		unitsOK  bool
		recorded string
		state    string
		confirm  bool
	}{
		{"nothing there", clean, nil, true, "", HostAbsent, false},
		{"only the vendor's keyring", fstest.MapFS{"var/lib/dpkg/status": status(keyring)}, nil, true, "", HostAbsent, false},
		{"removed: only the masked unit is left", clean, []UnitRow{{Name: "tailscaled.service", LoadState: "masked", ActiveState: "inactive", StartMode: "masked"}}, true, "", HostAbsent, false},
		// The service list still says enabled for a while after a removal.
		{"removed: the list is older than the mask", fstest.MapFS{"var/lib/dpkg/status": status(""), "etc/systemd/system/tailscaled.service": {Data: []byte("/dev/null"), Mode: fs.ModeSymlink}},
			[]UnitRow{{Name: "tailscaled.service", LoadState: "not-loaded", ActiveState: "inactive", StartMode: "enabled"}}, true, "", HostAbsent, false},
		{"a package and its service", tun, active, true, "", HostForeign, true},
		{"confirmed", tun, active, true, HostInUse, HostInUse, false},
		{"confirmed and gone", clean, nil, true, HostInUse, HostAbsent, false},
		{"set up by Oarfish", tun, active, true, HostManaged, HostManaged, false},
		{"set up by Oarfish and gone", clean, nil, true, HostManaged, HostDrifted, false},
		{"set up by Oarfish, now a binary", fstest.MapFS{"var/lib/dpkg/status": status(""), "usr/bin/tailscale": file("x")}, nil, true, HostManaged, HostDrifted, false},
		{"a binary without a package", fstest.MapFS{"var/lib/dpkg/status": status(""), "usr/bin/tailscale": file("x")}, nil, true, "", HostForeign, true},
		{"a snap", fstest.MapFS{"var/lib/dpkg/status": status(""), "snap/bin/tailscale": file("x")}, nil, true, "", HostForeign, false},
		{"an interface alone, as of a container", fstest.MapFS{"var/lib/dpkg/status": status(""), "sys/class/net/tailscale0/tun_flags": file("1")}, nil, true, "", HostForeign, false},
		{"another tunnel is not ours", fstest.MapFS{"var/lib/dpkg/status": status(""), "sys/class/net/tun0/tun_flags": file("1")}, nil, true, "", HostAbsent, false},
		{"no package database", fstest.MapFS{}, nil, true, "", HostUnknown, false},
		{"no service list", clean, nil, false, "", HostUnknown, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if len(c.fs) > 0 {
				c.fs["sys/class/net/lo/type"] = file("772\n") // the interfaces can be listed
			}
			r := New(Config{FS: c.fs, Table: Product, Units: func(context.Context) ([]UnitRow, bool) { return c.units, c.unitsOK }})
			o := ObjectOf(r.Inventory(context.Background()), sw, c.recorded)
			if o.State != c.state || o.Confirmable != c.confirm {
				t.Errorf("state = %q confirmable %v, want %q %v (%+v)", o.State, o.Confirmable, c.state, c.confirm, o)
			}
			if o.Preflight != PreflightID("package", "tailscale", c.state) {
				t.Errorf("preflight does not name the state %q", c.state)
			}
		})
	}
}

// What the page shows of a foreign Tailscale comes from the inventory alone.
func TestObjectFactsOfTailscale(t *testing.T) {
	fs := fstest.MapFS{
		"var/lib/dpkg/status":                {Data: []byte("Package: tailscale\nStatus: install ok installed\nVersion: 1.104.6\n\n")},
		"sys/class/net/tailscale0/tun_flags": {Data: []byte("1")},
	}
	r := New(Config{FS: fs, Table: Product, Units: func(context.Context) ([]UnitRow, bool) {
		return []UnitRow{{Name: "tailscaled.service", LoadState: "loaded", ActiveState: "active"}}, true
	}})
	o := ObjectOf(r.Inventory(context.Background()), Product[0], "")
	want := Object{Ref: "tailscale", State: HostForeign, Install: InstallPackage, Version: "1.104.6", Unit: "active", Interface: "tailscale0", Confirmable: true}
	want.Preflight = o.Preflight
	if o != want {
		t.Errorf("object = %+v, want %+v", o, want)
	}
}

// The preflight id of a foreign Tailscale; the worker holds the same vector.
func TestTailscalePreflightVector(t *testing.T) {
	const want = "15f871ebd4002f5cea173224e88282acac813d9c4523c982e5548f1a1fbfb2b9"
	if got := PreflightID("package", "tailscale", "foreign"); got != want {
		t.Errorf("preflight = %s", got)
	}
}

func TestProductTableIsValid(t *testing.T) {
	if !validTable(Product) {
		t.Fatal("the product table breaks its own forms")
	}
	for _, bad := range []Software{
		{Ref: "x", Domain: DomainNetwork, Interfaces: []string{"tailscale.*"}},
		{Ref: "x", Domain: DomainNetwork, StateDirs: []string{"var/lib/x"}},
		{Ref: "x", Domain: DomainNetwork, Sources: SourceFiles{Own: []string{"/etc/../x"}}},
	} {
		if validTable([]Software{bad}) {
			t.Errorf("accepted %+v", bad)
		}
	}
}
