package server

import (
	"slices"
	"sync"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/relverify"
)

// appWork is the last work on an app that is followed like a deploy: while it
// runs and, when it failed, after its end. The page picks it up again after it
// was left, so that a failure is not missed. It is kept in memory only.
type appWork struct {
	Operation string `json:"operation"`
	// Step is deploy, create, update, update_back, update_forget, remove_data or settings_set.
	Step string `json:"step"`
	// App is the id of an app of the list, Own the name of an own container.
	App string `json:"app,omitempty"`
	Own string `json:"own,omitempty"`
	// Result says why it failed; empty while it runs.
	Result string `json:"result,omitempty"`
}

// appWorks keeps the last work and the names it needs: a step names a container
// or a plan by its id.
type appWorks struct {
	mu     sync.Mutex
	last   *appWork
	rows   []brokerclient.Container
	plan   string
	own    string
	change bool
}

// listed keeps the containers of the newest list.
func (w *appWorks) listed(rows []brokerclient.Container) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rows = slices.Clone(rows)
}

// planned keeps the name of the own container of the newest plan.
func (w *appWorks) planned(plan, name string, change bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.plan, w.own, w.change = plan, name, change
}

// begin keeps a work that was accepted. container names the app of an update,
// plan the own container that is created.
func (w *appWorks) begin(work appWork, container, plan string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if i := slices.IndexFunc(w.rows, func(r brokerclient.Container) bool { return container != "" && r.ID == container }); i >= 0 {
		work.App, work.Own = w.rows[i].Template, w.rows[i].Own
	}
	if plan != "" && plan == w.plan {
		work.Own = w.own
		if w.change {
			work.Step = "settings_set"
		}
	}
	w.last = &work
}

// changes reports whether the plan changes a container that is there.
func (w *appWorks) changes(plan string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return plan != "" && plan == w.plan && w.change
}

// end keeps a failure and forgets a work that did what it should. An update
// that found nothing newer did not fail.
func (w *appWorks) end(operation string, code brokerclient.Code) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case w.last == nil || w.last.Operation != operation:
	case code == brokerclient.CodeSuccess, code == brokerclient.CodeAlreadyInState && (w.last.Step == "update" || w.last.Step == "settings_set"):
		w.last = nil
	default:
		w.last.Result = string(code)
	}
}

func (w *appWorks) current() *appWork {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil {
		return nil
	}
	c := *w.last
	return &c
}

// verifiedApps is what the page says about the marks (ADR 0023 C): this
// hardware and system in words, and the apps whose listed version was tested on
// both, with the date.
type verifiedApps struct {
	Hardware string            `json:"hardware"`
	System   string            `json:"system"`
	Apps     map[string]string `json:"apps"`
}

// verifiedHere takes the marks that hold for this hardware, this system and this
// version of Oarfish. nil when the hardware is not known.
func verifiedHere(src DeviceSource, running string, marks []brokerclient.AppMark) *verifiedApps {
	if src == nil {
		return nil
	}
	r := src.Result()
	if r.Hardware.Model == "" || r.OS.VersionID == "" {
		return nil
	}
	v := &verifiedApps{Hardware: r.Hardware.Model, System: r.OS.PrettyName, Apps: map[string]string{}}
	if r.OS.Adapter == "raspberry_pi_os" {
		// It calls itself Debian.
		v.System = "Raspberry Pi OS " + r.OS.VersionID
	}
	now, err := relverify.ParseVersion(running)
	if err != nil {
		return v
	}
	for _, m := range marks {
		from, err := relverify.ParseVersion(m.Oarfish)
		if err != nil || relverify.Compare(now, from) < 0 || m.Board != r.Profile.ID || m.System != r.OS.Adapter+" "+r.OS.VersionID {
			continue
		}
		v.Apps[m.Template] = max(v.Apps[m.Template], m.Date)
	}
	return v
}
