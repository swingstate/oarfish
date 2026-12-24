package server

import (
	"context"
	"errors"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

type fakeShares struct{ list []brokerclient.Share }

func (f *fakeShares) Shares(context.Context, string) ([]brokerclient.Share, brokerclient.Code) {
	return f.list, brokerclient.CodeSuccess
}

func (f *fakeShares) ShareChange(context.Context, brokerclient.ShareRequest, string, string) (brokerclient.Code, int) {
	return brokerclient.CodeSuccess, 0
}

// Files does not look into a mounted share whose server does not answer.
func TestSilentShareIsNotEntered(t *testing.T) {
	silent := true
	m := &Shares{NewID: func() string { return "0000000000000000" },
		Broker: &fakeShares{list: []brokerclient.Share{{Name: "nas", ID: "a", Mounted: true}, {Name: "off", ID: "b"}}},
		Probe: func(context.Context, string) error {
			if silent {
				return errors.New("no")
			}
			return nil
		}}
	for _, c := range []struct {
		root, path string
		names      []string
		want       bool
	}{
		{"mnt", "nas", nil, true},
		{"mnt", "nas/films", nil, true},
		{"mnt", "", []string{"nas"}, true},
		{"mnt", "", nil, false},
		{"mnt", "other", nil, false},
		{"mnt", "off", nil, false}, // not mounted: an empty folder of this machine
		{"home", "nas", nil, false},
	} {
		if got := m.down(context.Background(), c.root, c.path, c.names...); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
	silent = false
	m.forget()
	if m.down(context.Background(), "mnt", "nas") {
		t.Error("a server that answers counts as silent")
	}
}
