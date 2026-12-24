package audit

import (
	"bufio"
	"encoding/json"
	"os"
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
