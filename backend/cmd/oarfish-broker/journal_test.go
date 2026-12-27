package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func journalLine(cid, since, priority, unit, before string) string {
	return fmt.Sprintf(`{"v":1,"op":"journal.read","correlation_id":"%s","since":"%s","priority":"%s","unit":"%s","before":"%s"}`, cid, since, priority, unit, before)
}

// journal.read needs no grant, takes closed arguments only and writes them into
// the request of its worker (ADR 0027).
func TestJournalRead(t *testing.T) {
	r := newRig(t)
	for name, line := range map[string]string{
		"window":   journalLine(testCID, "2h", "all", "", ""),
		"priority": journalLine(testCID, "1h", "debug", "", ""),
		"unit":     journalLine(testCID, "1h", "all", "--file=x.service", ""),
		"cursor":   journalLine(testCID, "1h", "all", "", "s=1"),
	} {
		if a := r.ask(t, line); a.Code != codeBadRequest {
			t.Errorf("%s: %+v", name, a)
		}
	}
	if n := len(r.runList()); n != 0 {
		t.Fatalf("%d workers started for refused requests", n)
	}
	if a := r.ask(t, journalLine(testCID, "1h", "warning", "ssh.service", "")); a.Code != codeAccepted {
		t.Fatalf("answer %+v", a)
	}
	if n := len(r.runList()); n != 1 {
		t.Fatalf("%d starts", n)
	}
	body, err := os.ReadFile(filepath.Join(r.requestsDir(), testCID+".json"))
	if err != nil || !strings.Contains(string(body), `"journal":{"since":"1h","priority":"warning","unit":"ssh.service"}`) {
		t.Errorf("request %s %v", body, err)
	}
}
