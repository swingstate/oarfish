package server

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/brokerclient"
	"github.com/swingstate/oarfish/backend/internal/securefile"
)

// AppPlace keeps where the data of new apps goes (ADR 0019 A10): "" is the
// system card, a name is a volume of the storage. It is chosen once while the
// engine is set up, and can be changed; an app keeps the folder it was made in.
type AppPlace interface {
	AppPlace() (place string, chosen bool)
	SetAppPlace(place string) error
}

// WithAppPlace enables the choice; without it no app can be added.
func WithAppPlace(p AppPlace) Option { return func(c *config) { c.appPlace = p } }

// The file holds one line: "system" or "volume <name>".
const appPlaceFile = "apps-place"

type fileAppPlace struct{ dir string }

// NewAppPlace keeps the choice in the service's state directory.
func NewAppPlace(stateDir string) AppPlace { return fileAppPlace{stateDir} }

func (f fileAppPlace) AppPlace() (string, bool) {
	r, err := os.Open(filepath.Join(f.dir, appPlaceFile))
	if err != nil {
		return "", false
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, 64))
	if err != nil {
		return "", false
	}
	line := strings.TrimSuffix(string(data), "\n")
	if line == "system" {
		return "", true
	}
	name, ok := strings.CutPrefix(line, "volume ")
	if !ok || !brokerclient.ValidPlace(name) {
		return "", false
	}
	return name, true
}

func (f fileAppPlace) SetAppPlace(place string) error {
	line := "system"
	if place != "" {
		if !brokerclient.ValidPlace(place) {
			return errors.Join(fs.ErrInvalid, errors.New("not a volume name"))
		}
		line = "volume " + place
	}
	return securefile.WriteAtomic(filepath.Join(f.dir, appPlaceFile), []byte(line+"\n"))
}
