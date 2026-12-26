package backup

import (
	"encoding/json"
	"slices"
)

// The content of the three sections (ADR 0022, B-2), each at schema 1. The
// files of the service are carried as it holds them and are read on restore
// with the checks of their owners.

// Account is the content of the section account.
type Account struct {
	Account json.RawMessage `json:"account"`
	Profile Profile         `json:"profile"`
}

// Profile is what the person chose about their account.
type Profile struct {
	DisplayName string `json:"display_name"`
	StartFolder string `json:"start_folder"`
}

// Settings is the content of the section settings.
type Settings struct {
	Settings     json.RawMessage `json:"settings"`
	TrashPercent int             `json:"trash_percent"`
	AppLogMB     int             `json:"app_log_mb"`
	AppMinFreeGB int             `json:"app_min_free_gb"`
}

// Share is one network share of the section shares.
type Share struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Host     string `json:"host"`
	Share    string `json:"share"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
}

// AllSections are the sections a backup can hold, in their order.
var AllSections = []string{SectionAccount, SectionSettings, SectionShares}

// ValidSelection says whether names is a choice of sections: at least one,
// each known and each once. No names stand for all of them.
func ValidSelection(names []string) bool {
	if names == nil {
		return true
	}
	if len(names) == 0 {
		return false
	}
	for i, n := range names {
		if !slices.Contains(AllSections, n) || slices.Contains(names[:i], n) {
			return false
		}
	}
	return true
}
