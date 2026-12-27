package main

import (
	"io"
	"log/slog"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/lanset"
	"github.com/swingstate/oarfish/backend/internal/settings"
)

// orderNet records what the settings file holds when a listener is enabled.
type orderNet struct {
	t       *testing.T
	dir     string
	events  *[]string
	enabled int
}

func (n *orderNet) Enable() error {
	n.enabled++
	st, err := settings.Load(n.dir)
	if err != nil {
		n.t.Fatal(err)
	}
	if st.Pending != nil {
		n.t.Error("a LAN listener was enabled before the pending change was rolled back")
	}
	*n.events = append(*n.events, "enable")
	return nil
}
func (n *orderNet) Disable()            {}
func (n *orderNet) OwnCA() bool         { return false }
func (n *orderNet) SetOwnCA(bool) error { return nil }
func (n *orderNet) NewKey() error       { return nil }
func (n *orderNet) KeepKey() error      { return nil }
func (n *orderNet) RestoreKey() error   { return nil }

// ADR 0012 N8: an unconfirmed change is rolled back before any listener opens,
// and the LAN follows the value after the rollback.
func TestStartRollsBackBeforeAnyLANListener(t *testing.T) {
	for _, tc := range []struct {
		name  string
		in    settings.Settings
		lanOn bool
	}{
		{"unconfirmed on", settings.Settings{LAN: true, Pending: &settings.Pending{Kind: settings.KindLANOn, Previous: false}}, false},
		{"unconfirmed off", settings.Settings{LAN: false, Pending: &settings.Pending{Kind: settings.KindLANOff, Previous: true}}, true},
		{"unconfirmed certificate", settings.Settings{LAN: true, Pending: &settings.Pending{Kind: settings.KindCertificate, Previous: true}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := settings.Save(dir, tc.in); err != nil {
				t.Fatal(err)
			}
			var events []string
			net := &orderNet{t: t, dir: dir, events: &events}
			var lanOn bool
			err := startLAN(lanset.Config{StateDir: dir, Net: net}, slog.New(slog.NewTextHandler(io.Discard, nil)),
				func(*lanset.Controller) error {
					if st, err := settings.Load(dir); err != nil || st.Pending != nil || net.enabled != 0 {
						t.Errorf("at the loopback listener: %+v %v, %d enabled", st, err, net.enabled)
					}
					events = append(events, "serve")
					return nil
				}, &lanOn)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if tc.lanOn {
				want = 1
			}
			if lanOn != tc.lanOn || net.enabled != want || len(events) == 0 || events[0] != "serve" {
				t.Fatalf("lan %v, %d enabled, order %v", lanOn, net.enabled, events)
			}
		})
	}
}
