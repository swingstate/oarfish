// Package settings is the settings store of the service (ADR 0012 N8, ADR 0014
// S9): /var/lib/oarfish/settings.json, schema versioned, strictly decoded,
// written atomically. In TR1c-1 it has one key, lan; the service only reads it
// (the commit-confirmed change is TR1c-2).
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// FileName is the settings file below the state directory.
const FileName = "settings.json"

// SchemaVersion is the version of the file.
const SchemaVersion = 1

// maxSize bounds what is read; a settings file is a few dozen bytes.
const maxSize = 4 << 10

// Settings are the values of the store.
type Settings struct {
	// LAN says whether the service listens on the addresses of the local
	// network. The zero value is off.
	LAN bool
}

type fileForm struct {
	SchemaVersion *int    `json:"schema_version"`
	LAN           *string `json:"lan"`
}

// Decode reads the file form. It refuses an unknown key, an unknown schema
// version, a missing key, any value other than "on" and "off", and trailing
// data. The result of a refused file is the zero Settings (LAN off).
func Decode(data []byte) (Settings, error) {
	if len(data) > maxSize {
		return Settings{}, errors.New("settings file too large")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f fileForm
	if err := dec.Decode(&f); err != nil {
		return Settings{}, fmt.Errorf("settings file: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Settings{}, errors.New("settings file: trailing data")
	}
	if f.SchemaVersion == nil || *f.SchemaVersion != SchemaVersion {
		return Settings{}, errors.New("settings file: unknown schema version")
	}
	if f.LAN == nil {
		return Settings{}, errors.New("settings file: key lan is missing")
	}
	switch *f.LAN {
	case "on":
		return Settings{LAN: true}, nil
	case "off":
		return Settings{}, nil
	}
	return Settings{}, errors.New(`settings file: lan must be "on" or "off"`)
}

// Encode is the file form of s.
func Encode(s Settings) []byte {
	lan := "off"
	if s.LAN {
		lan = "on"
	}
	return []byte(fmt.Sprintf("{\"schema_version\":%d,\"lan\":%q}\n", SchemaVersion, lan))
}

// Load reads the settings of a state directory. An absent file is the default
// (LAN off) and no error. An unreadable, refused or unsafe file is also LAN off,
// and the error says why, so that the caller can log it: a doubtful file never
// switches the network side on.
func Load(stateDir string) (Settings, error) {
	path := filepath.Join(stateDir, FileName)
	exists, err := securefile.CheckFile(path)
	if err != nil {
		return Settings{}, err
	}
	if !exists {
		return Settings{}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return Settings{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return Settings{}, err
	}
	return Decode(data)
}

// Save writes the settings atomically (0600 in the state directory).
func Save(stateDir string, s Settings) error {
	return securefile.WriteAtomic(filepath.Join(stateDir, FileName), Encode(s))
}
