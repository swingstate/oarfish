package main

import (
	"context"
	"testing"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

func TestRecoverApps(t *testing.T) {
	waits := []time.Duration{0, 0, 0}
	for name, c := range map[string]struct {
		answers []brokerclient.Code
		asked   int
	}{
		"nothing open":  {[]brokerclient.Code{brokerclient.CodeSuccess}, 1},
		"started":       {[]brokerclient.Code{brokerclient.CodeAccepted, brokerclient.CodeSuccess}, 2},
		"busy to end":   {[]brokerclient.Code{brokerclient.CodeBusy, brokerclient.CodeBusy, brokerclient.CodeBusy}, 3},
		"not active":    {[]brokerclient.Code{brokerclient.CodeUnavailable}, 1},
		"never settles": {[]brokerclient.Code{brokerclient.CodeAccepted, brokerclient.CodeAccepted, brokerclient.CodeAccepted}, 3},
	} {
		asked := 0
		recoverApps(context.Background(), func(context.Context, string) brokerclient.Code {
			asked++
			return c.answers[asked-1]
		}, waits, func() string { return "0123456789abcdef" })
		if asked != c.asked {
			t.Errorf("%s: asked %d times, want %d", name, asked, c.asked)
		}
	}
}
