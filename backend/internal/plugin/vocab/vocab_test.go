package vocab

import (
	"slices"
	"strings"
	"testing"
)

// The product vocabulary holds only what G8 needs (AGENT_RULES 6.3): no id of
// G9, G10 or G11, the reserved files.source not, the package and software
// tables empty.
func TestProductHoldsOnlyG8(t *testing.T) {
	v, err := Product()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Capabilities {
		for _, bad := range []string{"tailscale", "container", "ai.", "files."} {
			if strings.HasPrefix(c.ID, bad) {
				t.Errorf("%s belongs to a later step", c.ID)
			}
		}
		if IsForbidden(c.ID) {
			t.Errorf("%s is in the vocabulary and forbidden", c.ID)
		}
	}
	if len(v.Packages) != 0 || len(v.Software) != 0 {
		t.Error("the package and software tables must be empty in G8")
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
	for id, want := range map[string]bool{"system.power": true, "admin.grant": true, "os.plan": true, "files.read": true, "network.routes.write": true, "system.read": false, "administrator": false} {
		if IsForbidden(id) != want {
			t.Errorf("IsForbidden(%s) != %v", id, want)
		}
	}
}
