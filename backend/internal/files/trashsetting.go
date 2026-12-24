package files

import (
	"encoding/json"
	"errors"
	"os"
	"sync"

	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// The one setting of Files (ADR 0017 A3.5): the share of the file system a
// trash may take, in percent; 0 switches the trash off. It has its own file, so
// that an older release, which does not know it, still reads its settings.

const (
	DefaultTrashPercent = 5
	MaxTrashPercent     = 20
)

// TrashSetting is that setting in the state directory.
type TrashSetting struct {
	path string
	mu   sync.Mutex
}

// NewTrashSetting is the setting kept in path.
func NewTrashSetting(path string) *TrashSetting { return &TrashSetting{path: path} }

type trashFile struct {
	Percent *int `json:"trash_percent"`
}

// Percent is the setting; the default when there is none or it cannot be read,
// which keeps deleted entries rather than removing them.
func (s *TrashSetting) Percent() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ok, err := securefile.CheckFile(s.path); err != nil || !ok {
		return DefaultTrashPercent
	}
	data, err := os.ReadFile(s.path)
	var f trashFile
	if err != nil || len(data) > 256 || json.Unmarshal(data, &f) != nil || f.Percent == nil || *f.Percent < 0 || *f.Percent > MaxTrashPercent {
		return DefaultTrashPercent
	}
	return *f.Percent
}

// Set keeps a new setting.
func (s *TrashSetting) Set(percent int) error {
	if percent < 0 || percent > MaxTrashPercent {
		return errors.New("files: percent out of range")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, _ := json.Marshal(trashFile{Percent: &percent})
	return securefile.WriteAtomic(s.path, data)
}
