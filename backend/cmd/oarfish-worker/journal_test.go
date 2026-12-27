package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every rule of ADR 0027 point 6 takes its secret out (ORB-LOG-002). The
// values are made up.
func TestJournalMasking(t *testing.T) {
	const s = "Zq9vXr2LmN4pTt7w"
	for name, line := range map[string]string{
		"password":      "login failed password=" + s,
		"token":         "token: " + s,
		"prefixed name": "MYSQL_ROOT_PASSWORD=" + s,
		"json":          `{"client_secret": "` + s + `"}`,
		"api key":       "api_key=" + s + "&x=1",
		"authorization": "Authorization: Basic " + s,
		"bearer":        "sent Bearer " + s,
		"option":        "tool --password " + s + " --quiet",
		"url user":      "fetch https://admin:" + s + "@example.org/x",
		"sign-in":       "open https://login.example.org/a/" + s,
		"invite":        "open https://example.org/invite/" + s,
		"pem":           "-----BEGIN OPENSSH PRIVATE KEY-----\n" + s + "\n-----END OPENSSH PRIVATE KEY-----",
		"pem cut off":   "-----BEGIN PRIVATE KEY-----\n" + s,
		"prefix":        "using ghp_" + s,
		"hex":           "id " + strings.Repeat("9f3a", 10),
		"random":        "value AbCdEf0123456789AbCdEf0123456789xy",
		"base64":        "blob AbCdEf01234/6789AbCdEf0123456789xy+Q==",
	} {
		got, hidden := maskMessage(line)
		if !hidden || !strings.Contains(got, masked) || strings.Contains(got, s) ||
			strings.Contains(got, "9f3a9f3a") || strings.Contains(got, "AbCdEf01234") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestJournalMaskingLeavesOrdinaryLines(t *testing.T) {
	for _, line := range []string{
		"Started ssh.service - OpenBSD Secure Shell server.",
		"Failed password for invalid user from port 22 ssh2",
		"/usr/lib/systemd/system-generators/systemd-fstab-generator exited",
		"mounted 0b6f6a52-6a0e-4c43-9d4e-2f1a4f0a9c11",
		"usb 1-1: new high-speed USB device number 2 using xhci_hcd",
		"see https://example.org/docs/page",
	} {
		if got, hidden := maskMessage(line); hidden {
			t.Errorf("%q became %q", line, got)
		}
	}
}

func cursorOf(i int) string {
	h := strings.Repeat("a", 32)
	return fmt.Sprintf("s=%s;i=%x;b=%s;m=1;t=1;x=1", h, i, h)
}

func journalLines(now time.Time, n int, msg func(int) string) string {
	var b strings.Builder
	for i := range n {
		j, _ := json.Marshal(map[string]string{
			"__CURSOR": cursorOf(i + 1), "__REALTIME_TIMESTAMP": fmt.Sprint(now.Add(-time.Duration(i) * time.Minute).UnixMicro()),
			"MESSAGE": msg(i), "PRIORITY": "4", "_SYSTEMD_UNIT": "ssh.service", "_PID": "7",
		})
		b.Write(j)
		b.WriteByte('\n')
	}
	return b.String()
}

func sourceOf(text string, seen *[]string) journalSource {
	return func(_ context.Context, args []string) (io.Reader, func() error, error) {
		if seen != nil {
			*seen = args
		}
		return strings.NewReader(text), func() error { return nil }, nil
	}
}

func TestJournalWindowSearchAndPages(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ctx := context.Background()
	msg := func(i int) string { return fmt.Sprintf("line %d token=abc%d", i, i) }
	var args []string
	res, err := readJournal(ctx, journalWork{Since: "15m", Priority: "warning", Unit: "ssh.service"}, "", sourceOf(journalLines(now, 40, msg), &args), now)
	if err != nil || len(res.Entries) != 16 || res.Next != "" {
		t.Fatalf("window: %d %q %v", len(res.Entries), res.Next, err)
	}
	if e := res.Entries[0]; e.Unit != "ssh.service" || e.PID != 7 || e.Priority != 4 || !e.Masked || strings.Contains(e.Message, "abc") {
		t.Errorf("entry %+v", e)
	}
	if !slices.Contains(args, "--priority=4") || !slices.Contains(args, "--unit=ssh.service") {
		t.Errorf("args %q", args)
	}
	// The search sees the masked text only.
	res, _ = readJournal(ctx, journalWork{Since: "boot", Priority: "all"}, "abc1", sourceOf(journalLines(now, 40, msg), nil), now)
	if len(res.Entries) != 0 {
		t.Errorf("a search found a masked value: %d", len(res.Entries))
	}
	res, _ = readJournal(ctx, journalWork{Since: "boot", Priority: "all"}, "LINE 3", sourceOf(journalLines(now, 40, msg), nil), now)
	if len(res.Entries) != 11 {
		t.Errorf("search: %d", len(res.Entries))
	}
	// 200 entries, then the cursor of the last one; the next page leaves it out.
	res, _ = readJournal(ctx, journalWork{Since: "boot", Priority: "all"}, "", sourceOf(journalLines(now, 250, msg), nil), now)
	if len(res.Entries) != journalMaxEntries || res.Next != cursorOf(200) {
		t.Fatalf("page: %d %q", len(res.Entries), res.Next)
	}
	res, _ = readJournal(ctx, journalWork{Since: "boot", Priority: "all", Before: cursorOf(1)}, "", sourceOf(journalLines(now, 3, msg), &args), now)
	if len(res.Entries) != 2 || !slices.Contains(args, "--cursor="+cursorOf(1)) {
		t.Errorf("after the cursor: %d %q", len(res.Entries), args)
	}
}

func TestJournalEntryIsCutAndCleaned(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	long := func(int) string { return "a\x1b[31m\u202eb " + strings.Repeat("word ", 1000) }
	res, _ := readJournal(context.Background(), journalWork{Since: "boot", Priority: "all"}, "", sourceOf("not json\n"+journalLines(now, 1, long), nil), now)
	if len(res.Entries) != 1 {
		t.Fatalf("%d entries", len(res.Entries))
	}
	m := res.Entries[0].Message
	if strings.ContainsAny(m, "\x1b\u202e") || len(m) > journalMaxMessage+len("…") {
		t.Errorf("%d %q", len(m), m[:20])
	}
}

func TestJournalRead(t *testing.T) {
	var out bytes.Buffer
	stream := struct {
		io.Reader
		io.Writer
	}{strings.NewReader(`{"search":""}`), &out}
	journalRead(journalWork{Since: "boot", Priority: "all"}, stream, sourceOf("", nil), time.Now())
	if got := strings.TrimSpace(out.String()); got != `{"code":"success","entries":[]}` {
		t.Errorf("answer %s", got)
	}
	for _, w := range []journalWork{
		{Since: "2h", Priority: "all"}, {Since: "boot", Priority: "debug"},
		{Since: "boot", Priority: "all", Unit: "--file=/x"}, {Since: "boot", Priority: "all", Before: "s=1"},
	} {
		if w.valid() {
			t.Errorf("accepted %+v", w)
		}
	}
}
