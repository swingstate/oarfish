package vocab

import (
	"slices"
	"strings"
	"testing"
)

// The product vocabulary holds only what the steps built so far need
// (AGENT_RULES 6.3): of G9 the status read and the control of Tailscale, its
// package and its software entry, no id of G10 or G11 and not the reserved
// files.source.
func TestProductHoldsOnlyBuiltSteps(t *testing.T) {
	v, err := Product()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Capabilities {
		for _, bad := range []string{"tailscale", "container", "ai.", "files."} {
			if strings.HasPrefix(c.ID, bad) && c.ID != "tailscale.read" && c.ID != "tailscale.control" && c.ID != "container.read" && c.ID != "container.control" && c.ID != "container.deploy" && c.ID != "container.create" &&
				c.ID != "files.read" && c.ID != "files.write" && c.ID != "files.shares" {
				t.Errorf("%s belongs to a later step", c.ID)
			}
		}
		if IsForbidden(c.ID) {
			t.Errorf("%s is in the vocabulary and forbidden", c.ID)
		}
	}
	if len(v.Packages) != 2 || v.Packages[0].Ref != "tailscale" || v.Packages[1].Ref != "podman" || len(v.Packages[0].Touches) == 0 || len(v.Packages[0].Effects) == 0 {
		t.Errorf("package table %v", v.Packages)
	}
	if len(v.Software) != 2 || v.Software[0].Ref != "tailscale" || v.Software[1].Ref != "podman" {
		t.Errorf("software table %v", v.Software)
	}
	if !slices.Equal(v.Sandboxes, []string{"none", "egress"}) {
		t.Errorf("sandbox profiles %v", v.Sandboxes)
	}
	if !slices.Contains(v.OSAdapters, "raspberry_pi_os") || !slices.Contains(v.OSAdapters, "ubuntu") {
		t.Errorf("os adapters %v", v.OSAdapters)
	}
	if !slices.Contains(v.Boards, "raspberry-pi-zero-2-w") || !slices.Contains(v.Boards, "generic-arm64") {
		t.Errorf("boards %v", v.Boards)
	}
	if !slices.Contains(v.Detected, "systemd") {
		t.Errorf("detected %v", v.Detected)
	}
}

func TestLookupCapability(t *testing.T) {
	v, _ := Product()
	for id, want := range map[string]bool{
		"system.read": true, "system.read:x": false, "host.read": false, "host.read:network": true,
		"service.control:x.service": true, "package.install:x": true, "nothing": false,
	} {
		if _, _, ok := v.LookupCapability(id); ok != want {
			t.Errorf("%s: %v", id, ok)
		}
	}
	for id, want := range map[string]bool{"system.power": true, "admin.grant": true, "os.plan": true, "files.source": true, "files.read": false, "network.routes.write": true, "system.read": false, "administrator": false} {
		if IsForbidden(id) != want {
			t.Errorf("IsForbidden(%s) != %v", id, want)
		}
	}
}
