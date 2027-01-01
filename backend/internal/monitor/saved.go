package monitor

// What a person set, for the plugin Backup (ADR 0022 A6). The history and the
// last results are data and are not part of it.

import "github.com/swingstate/oarfish/backend/internal/backup"

// Saved answers the settings as they are, also while the plugin is off.
func (s *Service) Saved() *backup.Monitor {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := &backup.Monitor{Jobs: []backup.MonitorJob{}, History: s.st.History}
	for _, d := range jobTable {
		js := s.st.Jobs[d.id]
		out.Jobs = append(out.Jobs, backup.MonitorJob{ID: string(d.id), On: js.On, EveryMin: js.EveryMin})
	}
	if s.st.Thresholds != nil && s.st.Thresholds.Valid() {
		t := backup.Limits(*s.st.Thresholds)
		out.Limits = &t
	}
	if p := s.st.Place; p != nil && p.Drive != "" {
		out.Drive, out.Folder = p.Drive, p.Folder
	}
	return out
}
