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
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/backup"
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
}

// backupShare is a network share with its password, as the file holds it.
type backupShare struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Host     string `json:"host"`
	Share    string `json:"share"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
}

// readShareSecrets reads the broker's list of shares and their credential
// files. A list or a file that does not read is an error: a backup never
// leaves something out without saying so.
func readShareSecrets(dir string) ([]backupShare, error) {
	data, err := os.ReadFile(filepath.Join(dir, "shares.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []backupShare{}, nil
	}
	if err != nil {
		return nil, err
	}
	var list []struct {
		ID string `json:"id"`
		backupShare
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	out := []backupShare{}
	for _, e := range list {
		s := e.backupShare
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
	if err != nil || len(raw) > maxBackupInput || json.Unmarshal(raw, &in) != nil || len(in.Account) == 0 || len(in.Settings) == 0 {
		answer(backupBadRequest, nil)
		return
	}
	shares, err := readShareSecrets(dir)
	if err != nil {
		answer(backupFailed, nil)
		return
	}
	sharesData, err := json.Marshal(shares)
	if err != nil {
		answer(backupFailed, nil)
		return
	}
	defer clear(sharesData)
	var settingsSchema struct {
		SchemaVersion int `json:"schema_version"`
	}
	if json.Unmarshal(in.Settings, &settingsSchema) != nil {
		answer(backupBadRequest, nil)
		return
	}
	file, err := backup.Seal(backup.Document{
		Created: now.UTC(), Hardware: hardware, Release: in.Release,
		Sections: map[string]backup.Section{
			backup.SectionAccount:  {Schema: 1, Data: in.Account},
			backup.SectionSettings: {Schema: settingsSchema.SchemaVersion, Data: in.Settings},
			backup.SectionShares:   {Schema: 1, Data: sharesData},
		},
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
