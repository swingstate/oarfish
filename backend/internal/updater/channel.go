package updater

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/swingstate/oarfish/backend/internal/audit"
	"github.com/swingstate/oarfish/backend/internal/relverify"
)

// The update channels (D-C175). The person chooses which releases are offered:
//
//	stable   releases without a prerelease part
//	preview  those and the betas (the rule of every release before D-C175)
//	dev      all of them, development builds included
//
// A development build has the identifier "dev" in its prerelease part
// (0.1.0-beta.1.dev.1) and is published under the tag "dev-<version>", not
// "v<version>". A release from before D-C175 reads only "v" tags, so it never
// offers one.
const (
	ChannelStable  = "stable"
	ChannelPreview = "preview"
	ChannelDev     = "dev"
)

// channelFile holds the choice below the state directory. It is a file of its
// own: a release from before D-C175 ignores it, while it would refuse the
// settings file with an unknown key.
const channelFile = "update-channel"

func isDev(v relverify.Version) bool {
	_, pre, ok := strings.Cut(v.String(), "-")
	return ok && slices.Contains(strings.Split(pre, "."), "dev")
}

// releaseTag is the tag of a release of a version.
func releaseTag(version string) string {
	if v, err := relverify.ParseVersion(version); err == nil && isDev(v) {
		return "dev-" + version
	}
	return "v" + version
}

func inChannel(channel string, v relverify.Version) bool {
	switch channel {
	case ChannelDev:
		return true
	case ChannelPreview:
		return !isDev(v)
	}
	return !v.Prerelease()
}

// latest returns the highest release of the channel that is newer than the
// installed one. A change of channel never goes back to an older version.
func latest(channel string, installed relverify.Version, cands []candidate) (best relverify.Version, found bool) {
	for _, c := range cands {
		if !inChannel(channel, c.ver) || relverify.Compare(c.ver, installed) <= 0 {
			continue
		}
		if !found || relverify.Compare(c.ver, best) > 0 {
			best, found = c.ver, true
		}
	}
	return best, found
}

// defaultChannel is the channel while nobody chose one: the one the installed
// version comes from.
func defaultChannel(installed string) string {
	v, err := relverify.ParseVersion(installed)
	switch {
	case err != nil || !v.Prerelease():
		return ChannelStable
	case isDev(v):
		return ChannelDev
	}
	return ChannelPreview
}

func validChannel(c string) bool {
	return c == ChannelStable || c == ChannelPreview || c == ChannelDev
}

// loadChannel reads the choice. A missing or unreadable file, or another
// content, is no choice.
func loadChannel(stateDir, installed string) string {
	if stateDir != "" {
		if b, err := os.ReadFile(filepath.Join(stateDir, channelFile)); err == nil {
			if c := strings.TrimSpace(string(b)); validChannel(c) {
				return c
			}
		}
	}
	return defaultChannel(installed)
}

func saveChannel(stateDir, channel string) error {
	tmp := filepath.Join(stateDir, channelFile+".tmp")
	if err := os.WriteFile(tmp, []byte(channel+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(stateDir, channelFile))
}

// SetChannel stores the choice. The result of the last check belongs to the
// old channel and is dropped, and the next check may run at once; a wait that
// GitHub asked for stays. It is refused while a job runs.
func (u *Updater) SetChannel(channel, username string) *Error {
	if !validChannel(channel) {
		return fail(CodeBadRequest)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.jobRunningLocked() {
		return fail(CodeBusy)
	}
	if channel == u.channel {
		return nil
	}
	entry := audit.Event{User: username, Action: audit.SettingChanged, Target: audit.TargetSettingsUpdateChannel, Result: audit.Success}
	if u.cfg.StateDir == "" || saveChannel(u.cfg.StateDir, channel) != nil {
		entry.Result = audit.Failed
		u.record(entry)
		return fail(CodeUnavailable)
	}
	u.channel = channel
	u.res, u.lastErr, u.attempted = nil, nil, false
	u.record(entry)
	return nil
}
