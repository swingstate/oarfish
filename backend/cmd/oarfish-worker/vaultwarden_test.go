package main

import (
	"strings"
	"testing"
)

// An app that needs HTTPS is reachable over loopback only; the service answers
// its port on the home network (ADR 0012 A10).
func TestVaultwardenStaysOnLoopback(t *testing.T) {
	c := deployChoice{Template: "vaultwarden", Port: 8081, LogMB: 5, MinFreeGB: 2}
	if !c.valid() {
		t.Fatal("the choice is refused")
	}
	line := strings.Join(deployArgs(c, "/srv/oarfish-apps/vaultwarden", ""), " ")
	for _, want := range []string{"--publish 127.0.0.1:8081:80 ", "--env IP_HEADER=X-Real-IP", "--volume /srv/oarfish-apps/vaultwarden/data:/data "} {
		if !strings.Contains(line, want) {
			t.Errorf("missing %q in %s", want, line)
		}
	}
	if strings.Count(line, "--publish") != 1 {
		t.Errorf("more than one port: %s", line)
	}
	if !containerTemplates["vaultwarden"].https || containerTemplates["excalidraw"].https {
		t.Error("wrong apps are marked for HTTPS")
	}
}
