package audit

import (
	"testing"
	"time"
)

// The tab Änderungen reads both rings, newest first, with the account.
func TestChanges(t *testing.T) {
	f := newFixture(t)
	f.log.Record(Event{User: "admin-test", Action: LoginSucceeded, Target: TargetSession, Result: Success, CorrelationID: cid})
	f.clock.Advance(time.Second)
	f.log.Record(Event{User: NoUser, Action: LoginFailed, Target: TargetSession, Result: InvalidCredentials, CorrelationID: cid})
	f.clock.Advance(AggregateWindow + FlushDelay)
	f.log.Record(Event{User: "admin-test", Action: ServiceRestart, Target: ServiceTarget("cron.service"), Result: Success, CorrelationID: cid})
	all := func(Action) bool { return true }
	got, more := f.log.Changes(10, all)
	if more || len(got) != 3 || got[0].Action != ServiceRestart || got[0].User != "admin-test" || got[1].Action != LoginFailed || got[2].Action != LoginSucceeded {
		t.Fatalf("got %+v, more %v", got, more)
	}
	if got, more = f.log.Changes(2, all); !more || len(got) != 2 || got[0].Action != ServiceRestart {
		t.Fatalf("limited %+v, more %v", got, more)
	}
}
