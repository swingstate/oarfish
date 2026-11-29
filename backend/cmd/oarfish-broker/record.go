package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The operations record (ADR 0014 S10, TR1b-1): one line per changing
// operation, appended by the broker to a file only root can read. The journal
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
)

type recorder struct {
	dir string
	max int64
	now func() time.Time

	mu sync.Mutex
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
}

// add appends one line. A failure is not an error of the operation: the record
// is evidence, not a precondition, and a full card must not stop a reboot that
// the person asked for. The journal line of the request is written either way.
func (r *recorder) add(op, target string, c code, cid, tag string) error {
	line, err := json.Marshal(recordLine{
		Time: r.now().UTC().Format(time.RFC3339), Op: op, Target: target, Result: string(c), CID: cid, Grant: tag,
	})
	if err != nil {
		return err
	}
	line = append(line, '\n')
	r.mu.Lock()
	defer r.mu.Unlock()
	path := filepath.Join(r.dir, recordFile)
	if fi, err := os.Lstat(path); err == nil && fi.Size()+int64(len(line)) > r.max {
		if err := os.Rename(path, path+".1"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(line); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
