package main

// The worker of the class monitor (ADR 0031 M13): it copies the history of the
// plugin monitor from the folder of the service to the chosen drive. It reads
// one fixed file, writes only what it decoded from it, and only into a folder
// that root made at the top of a drive Oarfish mounted.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
	"time"
)

const (
	classMonitor = "monitor"

	opMonitorPlaceSet     = "monitor.place_set"
	opMonitorHistoryStore = "monitor.history_store"

	monitorSource   = "/var/lib/oarfish/oarfish-monitoring/monitor-history.json"
	monitorFile     = "monitor-history.json"
	monitorTemp     = ".monitor-history.tmp"
	maxMonitorBytes = 64 << 10

	refusalPlaceUnusable = "place_unusable"
	refusalPlaceTaken    = "place_taken"
)

type monitorWork struct {
	Drive     string `json:"drive"`
	Folder    string `json:"folder"`
	OldDrive  string `json:"old_drive,omitempty"`
	OldFolder string `json:"old_folder,omitempty"`
}

func validMonitorFolder(n string) bool {
	if n == "" || len(n) > 64 || n[0] == '.' || n[0] == '-' || n[0] == '_' {
		return false
	}
	for i := 0; i < len(n); i++ {
		c := n[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func (w monitorWork) valid(op string) bool {
	pair := func(drive, folder string) bool {
		return drive == "" && folder == "" || validVolumeName(drive) && validMonitorFolder(folder)
	}
	if !pair(w.Drive, w.Folder) || !pair(w.OldDrive, w.OldFolder) {
		return false
	}
	if op == opMonitorHistoryStore {
		return w.Drive != "" && w.OldDrive == ""
	}
	return w.Drive != "" || w.OldDrive != ""
}

type monitorStore struct {
	h      packageHost
	source string
}

// monitorData is the file of the service, as far as it is copied.
type monitorData struct {
	Schema int                           `json:"schema"`
	Days   map[string]map[string]float64 `json:"days"`
}

// read is the history of the service, encoded anew; nil with no error means
// that there is none.
func (s monitorStore) read() ([]byte, error) {
	f, err := os.OpenFile(s.h.path(s.source), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxMonitorBytes {
		return nil, errors.New("not the history")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxMonitorBytes+1))
	if err != nil || len(raw) > maxMonitorBytes {
		return nil, errors.New("not the history")
	}
	var d monitorData
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&d) != nil || d.Schema != 1 || len(d.Days) > 30 {
		return nil, errors.New("not the history")
	}
	for date, values := range d.Days {
		if _, err := time.Parse("2006-01-02", date); err != nil || len(values) > 24 {
			return nil, errors.New("not the history")
		}
		for series := range values {
			if len(series) > 128 {
				return nil, errors.New("not the history")
			}
		}
	}
	out, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// drive opens the top of a drive Oarfish mounted and can write to.
func (s monitorStore) drive(name string) (*os.Root, bool) {
	point, ok := s.h.appBase(name)
	if !ok || name == "" {
		return nil, false
	}
	root, err := os.OpenRoot(s.h.path(point))
	return root, err == nil
}

// ours reports whether the folder is one this worker made: a folder, no link,
// of root, and writable for root only.
func ours(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && fi.IsDir() && int(st.Uid) == os.Geteuid() && fi.Mode().Perm()&0o022 == 0
}

// run carries one operation and answers the refusal word.
func (s monitorStore) run(op string, w monitorWork) string {
	data, err := s.read()
	if err != nil {
		return refusalPlaceUnusable
	}
	if w.Drive != "" {
		if refusal := s.put(w.Drive, w.Folder, data, op == opMonitorHistoryStore); refusal != refusalNone {
			return refusal
		}
	}
	if w.OldDrive != "" && (w.OldDrive != w.Drive || w.OldFolder != w.Folder) {
		s.drop(w.OldDrive, w.OldFolder)
	}
	return refusalNone
}

// put makes the folder and writes the file. Without data, a store removes the
// file, because the history was switched off; a change of the place keeps what
// is there, which the service takes over.
func (s monitorStore) put(drive, folder string, data []byte, mirror bool) string {
	top, ok := s.drive(drive)
	if !ok {
		return refusalPlaceUnusable
	}
	defer top.Close()
	switch err := top.Mkdir(folder, 0o755); {
	case err == nil:
		// The unit's mask takes the read of others away; the service needs it.
		if top.Chmod(folder, 0o755) != nil {
			return refusalPlaceUnusable
		}
	case !errors.Is(err, fs.ErrExist):
		return refusalPlaceUnusable
	}
	fi, err := top.Lstat(folder)
	if err != nil {
		return refusalPlaceUnusable
	}
	if !ours(fi) {
		return refusalPlaceTaken
	}
	dir, err := top.OpenRoot(folder)
	if err != nil {
		return refusalPlaceUnusable
	}
	defer dir.Close()
	if now, err := dir.Stat("."); err != nil || !os.SameFile(fi, now) {
		return refusalPlaceTaken
	}
	if data == nil {
		if !mirror {
			return refusalNone
		}
		if err := dir.Remove(monitorFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return refusalPlaceUnusable
		}
		return refusalNone
	}
	_ = dir.Remove(monitorTemp)
	f, err := dir.OpenFile(monitorTemp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return refusalPlaceUnusable
	}
	_, err = f.Write(data)
	// The service reads the file; the unit's mask would take that away.
	if err == nil {
		err = f.Chmod(0o644)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = dir.Rename(monitorTemp, monitorFile)
	}
	if err != nil {
		_ = dir.Remove(monitorTemp)
		return refusalPlaceUnusable
	}
	return refusalNone
}

// drop removes the file of the place before, and its folder when that leaves
// it empty. A drive that is not there keeps both.
func (s monitorStore) drop(drive, folder string) {
	top, ok := s.drive(drive)
	if !ok {
		return
	}
	defer top.Close()
	if fi, err := top.Lstat(folder); err != nil || !ours(fi) {
		return
	}
	_ = top.Remove(folder + "/" + monitorFile)
	_ = top.Remove(folder) // fails while something else is in it
}
