package main

// The class journal (ADR 0027): the one place that reads the journal. The
// service sends the search text on the connected socket; the worker reads with
// a fixed vector of journalctl, masks every message, and answers on the same
// socket. Nothing is written to a file.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/unitname"
)

const (
	classJournal  = "journal"
	opJournalRead = "journal.read"

	journalctlProgram = "/usr/bin/journalctl"
	journalMemLimit   = 80 << 20

	journalMaxEntries = 200
	journalMaxMessage = 2 << 10
	// journalMaxScan bounds a search that finds little; the answer then names
	// where to go on.
	journalMaxScan = 20000
	journalMaxLine = 256 << 10
	journalMaxAsk  = 1 << 10
	journalTime    = 12 * time.Second
)

var journalCursor = regexp.MustCompile(`^s=[0-9a-f]{32};i=[0-9a-f]{1,16};b=[0-9a-f]{32};m=[0-9a-f]{1,16};t=[0-9a-f]{1,16};x=[0-9a-f]{1,16}$`)

type journalWork struct {
	Since    string `json:"since"`
	Priority string `json:"priority"`
	Unit     string `json:"unit"`
	Before   string `json:"before"`
}

var journalWindows = map[string]time.Duration{"15m": 15 * time.Minute, "1h": time.Hour, "boot": 0}

var journalPriorities = map[string]string{"all": "", "notice": "5", "warning": "4", "error": "3"}

func (w journalWork) valid() bool {
	_, since := journalWindows[w.Since]
	_, priority := journalPriorities[w.Priority]
	unit := w.Unit == "" || w.Unit == "kernel" || unitname.Valid(w.Unit)
	return since && priority && unit && (w.Before == "" || journalCursor.MatchString(w.Before))
}

// journalArgs is the vector of journalctl. The time window is not in it: the
// entries come newest first and the reader stops at the first older one.
func journalArgs(w journalWork) []string {
	a := []string{"--no-pager", "--quiet", "--boot", "--reverse", "--output=json", "--all",
		"--output-fields=MESSAGE,PRIORITY,UNIT,_SYSTEMD_UNIT,_PID,SYSLOG_IDENTIFIER,_TRANSPORT"}
	if p := journalPriorities[w.Priority]; p != "" {
		a = append(a, "--priority="+p)
	}
	switch w.Unit {
	case "":
	case "kernel":
		a = append(a, "--dmesg")
	default:
		a = append(a, "--unit="+w.Unit)
	}
	if w.Before != "" {
		a = append(a, "--cursor="+w.Before)
	}
	return a
}

type journalEntry struct {
	Time     int64  `json:"time"` // milliseconds
	Priority int    `json:"priority"`
	Unit     string `json:"unit"`
	PID      int    `json:"pid,omitempty"`
	Message  string `json:"message"`
	Masked   bool   `json:"masked,omitempty"`
}

type journalAnswer struct {
	Code    string         `json:"code"`
	Entries []journalEntry `json:"entries"`
	// Next is the cursor to go on from, empty at the end of the window.
	Next string `json:"next,omitempty"`
}

// journalSource starts the reading; stop ends it early.
type journalSource func(ctx context.Context, args []string) (out io.Reader, stop func() error, err error)

func runJournalctl(ctx context.Context, args []string) (io.Reader, func() error, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, journalctlProgram, args...)
	cmd.Env = []string{"LC_ALL=C"}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, nil, err
	}
	ended := false
	// After a read to the end the exit status counts; a reader that stops
	// early has killed the program itself.
	return &endReader{r: out, ended: &ended}, func() error {
		if !ended {
			cancel()
		}
		err := cmd.Wait()
		cancel()
		if !ended {
			return nil
		}
		return err
	}, nil
}

type endReader struct {
	r     io.Reader
	ended *bool
}

func (e *endReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if errors.Is(err, io.EOF) {
		*e.ended = true
	}
	return n, err
}

// journalText is a field of journalctl's JSON: a string, or an array of bytes
// when it is not UTF-8. Anything else is empty.
func journalText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n []int
	if json.Unmarshal(raw, &n) == nil {
		b := make([]byte, len(n))
		for i, v := range n {
			b[i] = byte(v)
		}
		return strings.ToValidUTF8(string(b), "�")
	}
	return ""
}

// journalClean removes control and direction characters; line breaks stay.
func journalClean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return r
		case r == '\t':
			return ' '
		case r < 0x20, r >= 0x7f && r <= 0x9f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}

func journalCut(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max] + "…"
}

func parseJournalLine(line []byte) (e journalEntry, cursor string, ok bool) {
	var f map[string]json.RawMessage
	if json.Unmarshal(line, &f) != nil {
		return e, "", false
	}
	us, err := strconv.ParseInt(journalText(f["__REALTIME_TIMESTAMP"]), 10, 64)
	cursor = journalText(f["__CURSOR"])
	if err != nil || !journalCursor.MatchString(cursor) {
		return e, "", false
	}
	e.Time = us / 1000
	e.Priority = 6
	if p, err := strconv.Atoi(journalText(f["PRIORITY"])); err == nil && p >= 0 && p <= 7 {
		e.Priority = p
	}
	e.PID, _ = strconv.Atoi(journalText(f["_PID"]))
	e.Unit = journalText(f["_SYSTEMD_UNIT"])
	// What systemd says about a unit comes from init.scope.
	if about := journalText(f["UNIT"]); about != "" && e.Unit == "init.scope" {
		e.Unit = about
	}
	switch {
	case journalText(f["_TRANSPORT"]) == "kernel":
		e.Unit = "kernel"
	case e.Unit == "" || strings.HasSuffix(e.Unit, ".scope"):
		if id := journalText(f["SYSLOG_IDENTIFIER"]); id != "" {
			e.Unit = id
		}
	}
	e.Unit = journalCut(strings.ReplaceAll(journalClean(e.Unit), "\n", " "), 128)
	// Masked before it is cut, so that a cut never leaves half a secret that
	// no rule sees.
	msg, hidden := maskMessage(journalClean(journalText(f["MESSAGE"])))
	e.Message, e.Masked = journalCut(msg, journalMaxMessage), hidden
	return e, cursor, true
}

// readJournal collects the entries of the window that match the search.
func readJournal(ctx context.Context, w journalWork, search string, source journalSource, now time.Time) (journalAnswer, error) {
	res := journalAnswer{Code: "success", Entries: []journalEntry{}}
	out, stop, err := source(ctx, journalArgs(w))
	if err != nil {
		return res, err
	}
	var oldest int64
	if d := journalWindows[w.Since]; d > 0 {
		oldest = now.Add(-d).UnixMilli()
	}
	search = strings.ToLower(search)
	r := bufio.NewReaderSize(out, journalMaxLine)
	scanned, last := 0, ""
	for {
		line, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			// A line of a size no entry should have is passed over.
			for errors.Is(err, bufio.ErrBufferFull) {
				_, err = r.ReadSlice('\n')
			}
			line = nil
		}
		if e, cursor, ok := parseJournalLine(line); ok && cursor != w.Before {
			if e.Time < oldest {
				break
			}
			scanned++
			last = cursor
			if search == "" || strings.Contains(strings.ToLower(e.Message), search) || strings.Contains(strings.ToLower(e.Unit), search) {
				res.Entries = append(res.Entries, e)
			}
		}
		if len(res.Entries) == journalMaxEntries || scanned == journalMaxScan || ctx.Err() != nil {
			res.Next = last
			break
		}
		if err != nil {
			break
		}
	}
	if err := stop(); err != nil && ctx.Err() == nil {
		return res, err
	}
	return res, nil
}

// journalRead reads the search text to its end and writes the answer.
func journalRead(w journalWork, stream io.ReadWriter, source journalSource, now time.Time) {
	answer := func(a journalAnswer) { _ = json.NewEncoder(stream).Encode(a) }
	raw, err := io.ReadAll(io.LimitReader(stream, journalMaxAsk+1))
	var in struct {
		Search string `json:"search"`
	}
	if err != nil || len(raw) > journalMaxAsk || json.Unmarshal(raw, &in) != nil {
		answer(journalAnswer{Code: "bad_request", Entries: []journalEntry{}})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), journalTime)
	defer cancel()
	res, err := readJournal(ctx, w, in.Search, source, now)
	if err != nil {
		res = journalAnswer{Code: "read_failed", Entries: []journalEntry{}}
	}
	answer(res)
}
