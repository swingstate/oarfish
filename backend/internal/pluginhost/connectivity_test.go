package pluginhost

import (
	"testing"

	"github.com/swingstate/oarfish/backend/internal/plugin/manifest"
	"github.com/swingstate/oarfish/backend/internal/plugin/strictjson"
	"github.com/swingstate/oarfish/backend/internal/plugin/vocab"
)

func TestConnectivityAnswers(t *testing.T) {
	state := `{"state":"connected","object_state":"in_use","addresses":["100.64.0.1","fd7a:115c:a1e0::1"],"interface":"tailscale0","network":"example-net"}`
	claims := `{"interface":"tailscale0","prefixes":["100.64.0.1/32"],"default_route":"no","dns":"no","firewall":"no"}`
	check := func(f func(*strictjson.Value) (any, bool), data string) bool {
		v, err := strictjson.Parse([]byte(data), 8)
		if err != nil {
			t.Fatal(err)
		}
		_, ok := f(v)
		return ok
	}
	if !check(checkConnectivityState, state) || !check(checkConnectivityClaims, claims) {
		t.Fatal("a good answer refused")
	}
	for _, bad := range []string{
		`{"state":"connected"}`,
		`{"state":"up","object_state":"in_use","addresses":[],"interface":"","network":""}`,
		`{"state":"error","object_state":"mine","addresses":[],"interface":"","network":""}`,
		`{"state":"error","object_state":"in_use","addresses":["not an address"],"interface":"","network":""}`,
		`{"state":"error","object_state":"in_use","addresses":["100.64.0.1","100.64.0.2","100.64.0.3","100.64.0.4","100.64.0.5"],"interface":"","network":""}`,
		`{"state":"error","object_state":"in_use","addresses":[],"interface":"../x","network":""}`,
		`{"state":"error","object_state":"in_use","addresses":[],"interface":"","network":"a\u0007"}`,
		`{"state":"error","object_state":"in_use","addresses":[],"interface":"","network":"","peers":[]}`,
	} {
		if check(checkConnectivityState, bad) {
			t.Errorf("accepted: %s", bad)
		}
	}
	for _, bad := range []string{
		`{"interface":"","prefixes":["100.64.0.1"],"default_route":"no","dns":"no","firewall":"no"}`,
		`{"interface":"","prefixes":[],"default_route":"yes","dns":"no","firewall":"no"}`,
		`{"interface":"","prefixes":[],"default_route":"no","dns":"no"}`,
	} {
		if check(checkConnectivityClaims, bad) {
			t.Errorf("accepted: %s", bad)
		}
	}
}

// What does not fit is named, and a kernel feature that could not be checked
// is not the same as one that is not there.
func TestPlatformMisses(t *testing.T) {
	v, err := vocab.Product()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := manifest.BuiltinFiles("tailscale")
	m, err := manifest.Decode(b.Manifest, b.Texts, v, manifest.Product)
	if err != nil {
		t.Fatal(err)
	}
	fits := Platform{Arch: "arm64", OSAdapter: "raspberry_pi_os", Board: "generic-arm64", Detected: []string{"systemd", "tun"}}
	for _, c := range []struct {
		want string
		set  func(*Platform)
	}{
		{"", func(*Platform) {}},
		{DetailArch, func(p *Platform) { p.Arch = "amd64" }},
		{DetailOS, func(p *Platform) { p.OSAdapter = "debian_family" }},
		{DetailRequirement, func(p *Platform) { p.Detected = []string{"tun"} }},
		{DetailTunAbsent, func(p *Platform) { p.Detected = []string{"systemd"} }},
		{DetailTunUnknown, func(p *Platform) { p.Detected, p.Unknown = []string{"systemd"}, []string{"tun"} }},
	} {
		p := fits
		c.set(&p)
		if got := platformMisses(m, p); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}
