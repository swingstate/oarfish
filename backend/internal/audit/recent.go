package audit

import (
	"bufio"
	"encoding/json"
	"os"
	"slices"
	"strings"
)

// Record is one stored entry, as the account page reads it.
type Record struct {
	Time   string `json:"time"`
	Action Action `json:"action"`
	Target Target `json:"target"`
	Result Result `json:"result"`
	Count  int    `json:"count"`
}

// Recent returns up to limit of the newest entries for which keep says yes,
// the newest first. It reads the current file and the one before it.
func (l *Log) Recent(limit int, keep func(Action) bool) []Record {
	l.Flush()
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	out := []Record{}
	for i := 0; i < 2 && i < l.files && len(out) < limit; i++ {
		f, err := os.Open(l.file(i))
		if err != nil {
			continue
		}
		var found []Record
		s := bufio.NewScanner(f)
		for s.Scan() {
			var r Record
			if json.Unmarshal(s.Bytes(), &r) == nil && keep(r.Action) {
				found = append(found, r)
				if len(found) > limit {
					found = found[1:]
				}
			}
		}
		_ = f.Close()
		for j := len(found) - 1; j >= 0 && len(out) < limit; j-- {
			out = append(out, found[j])
		}
	}
	return out
}

// Change is one stored entry with its account, as the tab Änderungen reads it.
type Change struct {
	Time   string `json:"time"`
	User   string `json:"user"`
	Action Action `json:"action"`
	Target Target `json:"target"`
	Result Result `json:"result"`
	Count  int    `json:"count"`
}

// Changes returns up to limit of the newest entries for which keep says yes,
// from all files of both rings, the newest first, and whether older ones were
// left out.
func (l *Log) Changes(limit int, keep func(Action) bool) ([]Change, bool) {
	out, more := l.changes(limit, keep)
	if l.rej != nil {
		rejected, moreRejected := l.rej.changes(limit, keep)
		out, more = append(out, rejected...), more || moreRejected
		// RFC 3339 in UTC sorts as text.
		slices.SortStableFunc(out, func(a, b Change) int { return strings.Compare(b.Time, a.Time) })
	}
	if len(out) > limit {
		return out[:limit], true
	}
	return out, more
}

// changes reads the files of one ring, the newest first.
func (l *Log) changes(limit int, keep func(Action) bool) ([]Change, bool) {
	l.Flush()
	l.writeMu.Lock()
	defer l.writeMu.Unlock()
	out := []Change{}
	for i := 0; i < l.files; i++ {
		if len(out) > limit {
			break
		}
		f, err := os.Open(l.file(i))
		if err != nil {
			continue
		}
		var found []Change
		s := bufio.NewScanner(f)
		for s.Scan() {
			var c Change
			if json.Unmarshal(s.Bytes(), &c) == nil && keep(c.Action) {
				found = append(found, c)
				if len(found) > limit+1 {
					found = found[1:]
				}
			}
		}
		_ = f.Close()
		slices.Reverse(found)
		out = append(out, found...)
	}
	if len(out) > limit {
		return out[:limit], true
	}
	return out, false
}
