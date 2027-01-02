package main

// The class backup (ADR 0022, B-4): the one place where the parts of a backup
// meet. The service sends the password and its own parts on the connected
// socket, the worker adds what only root can read and answers with the
// encrypted file. The password and the parts exist in memory only; there is no
// request member and no result file that holds them.

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/backup"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

const (
	classBackup    = "backup"
	opBackupCreate = "backup.create"

	// maxBackupInput bounds what the service sends.
	maxBackupInput = 64 << 10
	// backupMemLimit leaves room for the key derivation below MemoryMax=.
	backupMemLimit = 128 << 20
)

// The codes of the answer on the stream.
const (
	backupOK           = "success"
	backupBadRequest   = "bad_request"
	backupWeakPassword = "weak_password"
	backupFailed       = "backup_failed"
)

type backupInput struct {
	Password string `json:"password"`
	Release  string `json:"release"`
	// Account and Settings are the files of the service, as it holds them.
	Account  json.RawMessage `json:"account"`
	Settings json.RawMessage `json:"settings"`
	// Sections are the parts the person chose; absent means all. A part that
	// was not chosen is not read and not written.
	Sections []string `json:"sections"`
}

// readShareSecrets reads the broker's list of shares and their credential
// files. A list or a file that does not read is an error: a backup never
// leaves something out without saying so.
func readShareSecrets(dir string) ([]backup.Share, error) {
	data, err := os.ReadFile(filepath.Join(dir, "shares.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []backup.Share{}, nil
	}
	if err != nil {
		return nil, err
	}
	var list []struct {
		ID string `json:"id"`
		backup.Share
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	out := []backup.Share{}
	for _, e := range list {
		s := e.Share
		s.Password = ""
		if s.User != "" {
			if !shareIDForm.MatchString(e.ID) {
				return nil, errors.New("share id")
			}
			cred, err := os.ReadFile(filepath.Join(dir, "shares", e.ID+".cred"))
			if err != nil {
				return nil, err
			}
			_, after, ok := strings.Cut(string(cred), "\npassword=")
			if !ok {
				return nil, errors.New("credential file")
			}
			s.Password = strings.TrimSuffix(after, "\n")
		}
		out = append(out, s)
	}
	return out, nil
}

// readAppSettings reads what a person set per app from the records of root:
// the kept values of each app, the consent to automatic updates and the
// descriptions of the own containers. As with the shares, a record that does
// not read fails the backup.
func readAppSettings(dir string) (backup.Apps, error) {
	out := backup.Apps{Apps: []backup.App{}, Own: []owncontainer.Spec{}}
	h := packageHost{stateDir: dir}
	names := func(sub string) ([]string, error) {
		entries, err := os.ReadDir(filepath.Join(dir, appsDir, sub))
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		var list []string
		for _, e := range entries {
			if name, ok := strings.CutSuffix(e.Name(), ".json"); ok {
				list = append(list, name)
			}
		}
		return list, err
	}
	kept, err := names("settings")
	if err != nil {
		return out, err
	}
	auto, err := names("auto")
	if err != nil {
		return out, err
	}
	all := append(slices.Clone(kept), auto...)
	slices.Sort(all)
	for _, name := range slices.Compact(all) {
		// A template this release does not have has no app to set.
		if !settable(name) {
			continue
		}
		a := backup.App{Template: name, Auto: h.autoAllowed(name)}
		s, err := h.readSettings(name)
		if err != nil {
			return out, err
		}
		if s != nil {
			a.Port, a.Memory, a.LogMB, a.Env, a.Folders = s.Port, s.Memory, s.LogMB, s.Env, s.Folders
		}
		if s != nil || a.Auto {
			out.Apps = append(out.Apps, a)
		}
	}
	own, err := names("own")
	if err != nil {
		return out, err
	}
	slices.Sort(own)
	for _, name := range own {
		r, err := h.readOwn(name)
		if err != nil {
			return out, err
		}
		out.Own = append(out.Own, r.Spec)
	}
	return out, nil
}

// backupCreate reads the input to its end and writes one line with the code
// and, after success, the file of that size.
func backupCreate(dir string, stream io.ReadWriter, hardware string, now time.Time, cost backup.Params) {
	answer := func(code string, file []byte) {
		head, err := json.Marshal(struct {
			Code string `json:"code"`
			Size int    `json:"size"`
		}{code, len(file)})
		if err != nil {
			return
		}
		if _, err := stream.Write(append(head, '\n')); err == nil && len(file) > 0 {
			_, _ = stream.Write(file)
		}
	}
	raw, err := io.ReadAll(io.LimitReader(stream, maxBackupInput+1))
	defer clear(raw)
	var in backupInput
	if err != nil || len(raw) > maxBackupInput || json.Unmarshal(raw, &in) != nil || len(in.Account) == 0 || len(in.Settings) == 0 || !backup.ValidSelection(in.Sections) {
		answer(backupBadRequest, nil)
		return
	}
	chosen := in.Sections
	if chosen == nil {
		chosen = backup.AllSections
	}
	sections := map[string]backup.Section{}
	var sharesData, appsData []byte
	defer func() { clear(sharesData); clear(appsData) }()
	for _, name := range chosen {
		switch name {
		case backup.SectionAccount:
			sections[name] = backup.Section{Schema: 1, Data: in.Account}
		case backup.SectionSettings:
			sections[name] = backup.Section{Schema: 1, Data: in.Settings}
		case backup.SectionApps:
			apps, err := readAppSettings(dir)
			if err == nil {
				appsData, err = json.Marshal(apps)
			}
			if err != nil {
				answer(backupFailed, nil)
				return
			}
			sections[name] = backup.Section{Schema: 1, Data: appsData}
		case backup.SectionShares:
			shares, err := readShareSecrets(dir)
			if err == nil {
				sharesData, err = json.Marshal(shares)
			}
			if err != nil {
				answer(backupFailed, nil)
				return
			}
			sections[name] = backup.Section{Schema: 1, Data: sharesData}
		}
	}
	file, err := backup.Seal(backup.Document{
		Created: now.UTC(), Hardware: hardware, Release: in.Release, Sections: sections,
	}, in.Password, cost)
	switch {
	case errors.Is(err, backup.ErrWeakPassword):
		answer(backupWeakPassword, nil)
	case err != nil:
		answer(backupFailed, nil)
	default:
		answer(backupOK, file)
	}
}
