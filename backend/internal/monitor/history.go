package monitor

// The bounded history of the plugin (ADR 0031 M10, ORB-MON-017, -018). Off by
// default. It takes only what the scheduled jobs measured anyway: 24 hours in
// memory, and one value per day and series for 30 days in one small file,
// written at the change of the day and at an orderly stop. A gap stays a gap.

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/metrics"
)

const (
	// historyFolder is the folder of the history, in the folder of the service
	// and, by default, on a drive.
	historyFolder   = "oarfish-monitoring"
	historyFileName = "monitor-history.json"
	maxHistoryBytes = 64 << 10
	historyDays     = 30
	historySeries   = 24
	// minTrendDays is how many day values an estimate needs (ORB-MON-018).
	minTrendDays = 7
	dayLayout    = "2006-01-02"
)

// HistoryPoint is one value of one series.
type HistoryPoint struct {
	At    string  `json:"at"`
	Value float64 `json:"value"`
}

// HistoryData is the answer of GET /api/v1/monitor/history. The series are
// temp, fan, power, raid, drive, apps, memory (KiB of the apps) and
// disk:<mount point>; a state is 0 (good) or 1 (a finding).
type HistoryData struct {
	SchemaVersion int                       `json:"schema_version"`
	On            bool                      `json:"on"`
	Day           map[string][]HistoryPoint `json:"day"`
	Month         map[string][]HistoryPoint `json:"month"`
	// FullInDays: an estimate for a file system whose level rises.
	FullInDays map[string]int     `json:"full_in_days"`
	Limits     metrics.Thresholds `json:"limits"`
}

type sample struct {
	at time.Time
	v  float64
}

// dayValue collects the values of the running day.
type dayValue struct {
	max, sum, last float64
	n              int
}

// value is what stands for the day: the mean of the fan, the last level of a
// volume, and else the highest (the worst state).
func (d dayValue) value(series string) float64 {
	switch {
	case series == "fan":
		return math.Round(d.sum / float64(d.n))
	case strings.HasPrefix(series, "disk:"):
		return d.last
	}
	return d.max
}

type history struct {
	loaded bool
	recent map[string][]sample
	today  string
	day    map[string]dayValue
	// days holds the finished days: date to series to value.
	days map[string]map[string]float64
}

type historyFile struct {
	Schema int                           `json:"schema"`
	Days   map[string]map[string]float64 `json:"days"`
}

func (h *history) load(dir string) {
	if h.loaded {
		return
	}
	h.loaded, h.recent, h.day, h.days = true, map[string][]sample{}, map[string]dayValue{}, map[string]map[string]float64{}
	raw, err := os.ReadFile(filepath.Join(dir, historyFileName))
	if err != nil || len(raw) > maxHistoryBytes {
		return
	}
	var f historyFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&f) != nil || f.Schema != 1 || len(f.Days) > historyDays {
		return // an unreadable file means an empty history
	}
	for date, values := range f.Days {
		if _, err := time.Parse(dayLayout, date); err == nil && len(values) <= historySeries {
			h.days[date] = values
		}
	}
}

// roll ends the running day when the date changed and drops what is too old.
// It says whether there is something new to write.
func (h *history) roll(now time.Time) bool {
	date := now.Local().Format(dayLayout)
	if h.today == date {
		return false
	}
	done := h.close()
	h.today, h.day = date, map[string]dayValue{}
	oldest := now.Local().AddDate(0, 0, 1-historyDays).Format(dayLayout)
	for d := range h.days {
		if d < oldest {
			delete(h.days, d)
		}
	}
	return done
}

// close puts the running day to the finished ones. A day read from the file
// (an orderly stop before) keeps what the new values do not replace.
func (h *history) close() bool {
	if h.today == "" || len(h.day) == 0 {
		return false
	}
	values := h.days[h.today]
	if values == nil {
		values = map[string]float64{}
	}
	for series, d := range h.day {
		v := d.value(series)
		if old, ok := values[series]; ok && series != "fan" && !strings.HasPrefix(series, "disk:") {
			v = math.Max(v, old)
		}
		values[series] = v
	}
	h.days[h.today] = values
	for len(h.days) > historyDays {
		delete(h.days, slices.Min(keys(h.days)))
	}
	return true
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (h *history) add(series string, at time.Time, v float64) {
	if _, known := h.recent[series]; !known && len(h.recent) >= historySeries {
		return
	}
	from := at.Add(-24 * time.Hour)
	list := append(h.recent[series], sample{at, v})
	for len(list) > 0 && list[0].at.Before(from) {
		list = list[1:]
	}
	// The shortest interval is 5 minutes; manual runs add a few.
	if len(list) > 400 {
		list = list[len(list)-400:]
	}
	h.recent[series] = list
	d := h.day[series]
	if d.n == 0 || v > d.max {
		d.max = v
	}
	d.sum, d.last, d.n = d.sum+v, v, d.n+1
	h.day[series] = d
}

// readings are the values of one run of a job.
func readings(checks map[CheckID]checkState) map[string]float64 {
	out := map[string]float64{}
	number := func(v any) (float64, bool) {
		switch n := v.(type) {
		case float64:
			return n, true
		case int:
			return float64(n), true
		}
		return 0, false
	}
	put := func(series string, check CheckID, param string) {
		if v, ok := number(checks[check].Params[param]); ok {
			out[series] = v
		}
	}
	put("temp", CheckTemperature, "celsius")
	put("fan", CheckFan, "rpm")
	put("memory", CheckApps, "memory_kib")
	for series, check := range map[string]CheckID{"power": CheckPower, "raid": CheckRAID, "drive": CheckDriveHealth, "apps": CheckApps} {
		switch checks[check].State {
		case StateOK:
			out[series] = 0
		case StateFinding:
			out[series] = 1
		}
	}
	if volumes, ok := checks[CheckDisk].Params["volumes"].(map[string]any); ok {
		for mount, v := range volumes {
			if n, ok := number(v); ok {
				out["disk:"+mount] = n
			}
		}
	}
	return out
}

// recordLocked adds a run to the history (s.mu held).
func (s *Service) recordLocked(now time.Time, checks map[CheckID]checkState) {
	if !s.st.History || !s.cfg.ClockSet(now) {
		return
	}
	s.loadHistoryLocked()
	write := s.hist.roll(now)
	values := readings(checks)
	for _, series := range keys(values) {
		s.hist.add(series, now, values[series])
	}
	if write {
		s.writeHistoryLocked()
	}
}

func (s *Service) writeHistoryLocked() {
	data, err := json.Marshal(historyFile{Schema: 1, Days: s.hist.days})
	if err != nil || len(data) > maxHistoryBytes {
		return
	}
	if s.writeHistoryFile(append(data, '\n')) == nil {
		s.storeLocked()
	}
}

// dropHistoryLocked forgets what was stored (the switch is off).
func (s *Service) dropHistoryLocked() {
	s.hist = history{}
	_ = os.Remove(filepath.Join(s.historyDir(), historyFileName))
	_ = os.Remove(filepath.Join(s.cfg.Dir, historyFileName))
	// The copy on a drive goes with it.
	s.storeLocked()
}

// stopHistoryLocked writes the running day at an orderly stop.
func (s *Service) stopHistoryLocked() {
	if s.hist.loaded && s.hist.close() {
		s.writeHistoryLocked()
	}
}

// fullInDays estimates from the day values when a volume is full, only from
// minTrendDays values and only while the level rises.
func fullInDays(dates []string, values []float64) (int, bool) {
	if len(values) < minTrendDays {
		return 0, false
	}
	var xs []float64
	first, _ := time.Parse(dayLayout, dates[0])
	for _, d := range dates {
		t, err := time.Parse(dayLayout, d)
		if err != nil {
			return 0, false
		}
		xs = append(xs, t.Sub(first).Hours()/24)
	}
	n := float64(len(values))
	var sx, sy, sxx, sxy float64
	for i, y := range values {
		sx, sy, sxx, sxy = sx+xs[i], sy+y, sxx+xs[i]*xs[i], sxy+xs[i]*y
	}
	den := n*sxx - sx*sx
	if den == 0 {
		return 0, false
	}
	slope := (n*sxy - sx*sy) / den
	last := values[len(values)-1]
	// Less than a hundredth of a percent a day is "the same".
	if slope < 0.01 || last <= values[0] {
		return 0, false
	}
	return int(math.Ceil((100 - last) / slope)), true
}

// History answers the data of the charts.
func (s *Service) History() HistoryData {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := HistoryData{SchemaVersion: PageSchemaVersion, On: s.st.History,
		Day: map[string][]HistoryPoint{}, Month: map[string][]HistoryPoint{}, FullInDays: map[string]int{},
		Limits: s.thresholdsLocked()}
	if !s.st.History {
		return out
	}
	s.loadHistoryLocked()
	now := s.cfg.Clock.Now()
	from := now.Add(-24 * time.Hour)
	for series, list := range s.hist.recent {
		for _, p := range list {
			if !p.at.Before(from) {
				out.Day[series] = append(out.Day[series], HistoryPoint{p.at.UTC().Format(time.RFC3339), p.v})
			}
		}
	}
	month := map[string]map[string]float64{}
	for date, values := range s.hist.days {
		month[date] = values
	}
	if s.hist.today != "" && len(s.hist.day) > 0 {
		running := map[string]float64{}
		for series, v := range month[s.hist.today] {
			running[series] = v
		}
		for series, d := range s.hist.day {
			running[series] = d.value(series)
		}
		month[s.hist.today] = running
	}
	for _, date := range keys(month) {
		for series, v := range month[date] {
			out.Month[series] = append(out.Month[series], HistoryPoint{date, v})
		}
	}
	for series, list := range out.Month {
		mount, ok := strings.CutPrefix(series, "disk:")
		if !ok {
			continue
		}
		var dates []string
		var values []float64
		for _, p := range list {
			dates, values = append(dates, p.At), append(values, p.Value)
		}
		if days, ok := fullInDays(dates, values); ok {
			out.FullInDays[mount] = days
		}
	}
	return out
}

// SetHistory switches the history; off deletes what was stored.
func (s *Service) SetHistory(ctx context.Context, on bool) error {
	if s.cfg.Active == nil || !s.cfg.Active(ctx) {
		return ErrPluginOff
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if !on {
		s.dropHistoryLocked()
	}
	if s.st.History != on {
		s.st.History = on
		s.saveLocked(true)
	}
	return nil
}
