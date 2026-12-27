package updater

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/relverify"
)

func version(t *testing.T, s string) relverify.Version {
	t.Helper()
	v, err := relverify.ParseVersion(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestLatestPerChannel(t *testing.T) {
	cands := candidates([]releaseWire{
		{TagName: "v0.1.0"},
		{TagName: "v0.1.0-beta.1"},
		{TagName: "v0.1.0-beta.2"},
		{TagName: "dev-0.1.0-beta.2"},       // no development build
		{TagName: "v0.2.0-beta.1.dev.1"},    // a development build without its tag
		{TagName: "dev-0.2.0-beta.1.dev.2"}, // a development build
		{TagName: "dev-9.0.0-dev.1", Draft: true},
	})
	for _, c := range []struct{ channel, installed, want string }{
		{ChannelStable, "0.1.0-beta.1", "0.1.0"},
		{ChannelPreview, "0.1.0-beta.1", "0.1.0"},
		{ChannelDev, "0.1.0-beta.1", "0.2.0-beta.1.dev.2"},
		{ChannelPreview, "0.1.0", ""},
		// Back from dev: nothing older is offered.
		{ChannelPreview, "0.2.0-beta.1.dev.2", ""},
	} {
		best, found := latest(c.channel, version(t, c.installed), cands)
		got := ""
		if found {
			got = best.String()
		}
		if got != c.want {
			t.Errorf("%s from %s: %q, want %q", c.channel, c.installed, got, c.want)
		}
	}
}

func TestDevVersionsSortBetweenBetas(t *testing.T) {
	order := []string{"0.1.0-beta.1", "0.1.0-beta.1.dev.1", "0.1.0-beta.1.dev.2", "0.1.0-beta.2"}
	for i := 1; i < len(order); i++ {
		if relverify.Compare(version(t, order[i-1]), version(t, order[i])) >= 0 {
			t.Errorf("%s is not below %s", order[i-1], order[i])
		}
	}
	if releaseTag(order[1]) != "dev-"+order[1] || releaseTag(order[0]) != "v"+order[0] {
		t.Error("wrong tag")
	}
}

func TestChannelChoice(t *testing.T) {
	dir := t.TempDir()
	for installed, want := range map[string]string{"0.1.0": ChannelStable, "0.1.0-beta.1": ChannelPreview, "0.1.0-beta.1.dev.1": ChannelDev} {
		if got := loadChannel(dir, installed); got != want {
			t.Errorf("default of %s: %s", installed, got)
		}
	}
	u := New(Config{Version: "0.1.0-beta.1", StateDir: dir})
	defer u.Close()
	if e := u.SetChannel("nightly", "admin"); e == nil || e.Code != CodeBadRequest {
		t.Errorf("unknown channel: %v", e)
	}
	if e := u.SetChannel(ChannelDev, "admin"); e != nil {
		t.Fatal(e)
	}
	if got := loadChannel(dir, "0.1.0-beta.1"); got != ChannelDev {
		t.Errorf("stored: %s", got)
	}
	if err := os.WriteFile(filepath.Join(dir, channelFile), []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadChannel(dir, "0.1.0-beta.1"); got != ChannelPreview {
		t.Errorf("a broken file: %s", got)
	}
}
