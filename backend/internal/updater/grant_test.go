package updater

import (
	"context"
	"strings"
	"testing"
	"time"
)

// ADR 0014 S3 (TR1b-1): the grant of the session goes to the helper with
// activate, and only to a helper that knows protocol 3.

func TestActivateCarriesTheGrant(t *testing.T) {
	e, _ := ready(t, relOpts{})
	e.helper.status.ProtocolMax = 3
	if err := e.apply(v9); err != nil || e.jobErr() != nil {
		t.Fatalf("%v %v", err, e.jobErr())
	}
	if len(e.helper.grants) != 1 || e.helper.grants[0] != testGrant {
		t.Fatalf("grants %q", e.helper.grants)
	}
}

// A helper before protocol 3 neither knows nor checks a grant: it gets none.
func TestActivateWithAnOlderHelperCarriesNoGrant(t *testing.T) {
	e, _ := ready(t, relOpts{})
	e.helper.status.ProtocolMax = 2
	if err := e.apply(v9); err != nil || e.jobErr() != nil {
		t.Fatalf("%v %v", err, e.jobErr())
	}
	if len(e.helper.grants) != 1 || e.helper.grants[0] != "" {
		t.Fatalf("grants %q", e.helper.grants)
	}
}

// A refusal for a missing mode is shown as it is and never leaves a staged
// release behind (the rule of F2).
func TestActivateRefusedWithoutTheMode(t *testing.T) {
	e, _ := ready(t, relOpts{})
	e.helper.status.ProtocolMax = 3
	e.helper.activateErr = fail(CodeAdminRequired)
	if err := e.apply(v9); err != nil {
		t.Fatal(err)
	}
	if je := e.jobErr(); je == nil || je.Code != CodeAdminRequired {
		t.Fatalf("job error %v", je)
	}
	if e.helper.count("discard") != 1 {
		t.Fatalf("calls %v", e.helper.calls)
	}
	if Text(CodeAdminRequired) == Text(CodeInternal) || !strings.HasSuffix(Text(CodeAdminRequired), ".") {
		t.Error("admin_required has no text of its own")
	}
}

// The second confirmation brings the grant that is valid then.
func TestResumeReplacesTheGrant(t *testing.T) {
	const later = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	e, _ := ready(t, relOpts{})
	e.helper.status.ProtocolMax = 3
	e.helper.stage = func(_ context.Context, v, _ string) (StageInfo, *Error) {
		return StageInfo{Version: v, ComponentsDiffer: true, Differs: []string{"oarfish-update-helper"}}, nil
	}
	slot, _ := e.u.Reserve()
	if err := slot.Start(ApplyRequest{Version: v9, User: "admin", CorrelationID: "0123456789abcdef", Grant: testGrant}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5000 && !e.u.Awaiting(v9); i++ {
		time.Sleep(2 * time.Millisecond)
	}
	if err := e.u.Resume(v9, later); err != nil {
		t.Fatal(err)
	}
	e.settle()
	if len(e.helper.grants) != 1 || e.helper.grants[0] != later {
		t.Fatalf("grants %q", e.helper.grants)
	}
}

// The wire form: protocol 3 with the grant as a member, or the earlier request
// without one. The helper's answer carries its own protocol in v.
func TestActivateOnTheWire(t *testing.T) {
	ans := `{"v":3,"ok":true,"status":"accepted","transaction_id":"00112233445566ff"}` + "\n"
	p := fixed(ans)
	if _, e := helperWith(p).Activate(context.Background(), "1.2.3", "0123456789abcdef", true, testGrant); e != nil {
		t.Fatal(e)
	}
	want := `{"v":3,"op":"activate","version":"1.2.3","correlation_id":"0123456789abcdef","components_confirmed":true,"grant":"` + testGrant + `"}` + "\n"
	if p.last() != want {
		t.Fatalf("got %s", p.last())
	}
	p = fixed(ans)
	if _, e := helperWith(p).Activate(context.Background(), "1.2.3", "0123456789abcdef", false, ""); e != nil {
		t.Fatal(e)
	}
	want = `{"v":1,"op":"activate","version":"1.2.3","correlation_id":"0123456789abcdef","components_confirmed":false}` + "\n"
	if p.last() != want {
		t.Fatalf("got %s", p.last())
	}
	refused := fixed(`{"v":3,"ok":false,"error":"admin_required","message":"The administration mode is not open."}` + "\n")
	if _, e := helperWith(refused).Activate(context.Background(), "1.2.3", "0123456789abcdef", false, testGrant); e == nil || e.Code != CodeAdminRequired {
		t.Fatalf("%v", e)
	}
}
