package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The operations record (ADR 0014 S10, TR1b-1): one line per changing
// operation, appended by the broker to a file only root can read. A service
// that is taken over can send requests that are refused as fast as it likes, so
// those are counted and written as summaries, at most once a minute. The journal
// is volatile on the reference image and the service, which writes the audit
// file, is the part that may be compromised; this is the record the service
// cannot edit.
//
// Never in it: passwords, grants, output of programs, host names, addresses.
// The grant appears as the first 8 hexadecimal digits of its hash, which
// identifies one grant without being usable as one.
const (
	recordFile    = "operations.jsonl"
	recordMaxSize = 256 << 10 // two files, the current and the previous one

	summaryWindow = time.Minute
	summaryKinds  = 8 // lines of one summary, besides the one for everything else
)

type recorder struct {
	dir string
	max int64
	now func() time.Time
	// sync makes an append durable; tests count the calls.
	sync func(*os.File) error

	mu sync.Mutex
	// The refused requests not written yet: one entry with a counter per kind,
	// the kinds beyond summaryKinds in other. Empty when since is zero.
	since time.Time
	kinds []recordLine
	other int
}

// recordLine is one line. The members are fixed; every value is a closed or
// validated one (an operation name, a typed target, a code, a correlation id,
// 8 hexadecimal digits).
type recordLine struct {
	Time   string `json:"time"`
	Op     string `json:"op"`
	Target string `json:"target"`
	Result string `json:"result"`
	CID    string `json:"cid"`
	Grant  string `json:"grant"`
	// Plugin is the member plugin of the request when it names a plugin of
	// the table, else "-" (ADR 0015 P4, G8.2).
	Plugin string `json:"plugin"`
	Count  int    `json:"count,omitempty"` // of a summary line only
}

// summarised says whether a request is counted instead of getting a line of its
// own. A line of its own stays for everything that ran or changed something,
// for a wrong password (the limiter bounds those) and for the refusals that
// come after a rate slot was taken (the window bounds those). admin.close and
// admin.close_all need no proof, so even their success is counted. ran says
// that systemctl was asked to do the job, whatever the code.
func summarised(op string, c code, ran bool) bool {
	if op == opAdminClose || op == opAdminCloseAll {
		return true
	}
	if ran {
		return false
	}
	switch c {
	case codeSuccess, codeAccepted, codeWrongPassword,
		codeJobFailed, codeTimeout, codeStateUnexpected,
		codeUnitInvalid, codeUnitUnknown, codeUnitNotCanonical, codeUnitDenied, codeUnitMasked,
		codeUnitTransient, codeUnitOneshot, codeUnitTemplate, codeRefusedByUnit,
		codeOperationNotOffered, codeAlreadyInState:
		return false
	}
	return true
}

// add appends one line. A failure is not an error of the operation: the record
// is evidence, not a precondition, and a full card must not stop a reboot that
// the person asked for. The journal line of the request is written either way.
func (r *recorder) add(op, target, plugin string, c code, cid, tag string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.append(recordLine{
		Time: r.stamp(r.now()), Op: op, Target: target, Result: string(c), CID: cid, Grant: tag, Plugin: plugin,
	})
}

// reject counts a refused request. Nothing is written until the window ends
// (flushDue) or the broker does (flush). op and target are words of closed sets,
// never a unit name or an operation name the caller chose.
func (r *recorder) reject(op, target, plugin string, c code) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.flushLocked(false)
	if r.since.IsZero() {
		r.since = r.now()
	}
	for i := range r.kinds {
		if k := &r.kinds[i]; k.Op == op && k.Target == target && k.Plugin == plugin && k.Result == string(c) {
			k.Count++
			return err
		}
	}
	if len(r.kinds) == summaryKinds {
		r.other++
		return err
	}
	r.kinds = append(r.kinds, recordLine{Op: op, Target: target, Result: string(c), CID: "-", Grant: "-", Plugin: plugin, Count: 1})
	return err
}

// flushDue writes the summary when its window has ended; flush writes it now.
func (r *recorder) flushDue() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.flushLocked(false)
}

func (r *recorder) flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.flushLocked(true)
}

// flushLocked writes the summary lines with one fsync. The time of a line is
// the start of its window. The counts are dropped even if the write fails, so
// that a failing card is not tried again at every request.
func (r *recorder) flushLocked(now bool) error {
	if r.since.IsZero() || !now && r.now().Sub(r.since) < summaryWindow {
		return nil
	}
	lines := r.kinds
	if r.other > 0 {
		lines = append(lines, recordLine{Op: "-", Target: "-", Result: "other", CID: "-", Grant: "-", Plugin: "-", Count: r.other})
	}
	for i := range lines {
		lines[i].Time = r.stamp(r.since)
	}
	r.since, r.kinds, r.other = time.Time{}, nil, 0
	return r.append(lines...)
}

func (r *recorder) stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// append writes lines with one write and one fsync. Called with r.mu held.
func (r *recorder) append(lines ...recordLine) error {
	var data []byte
	for _, l := range lines {
		line, err := json.Marshal(l)
		if err != nil {
			return err
		}
		data = append(append(data, line...), '\n')
	}
	path := filepath.Join(r.dir, recordFile)
	if fi, err := os.Lstat(path); err == nil && fi.Size()+int64(len(data)) > r.max {
		if err := os.Rename(path, path+".1"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := r.sync(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
