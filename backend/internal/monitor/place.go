package monitor

// The place of the history (ADR 0031 M13). The service writes the file into
// its own folder; for another drive the root service copies it there. The copy
// on the system drive stays, so that a drive that is not there loses nothing.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
)

// Place is where the history is kept. Drive "" is the system drive, whose
// folder is fixed.
type Place struct {
	Drive  string `json:"drive"`
	Folder string `json:"folder"`
}

// PlaceBroker is the part of the root service the place needs.
type PlaceBroker interface {
	MonitorPlaceSet(ctx context.Context, drive, folder, grant, cid string) brokerclient.Code
	MonitorStore(ctx context.Context, cid string) brokerclient.Code
}

var (
	// ErrPlaceInvalid: not a drive and folder that can be chosen.
	ErrPlaceInvalid = errors.New("monitor: no such place")
	// ErrPlaceUnusable: the drive is not there or cannot be written.
	ErrPlaceUnusable = errors.New("monitor: the drive cannot be used")
	// ErrPlaceTaken: a folder of that name is there and is not Oarfish's.
	ErrPlaceTaken = errors.New("monitor: the folder is taken")
	// ErrPlaceFailed: the root service did not do it.
	ErrPlaceFailed = errors.New("monitor: the place was not set")

	placeDrive  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	placeFolder = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
)

// storeDeadline bounds one copy.
const storeDeadline = 10 * time.Second

// Valid says whether the place can be chosen.
func (p Place) Valid() bool {
	if p.Drive == "" {
		return p.Folder == "" || p.Folder == historyFolder
	}
	return placeDrive.MatchString(p.Drive) && placeFolder.MatchString(p.Folder)
}

// placeLocked is the place in force (s.mu held).
func (s *Service) placeLocked() Place {
	if s.st.Place == nil {
		return Place{Folder: historyFolder}
	}
	return *s.st.Place
}

func (s *Service) historyDir() string { return filepath.Join(s.cfg.Dir, historyFolder) }

func (s *Service) writeHistoryFile(data []byte) error {
	if err := os.MkdirAll(s.historyDir(), 0o700); err != nil {
		return err
	}
	return s.cfg.WriteFile(filepath.Join(s.historyDir(), historyFileName), data)
}

// loadHistoryLocked reads the history once. A file of the version before is
// moved into the folder; without a file, the one on the chosen drive is taken
// (s.mu held).
func (s *Service) loadHistoryLocked() {
	if s.hist.loaded {
		return
	}
	own := filepath.Join(s.historyDir(), historyFileName)
	if _, err := os.Stat(own); errors.Is(err, os.ErrNotExist) {
		if os.MkdirAll(s.historyDir(), 0o700) == nil {
			_ = os.Rename(filepath.Join(s.cfg.Dir, historyFileName), own)
		}
	}
	dir := s.historyDir()
	if _, err := os.Stat(own); errors.Is(err, os.ErrNotExist) {
		if p := s.placeLocked(); p.Drive != "" {
			dir = filepath.Join(s.cfg.DriveRoot, p.Drive, p.Folder)
		}
	}
	s.hist.load(dir)
}

// storeLocked has the file copied to the chosen drive, if one is chosen. It
// does not wait: a sleeping drive must not hold the page (s.mu held).
func (s *Service) storeLocked() {
	if s.cfg.Places == nil || s.st == nil || s.placeLocked().Drive == "" {
		return
	}
	places, cid := s.cfg.Places, s.cfg.NewID()
	s.stores.Add(1)
	go func() {
		defer s.stores.Done()
		ctx, cancel := context.WithTimeout(context.Background(), storeDeadline)
		defer cancel()
		// A drive that is not there gets the file at the next change of day.
		places.MonitorStore(ctx, cid)
	}()
}

// SetPlace moves the history to a place. grant is the administration mode of
// the person.
func (s *Service) SetPlace(ctx context.Context, p Place, grant string) error {
	if s.cfg.Active == nil || !s.cfg.Active(ctx) {
		return ErrPluginOff
	}
	if !p.Valid() {
		return ErrPlaceInvalid
	}
	if p.Drive == "" {
		p.Folder = historyFolder
	}
	s.mu.Lock()
	s.loadLocked()
	same := s.placeLocked() == p
	s.mu.Unlock()
	if same {
		return nil
	}
	if s.cfg.Places == nil {
		return ErrPlaceFailed
	}
	folder := p.Folder
	if p.Drive == "" {
		folder = ""
	}
	switch s.cfg.Places.MonitorPlaceSet(ctx, p.Drive, folder, grant, s.cfg.NewID()) {
	case brokerclient.CodeSuccess:
	case brokerclient.CodePlaceUnusable:
		return ErrPlaceUnusable
	case brokerclient.CodePlaceTaken:
		return ErrPlaceTaken
	default:
		return ErrPlaceFailed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st.Place = &p
	s.saveLocked(true)
	// A history that is on the drive already is taken over at the next read.
	if _, err := os.Stat(filepath.Join(s.historyDir(), historyFileName)); errors.Is(err, os.ErrNotExist) {
		s.hist = history{}
	}
	return nil
}
