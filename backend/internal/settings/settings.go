// Package settings is the settings store of the service (ADR 0012 N8, ADR 0014
// S9): /var/lib/oarfish/settings.json, schema versioned, strictly decoded,
// written atomically. It holds lan, since TR1c-3 the record of a commit-confirmed
// change that is not confirmed yet (pending) and the notice of a change that was
// taken back (notice), and since SET1 the switch of the update notice
// (update_notice).
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// FileName is the settings file below the state directory.
const FileName = "settings.json"

// SchemaVersion is the version the service writes. Version 1 (TR1c-1, lan
// only; it cannot carry pending or notice) and version 2 (TR1c-3) are still
// read; neither can carry update_notice.
//
// A new schema version is written only on a change, never because the service
// started: an older file stays as it is until a value in it changes (D-C118).
// Taking a pending change back at start is such a change. An older release
// cannot read a newer schema and then starts with LAN access off.
const SchemaVersion = 3

// maxSize bounds what is read; a settings file is a few dozen bytes.
const maxSize = 4 << 10

// Settings are the values of the store.
type Settings struct {
	// LAN says whether the service listens on the addresses of the local
	// network. The zero value is off.
	LAN bool
	// Pending is a change that was applied and not confirmed (ADR 0012 N8). At
	// every start it is rolled back before a listener opens.
	Pending *Pending
	// Notice is a change that was taken back; it is shown at the next sign-in.
	Notice *Notice
	// UpdateNoticeOff says that the person switched the update notice off
	// (ADR 0010 A11.1, D-C68). The zero value is on.
	UpdateNoticeOff bool
}

// The kinds of a change.
const (
	KindLANOn       = "lan_on"
	KindLANOff      = "lan_off"
	KindCertificate = "certificate"
)

// Pending is the record written before a commit-confirmed change is applied.
type Pending struct {
	Kind string
	// PreviousLAN is the value of lan before the change.
	PreviousLAN bool
}

// Notice says that a change of Kind was taken back at At.
type Notice struct {
	Kind string
	At   time.Time
}

type pendingForm struct {
	Kind     *string `json:"kind"`
	Previous *string `json:"previous"`
}

type noticeForm struct {
	Kind *string `json:"kind"`
	At   *string `json:"at"`
}

type fileForm struct {
	SchemaVersion *int         `json:"schema_version"`
	LAN           *string      `json:"lan"`
	Pending       *pendingForm `json:"pending"`
	Notice        *noticeForm  `json:"notice"`
	UpdateNotice  *string      `json:"update_notice"`
}

func validKind(k string) bool {
	return k == KindLANOn || k == KindLANOff || k == KindCertificate
}

func onOff(v string) (bool, bool) {
	switch v {
	case "on":
		return true, true
	case "off":
		return false, true
	}
	return false, false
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
	if f.SchemaVersion == nil || *f.SchemaVersion < 1 || *f.SchemaVersion > SchemaVersion {
		return Settings{}, errors.New("settings file: unknown schema version")
	}
	if f.LAN == nil {
		return Settings{}, errors.New("settings file: key lan is missing")
	}
	on, ok := onOff(*f.LAN)
	if !ok {
		return Settings{}, errors.New(`settings file: lan must be "on" or "off"`)
	}
	s := Settings{LAN: on}
	if f.Pending != nil || f.Notice != nil {
		if *f.SchemaVersion == 1 {
			return Settings{}, errors.New("settings file: schema 1 has no pending or notice")
		}
	}
	// update_notice belongs to schema 3 and is always there.
	if *f.SchemaVersion < 3 {
		if f.UpdateNotice != nil {
			return Settings{}, errors.New("settings file: update_notice needs schema 3")
		}
	} else {
		if f.UpdateNotice == nil {
			return Settings{}, errors.New("settings file: key update_notice is missing")
		}
		notice, ok := onOff(*f.UpdateNotice)
		if !ok {
			return Settings{}, errors.New(`settings file: update_notice must be "on" or "off"`)
		}
		s.UpdateNoticeOff = !notice
	}
	if p := f.Pending; p != nil {
		if p.Kind == nil || !validKind(*p.Kind) || p.Previous == nil {
			return Settings{}, errors.New("settings file: pending is not valid")
		}
		prev, ok := onOff(*p.Previous)
		if !ok {
			return Settings{}, errors.New("settings file: pending is not valid")
		}
		// The kind and the two values must agree: a record that says lan_on
		// while lan was already on is not one this code wrote.
		if (*p.Kind == KindLANOn && !(on && !prev)) || (*p.Kind == KindLANOff && !(!on && prev)) ||
			(*p.Kind == KindCertificate && on != prev) {
			return Settings{}, errors.New("settings file: pending does not match lan")
		}
		s.Pending = &Pending{Kind: *p.Kind, PreviousLAN: prev}
	}
	if n := f.Notice; n != nil {
		if n.Kind == nil || !validKind(*n.Kind) || n.At == nil {
			return Settings{}, errors.New("settings file: notice is not valid")
		}
		at, err := time.Parse(time.RFC3339, *n.At)
		if err != nil || len(*n.At) > 40 {
			return Settings{}, errors.New("settings file: notice is not valid")
		}
		s.Notice = &Notice{Kind: *n.Kind, At: at.UTC()}
	}
	return s, nil
}

// Encode is the file form of s.
func Encode(s Settings) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "{\"schema_version\":%d,\"lan\":%q", SchemaVersion, state(s.LAN))
	if p := s.Pending; p != nil {
		fmt.Fprintf(&b, ",\"pending\":{\"kind\":%q,\"previous\":%q}", p.Kind, state(p.PreviousLAN))
	}
	if n := s.Notice; n != nil {
		fmt.Fprintf(&b, ",\"notice\":{\"kind\":%q,\"at\":%q}", n.Kind, n.At.UTC().Format(time.RFC3339))
	}
	fmt.Fprintf(&b, ",\"update_notice\":%q", state(!s.UpdateNoticeOff))
	b.WriteString("}\n")
	return []byte(b.String())
}

func state(on bool) string {
	if on {
		return "on"
	}
	return "off"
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
