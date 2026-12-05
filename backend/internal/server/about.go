package server

import (
	"net/http"
	"time"

	"github.com/swingstate/oarfish/backend/internal/auth"
	"github.com/swingstate/oarfish/backend/internal/version"
)

// GET /api/v1/about (specification 13.1, SET1): what this build is and what it
// trusts. Behind a session. Everything is read from memory.

// AboutSchemaVersion is the schema of the answer.
const AboutSchemaVersion = 1

// AboutConfig is what main knows and the version package does not.
type AboutConfig struct {
	Architecture string
	BoardProfile string
	// ReleaseKeys are the ids of the valid release keys of the key list the
	// service has verified (ADR 0013 R2).
	ReleaseKeys func() []string
}

// WithAbout enables GET /api/v1/about.
func WithAbout(a AboutConfig) Option { return func(c *config) { c.about = &a } }

type aboutView struct {
	SchemaVersion int    `json:"schema_version"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	// BuildDate is empty for a build without a link-time value.
	BuildDate    string `json:"build_date"`
	Architecture string `json:"architecture"`
	BoardProfile string `json:"board_profile"`
	// Plugins is empty: there is no plugin yet.
	Plugins     []string `json:"plugins"`
	ReleaseKeys []string `json:"release_keys"`
}

func handleAbout(cfg config) func(http.ResponseWriter, *http.Request, *auth.Session) {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Session) {
		if cfg.about == nil {
			writeError(w, r, http.StatusServiceUnavailable, apiError{
				Code:     "about_unavailable",
				Message:  "The information about this build is not available.",
				Recovery: "Restart Oarfish.",
			})
			return
		}
		v := aboutView{
			SchemaVersion: AboutSchemaVersion, Version: version.Version, Commit: version.Commit,
			Architecture: cfg.about.Architecture, BoardProfile: cfg.about.BoardProfile,
			Plugins: []string{}, ReleaseKeys: []string{},
		}
		if version.BuildTime != "" {
			v.BuildDate = version.BuildDate().Format(time.RFC3339)
		}
		if cfg.about.ReleaseKeys != nil {
			v.ReleaseKeys = append(v.ReleaseKeys, cfg.about.ReleaseKeys()...)
		}
		writeJSON(w, http.StatusOK, v)
	}
}
