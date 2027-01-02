package backup

import (
	"encoding/json"
	"slices"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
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
	Monitor      *Monitor        `json:"monitor,omitempty"`
}

// Apps is the content of the section apps: what a person set per app (ADR 0019
// A30). The apps themselves and their data are not part of a backup.
type Apps struct {
	Apps []App               `json:"apps"`
	Own  []owncontainer.Spec `json:"own"`
}

// App is what is kept of one app of the list. Memory 0 says that only the
// automatic updates are known; Port 0 leaves the port as it is.
type App struct {
	Template string            `json:"template"`
	Port     int               `json:"port,omitempty"`
	Memory   int               `json:"memory,omitempty"`
	LogMB    int               `json:"log_mb,omitempty"`
	Env      []appsettings.Var `json:"env,omitempty"`
	// Folders are existing folders of the hardware the file was made on.
	Folders []owncontainer.Folder `json:"folders,omitempty"`
	// Auto: a person allowed automatic updates.
	Auto bool `json:"auto,omitempty"`
}

// Monitor is what a person set for the plugin Monitoring. Its history is data,
// not a setting, and is not part of a backup.
type Monitor struct {
	Jobs    []MonitorJob `json:"jobs"`
	History bool         `json:"history,omitempty"`
	// Limits and Place: absent while they are the defaults.
	Limits *Limits `json:"limits,omitempty"`
	Drive  string  `json:"history_drive,omitempty"`
	Folder string  `json:"history_folder,omitempty"`
}

// Limits are the warning limits, in the form of metrics.Thresholds. This
// package does not import it: a root worker carries what is here.
type Limits struct {
	TempRelevant    float64 `json:"temp_relevant"`
	TempCritical    float64 `json:"temp_critical"`
	StorageRelevant float64 `json:"storage_relevant"`
	StorageCritical float64 `json:"storage_critical"`
}

// MonitorJob is one check with its switch and interval.
type MonitorJob struct {
	ID       string `json:"id"`
	On       bool   `json:"on"`
	EveryMin int    `json:"every_min"`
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
var AllSections = []string{SectionAccount, SectionSettings, SectionShares, SectionApps}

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
