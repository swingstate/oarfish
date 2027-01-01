package monitor

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/swingstate/oarfish/backend/internal/metrics"
	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// The state file of the plugin (ADR 0031 M3, ORB-MON-003): settings, last run,
// last result and next run per job, in the state directory of the service as
// monitor.json. It is schema-versioned, size-bounded, written atomically and
// only when something changed. An unreadable file or an unknown schema means
// the defaults; a step back to a release without the plugin leaves the file
// unused and starts cleanly. No secret, token or log content is ever written.

const (
	// SchemaVersion is the version of the state file layout.
	SchemaVersion = 1
	// stateFileName is the name of the file in the state directory.
	stateFileName = "monitor.json"
	// maxStateBytes bounds the file; a state that would grow beyond it loses
	// its oldest findings first and is not written at all when that does not
	// help.
	maxStateBytes = 64 << 10
	// maxFindingsPerJob bounds the findings one job keeps.
	maxFindingsPerJob = 12
)

// The states of a check on the page (a closed set).
const (
	StateOK      = "ok"      // the last reading was good
	StateFinding = "finding" // the last reading found something
	StateFailed  = "failed"  // the last run failed
	StateAbsent  = "absent"  // the source is not there ("nicht vorhanden")
	StateNever   = "never"   // no run yet
	StateOff     = "off"     // the job is switched off
)

// checkStates is the closed set of check states.
var checkStates = []string{StateOK, StateFinding, StateFailed, StateAbsent, StateNever, StateOff}

// fileState is the layout of monitor.json.
type fileState struct {
	Schema int                 `json:"schema"`
	Jobs   map[JobID]*jobState `json:"jobs"`
}

// jobState is the persisted state of one job.
type jobState struct {
	On       bool                   `json:"on"`
	EveryMin int                    `json:"every_min"`
	LastRun  *time.Time             `json:"last_run,omitempty"`
	NextRun  *time.Time             `json:"next_run,omitempty"`
	Failures int                    `json:"failures"`
	Checks   map[CheckID]checkState `json:"checks,omitempty"`
	Findings []metrics.Alert        `json:"findings,omitempty"`
}

// checkState is the persisted last result of one check.
type checkState struct {
	State  string         `json:"state"`
	At     *time.Time     `json:"at,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

// defaultState is the state of a fresh start: every job on with its default
// interval, never run.
func defaultState() *fileState {
	st := &fileState{Schema: SchemaVersion, Jobs: map[JobID]*jobState{}}
	for _, d := range jobTable {
		st.Jobs[d.id] = &jobState{On: true, EveryMin: int(d.defEvery / time.Minute), Checks: map[CheckID]checkState{}}
		for _, c := range d.checks {
			st.Jobs[d.id].Checks[c] = checkState{State: StateNever}
		}
	}
	return st
}

// loadState reads the state file. Any error, an unknown schema or a value
// outside the closed sets means the defaults (ORB-MON-003); the file is left
// as it is.
func loadState(dir string) (*fileState, []byte) {
	raw, err := os.ReadFile(filepath.Join(dir, stateFileName))
	if err != nil || len(raw) > maxStateBytes {
		return defaultState(), nil
	}
	st, err := decodeState(raw)
	if err != nil {
		return defaultState(), nil
	}
	canonical, err := json.Marshal(st)
	if err != nil {
		return defaultState(), nil
	}
	return st, canonical
}

// decodeState is the strict decoder of the state file.
func decodeState(raw []byte) (*fileState, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var st fileState
	if err := dec.Decode(&st); err != nil {
		return nil, err
	}
	if st.Schema != SchemaVersion {
		return nil, errors.New("unknown schema")
	}
	if st.Jobs == nil {
		return nil, errors.New("no jobs")
	}
	for id, js := range st.Jobs {
		d, ok := jobByID(id)
		if !ok || js == nil {
			return nil, errors.New("unknown job")
		}
		if !d.hasInterval(time.Duration(js.EveryMin) * time.Minute) {
			return nil, errors.New("interval not offered")
		}
		if js.Failures < 0 || js.Failures > 1000 {
			return nil, errors.New("failures out of range")
		}
		for c, cs := range js.Checks {
			if !d.hasCheck(c) || !validCheckState(cs.State) {
				return nil, errors.New("unknown check")
			}
		}
		if len(js.Findings) > maxFindingsPerJob {
			return nil, errors.New("too many findings")
		}
		for _, f := range js.Findings {
			if !validFinding(f) {
				return nil, errors.New("invalid finding")
			}
		}
	}
	// A job of the table that the file does not name gets its defaults.
	for _, d := range jobTable {
		if _, ok := st.Jobs[d.id]; !ok {
			st.Jobs[d.id] = defaultState().Jobs[d.id]
		}
	}
	return &st, nil
}

func validCheckState(s string) bool {
	for _, x := range checkStates {
		if s == x {
			return true
		}
	}
	return false
}

// validFinding checks the closed parts of a stored finding: the level and the
// shape of the translation keys. The params are data and are not judged here.
func validFinding(f metrics.Alert) bool {
	if f.ID == "" || len(f.ID) > 128 {
		return false
	}
	switch f.Level {
	case metrics.LevelCritical, metrics.LevelRelevant, metrics.LevelInformational:
	default:
		return false
	}
	for _, m := range []metrics.Message{f.Cause, f.Impact, f.NextStep} {
		if m.Key == "" || len(m.Key) > 128 {
			return false
		}
	}
	return true
}

// saveState writes the state atomically, only when it changed. It answers the
// canonical bytes it wrote (or would have written).
func (s *Service) saveState() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveLocked()
}

// saveLocked is saveState with the lock held.
func (s *Service) saveLocked() {
	data, err := json.Marshal(s.st)
	if err != nil {
		return
	}
	if len(data) > maxStateBytes {
		// The oldest findings go first; the settings and the last results stay.
		for _, js := range s.st.Jobs {
			if len(js.Findings) > 1 {
				js.Findings = js.Findings[len(js.Findings)-1:]
			}
		}
		data, err = json.Marshal(s.st)
		if err != nil || len(data) > maxStateBytes {
			return // bounded: a state that cannot shrink is not written
		}
	}
	if s.lastWritten != nil && bytes.Equal(data, s.lastWritten) {
		return // written only on change (ORB-NFR-009 direction, D-C73)
	}
	if err := securefile.WriteAtomic(filepath.Join(s.cfg.Dir, stateFileName), append(data, '\n')); err != nil {
		return
	}
	s.lastWritten = data
}
