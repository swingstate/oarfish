package monitor

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/swingstate/oarfish/backend/internal/metrics"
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
	StateRunning = "running" // a look that is not read yet
)

// checkStates is the closed set of check states.
var checkStates = []string{StateOK, StateFinding, StateFailed, StateAbsent, StateNever, StateOff, StateRunning}

// fileState is the layout of monitor.json.
type fileState struct {
	Schema int                 `json:"schema"`
	Jobs   map[JobID]*jobState `json:"jobs"`
	// History: the person switched the recording on (ORB-MON-017).
	History bool `json:"history,omitempty"`
	// Place: where the history is kept (M13); absent means the system drive.
	Place *Place `json:"place,omitempty"`
	// Thresholds: limits the person set (ORB-MON-021); absent means the defaults.
	Thresholds *metrics.Thresholds `json:"thresholds,omitempty"`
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
		// A check that a newer release added has no result yet.
		if js.Checks == nil {
			js.Checks = map[CheckID]checkState{}
		}
		for _, c := range d.checks {
			if _, ok := js.Checks[c]; !ok {
				js.Checks[c] = checkState{State: StateNever}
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

// writeThrottle is the smallest gap between two writes of a run that changed
// only times or good values (ORB-MON-003, SD card): a run of a job whose
// interval is shorter than an hour is written at most once an hour. The first
// write is never throttled, so that the file exists from the first wake.
const writeThrottle = time.Hour

// saveState writes the state atomically, only when it changed. It answers the
// canonical bytes it wrote (or would have written).
func (s *Service) saveState() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveLocked(true)
}

// saveLocked is saveState with the lock held. atOnce says the change is
// significant — a setting, a state, a value that is a finding, a finding — or
// that the job's interval is an hour or more: it is written at once. A run of
// a shorter-interval job that changed only times or good measured values is
// written at most once an hour (ORB-MON-003, corrected 2027-01-01: times
// change on every run, and the microSD card pays for every write).
func (s *Service) saveLocked(atOnce bool) {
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
	if !atOnce && !s.lastWriteAt.IsZero() && s.cfg.Clock.Now().Sub(s.lastWriteAt) < writeThrottle {
		return // throttled: at most one write an hour for times-only changes
	}
	if err := s.cfg.WriteFile(filepath.Join(s.cfg.Dir, stateFileName), append(data, '\n')); err != nil {
		return
	}
	s.lastWritten = data
	s.lastWriteAt = s.cfg.Clock.Now()
}

// significantFinding is what of a finding a write must not wait for.
type significantFinding struct {
	ID    string `json:"id"`
	Level string `json:"level"`
}

// significantState is the canonical form of the part of a job state that a
// write must not wait for: the settings, the state of every check, and the id
// and level of every finding. Measured values, times and the failure counter
// are not part of it: a finding that stays would otherwise be written with
// every reading (ORB-MON-003, SD card).
func significantState(js *jobState) []byte {
	view := struct {
		On       bool                 `json:"on"`
		EveryMin int                  `json:"every_min"`
		Checks   map[CheckID]string   `json:"checks"`
		Findings []significantFinding `json:"findings"`
	}{On: js.On, EveryMin: js.EveryMin, Checks: map[CheckID]string{}}
	for c, cs := range js.Checks {
		view.Checks[c] = cs.State
	}
	for _, f := range js.Findings {
		view.Findings = append(view.Findings, significantFinding{f.ID, f.Level})
	}
	raw, err := json.Marshal(view)
	if err != nil {
		return nil
	}
	return raw
}
