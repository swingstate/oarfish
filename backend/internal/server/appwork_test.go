package server

import (
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/platform/detector"
	"github.com/swingstate/oarfish/backend/internal/platform/hardware"
	"github.com/swingstate/oarfish/backend/internal/platform/operating_system"
)

func TestAppWorks(t *testing.T) {
	var w appWorks
	w.listed([]brokerclient.Container{{ID: "a", Template: "syncthing"}, {ID: "b", Own: "web"}})
	w.planned("p", "blog", false)

	w.begin(appWork{Operation: "1", Step: "deploy", App: "safebucket"}, "", "")
	if c := w.current(); c == nil || c.App != "safebucket" || c.Result != "" {
		t.Fatalf("running: %+v", c)
	}
	w.end("0", brokerclient.CodeSuccess) // another one
	w.end("1", brokerclient.CodeAppFolder)
	if c := w.current(); c == nil || c.Result != string(brokerclient.CodeAppFolder) {
		t.Fatalf("failed: %+v", c)
	}
	w.begin(appWork{Operation: "2", Step: "update"}, "a", "")
	if c := w.current(); c.App != "syncthing" || c.Own != "" || c.Result != "" {
		t.Errorf("update: %+v", c)
	}
	w.end("2", brokerclient.CodeAlreadyInState)
	if c := w.current(); c != nil {
		t.Errorf("nothing newer is no failure: %+v", c)
	}
	w.begin(appWork{Operation: "3", Step: "create"}, "", "p")
	if c := w.current(); c.Own != "blog" {
		t.Errorf("create: %+v", c)
	}
	w.end("3", brokerclient.CodeSuccess)
	if c := w.current(); c != nil {
		t.Errorf("done: %+v", c)
	}
}

type markDevice struct {
	DeviceSource
	r detector.Result
}

func (d markDevice) Result() detector.Result { return d.r }

func TestVerifiedHere(t *testing.T) {
	d := markDevice{r: detector.Result{
		Hardware: hardware.Info{Model: "Raspberry Pi Zero 2 W Rev 1.0"},
		OS:       operating_system.Info{Adapter: "raspberry_pi_os", VersionID: "13", PrettyName: "Debian GNU/Linux 13 (trixie)"},
		Profile:  detector.ProfileRef{ID: "raspberry-pi-zero-2-w"},
	}}
	mark := func(app, board, system, from, date string) brokerclient.AppMark {
		return brokerclient.AppMark{Template: app, Board: board, System: system, Oarfish: from, Date: date}
	}
	const zero, pios = "raspberry-pi-zero-2-w", "raspberry_pi_os 13"
	v := verifiedHere(d, "0.1.0-alpha.34", []brokerclient.AppMark{
		mark("excalidraw", zero, pios, "0.1.0-alpha.33", "2026-12-26"),
		mark("excalidraw", zero, pios, "0.1.0-alpha.34", "2026-12-28"),
		mark("adguard", "raspberry-pi-5", pios, "0.1.0-alpha.33", "2026-12-26"),
		mark("pihole", zero, "ubuntu 24.04", "0.1.0-alpha.33", "2026-12-26"),
		mark("navidrome", zero, pios, "0.1.0-alpha.35", "2026-12-26"),
		mark("jellyfin", zero, pios, "soon", "2026-12-26"),
	})
	if v == nil || v.System != "Raspberry Pi OS 13" || len(v.Apps) != 1 || v.Apps["excalidraw"] != "2026-12-28" {
		t.Errorf("here: %+v", v)
	}
	if v := verifiedHere(d, "dev", []brokerclient.AppMark{mark("excalidraw", zero, pios, "0.1.0-alpha.33", "2026-12-26")}); v == nil || len(v.Apps) != 0 {
		t.Errorf("a build without a version: %+v", v)
	}
	if verifiedHere(nil, "0.1.0", nil) != nil || verifiedHere(markDevice{}, "0.1.0", nil) != nil {
		t.Error("an unknown hardware has marks")
	}
}
