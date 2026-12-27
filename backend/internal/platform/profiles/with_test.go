package profiles

import "testing"

func TestWith(t *testing.T) {
	reg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	const pi5 = "raspberrypi,5-model-b"
	builtin := reg.Match([]string{pi5}, "").Profile
	changed := func(version string) *Profile {
		p := *builtin
		p.Version = version
		return &p
	}
	for version, want := range map[string]string{"9.0.0": "9.0.0", "1.0.0": builtin.Version, builtin.Version: builtin.Version} {
		if got := reg.With([]*Profile{changed(version)}).Match([]string{pi5}, "").Profile.Version; got != want {
			t.Errorf("list %s: got %s, want %s", version, got, want)
		}
	}
	// A new board, and one without its SoC profile.
	added := changed("1.0.0")
	added.ProfileID, added.CompatiblePatterns = "new-board", []string{"vendor,new-board"}
	orphan := *added
	orphan.ProfileID, orphan.SoCFamily, orphan.CompatiblePatterns = "orphan", "NOSUCH", []string{"vendor,orphan"}
	with := reg.With([]*Profile{added, &orphan})
	if m := with.Match([]string{"vendor,new-board"}, ""); m.Profile.ProfileID != "new-board" {
		t.Errorf("new board: %s", m.Profile.ProfileID)
	}
	if m := with.Match([]string{"vendor,orphan"}, ""); m.IsBoard() {
		t.Error("a board without a SoC profile is in use")
	}
	if reg.Match([]string{"vendor,new-board"}, "").IsBoard() {
		t.Error("the built-in registry was changed")
	}
}
