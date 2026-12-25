package auth

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// The profile holds what the administrator chose about their account. It is a
// file of its own, not a member of account.json: an older version of the
// service refuses an account file with a member it does not know, and a
// rollback must still start. A missing or unreadable profile is an empty one.
const (
	ProfileFileName = "profile.json"
	maxProfileLen   = 1 << 10
	// MaxDisplayName is the limit of the display name, in characters.
	MaxDisplayName = 64
)

// StartFolders are the places the file manager can open with; "" is its own
// choice, "own" the folder of the linked user of the hardware (ADR 0021).
var StartFolders = []string{"", "own", "home", "media", "mnt", "srv"}

// Profile is the content of profile.json.
type Profile struct {
	SchemaVersion int    `json:"schema_version"`
	DisplayName   string `json:"display_name"`
	StartFolder   string `json:"start_folder"`
	// AdminMinutes is how long the administration mode lasts from the password;
	// absent (0) is the default.
	AdminMinutes int `json:"admin_minutes,omitempty"`
}

// The choices of the administration mode (ADR 0014 A15). AdminMinutesSession is
// the whole sign-in: the longest life of a session, and the grant is closed
// when the session ends before that.
const (
	DefaultAdminMinutes = 15
	AdminMinutesSession = int(AbsoluteTimeout / time.Minute)
)

var AdminMinutesChoices = []int{5, 10, DefaultAdminMinutes, 30, 60, AdminMinutesSession}

// AdminLasts is the choice, or the default.
func (p Profile) AdminLasts() int {
	if p.AdminMinutes == 0 {
		return DefaultAdminMinutes
	}
	return p.AdminMinutes
}

// ErrInvalidProfile means a value outside the rules.
var ErrInvalidProfile = errors.New("invalid profile value")

func (p Profile) validate() error {
	if !utf8.ValidString(p.DisplayName) || utf8.RuneCountInString(p.DisplayName) > MaxDisplayName ||
		strings.IndexFunc(p.DisplayName, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return ErrInvalidProfile
	}
	if p.AdminMinutes != 0 && !slices.Contains(AdminMinutesChoices, p.AdminMinutes) {
		return ErrInvalidProfile
	}
	for _, f := range StartFolders {
		if p.StartFolder == f {
			return nil
		}
	}
	return ErrInvalidProfile
}

func (m *Manager) profilePath() string {
	return filepath.Join(m.stateDir, AuthDirName, ProfileFileName)
}

// Profile reads the stored profile.
func (m *Manager) Profile() Profile {
	empty := Profile{SchemaVersion: 1}
	f, err := os.Open(m.profilePath())
	if err != nil {
		return empty
	}
	defer f.Close()
	var p Profile
	if json.NewDecoder(io.LimitReader(f, maxProfileLen)).Decode(&p) != nil || p.SchemaVersion != 1 || p.validate() != nil {
		return empty
	}
	return p
}

// SetProfile stores the profile.
func (m *Manager) SetProfile(p Profile) error {
	p.SchemaVersion = 1
	p.DisplayName = strings.TrimSpace(p.DisplayName)
	if err := p.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	if err := securefile.WriteAtomic(m.profilePath(), append(data, '\n')); err != nil {
		return ErrUnavailable
	}
	return nil
}

// CreatedAt is when the account was made.
func (m *Manager) CreatedAt() (t string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.account == nil {
		return ""
	}
	return m.account.CreatedAt.UTC().Format("2006-01-02T15:04:05Z")
}
