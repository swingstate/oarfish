package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/appsettings"
	"github.com/swingstate/oarfish/backend/internal/owncontainer"
)

type settingsRig struct {
	h     packageHost
	calls []string
	vars  []string // what the environment file held at each start
	id    string
}

// newSettingsRig has uptime-kuma on port 8081; up says on which ports the page
// answers.
func newSettingsRig(t *testing.T, state string, up ...int) *settingsRig {
	t.Helper()
	r := &settingsRig{id: strings.Repeat("a", 64)}
	image := "docker.io/louislam/uptime-kuma@sha256:" + strings.Repeat("1", 64)
	ps := `[{"Id":"` + r.id + `","Names":["oarfish-uptime-kuma"],"Image":"` + image + `","State":"` + state + `","Labels":{"oarfish.template":"uptime-kuma"},"Ports":[{"host_port":8081,"container_port":3001}]}]`
	root := t.TempDir()
	write := func(name, text string) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("/proc/net/tcp", "header\n  0: 00000000:1F98 00000000:0000 0A\n") // 8088
	write("/proc/net/tcp6", "header\n")
	uid := os.Getuid()
	// The environment file belongs to the engine's user: here the test's own.
	write("/etc/passwd", engineUser+":x:"+strconv.Itoa(uid)+":"+strconv.Itoa(os.Getgid())+"::/home/x:/bin/false\n")
	if err := os.MkdirAll(filepath.Join(root, passFolder(uid)), 0o700); err != nil {
		t.Fatal(err)
	}
	r.h = packageHost{root: root, stateDir: t.TempDir(), pause: 1,
		answersHTTP: func(_ context.Context, port int, _ string) bool { return slices.Contains(up, port) },
		run: func(_ context.Context, _ string, args []string) ([]byte, int, error) {
			r.calls = append(r.calls, strings.Join(args, " "))
			switch {
			case args[0] == "ps":
				return []byte(ps), 0, nil
			case args[0] == "inspect" && args[len(args)-2] == "{{.HostConfig.LogConfig.Size}}":
				return []byte("10MB\n"), 0, nil
			case args[0] == "inspect":
				return []byte("/srv/oarfish-apps/uptime-kuma/data\n"), 0, nil
			case args[0] == "run":
				if i := slices.Index(args, "--env-file"); i >= 0 {
					b, _ := os.ReadFile(filepath.Join(root, args[i+1]))
					r.vars = append(r.vars, string(b))
				}
			}
			return nil, 0, nil
		}}
	tpl := containerTemplates["uptime-kuma"]
	saved := tpl
	tpl.health.Seconds = 0
	containerTemplates["uptime-kuma"] = tpl
	t.Cleanup(func() { containerTemplates["uptime-kuma"] = saved })
	return r
}

var roomy = deployHost{memoryLimit: true, memoryMB: 4000}

func (r *settingsRig) set(s appsettings.Settings) string {
	return r.h.setSettings(context.Background(), r.id, s, roomy)
}

func (r *settingsRig) lastRun() string {
	for _, c := range slices.Backward(r.calls) {
		if strings.HasPrefix(c, "run ") {
			return c
		}
	}
	return ""
}

func TestSettingsChange(t *testing.T) {
	r := newSettingsRig(t, "running", 8085)
	want := appsettings.Settings{Port: 8085, Memory: 2, LogMB: 50, Env: []appsettings.Var{{Name: "TZ", Value: "Europe/Berlin"}, {Name: "API_KEY", Value: "not-hex-value"}}}
	if got := r.set(want); got != refusalNone {
		t.Fatalf("%q %v", got, r.calls)
	}
	memory := "--memory " + strconv.Itoa(containerTemplates["uptime-kuma"].memoryMB*2) + "m"
	for _, part := range []string{"--publish 8085:3001", memory, "max-size=50mb", "--env-file ", "/srv/oarfish-apps/uptime-kuma/data:/app/data"} {
		if !strings.Contains(r.lastRun(), part) {
			t.Errorf("no %q in %s", part, r.lastRun())
		}
	}
	if strings.Contains(r.lastRun(), "not-hex-value") || len(r.vars) != 1 || r.vars[0] != "TZ=Europe/Berlin\nAPI_KEY=not-hex-value\n" {
		t.Errorf("variables: %s %q", r.lastRun(), r.vars)
	}
	view, refusal := r.h.appSettingsView(context.Background(), r.id, roomy)
	if refusal != refusalNone || !view.Valid() || view.Memory != 2 || view.LogMB != 50 ||
		!slices.Equal(view.Env, []appsettings.ViewVar{{Name: "TZ", Value: "Europe/Berlin"}, {Name: "API_KEY", Secret: true}}) {
		t.Errorf("view %+v %q", view, refusal)
	}
	// A value that was not shown stays.
	r.vars = nil
	want.Port, want.LogMB, want.Env = 8081, 5, []appsettings.Var{{Name: "API_KEY", Keep: true}}
	r.h.answersHTTP = func(context.Context, int, string) bool { return true }
	if got := r.set(want); got != refusalNone || len(r.vars) != 1 || r.vars[0] != "API_KEY=not-hex-value\n" {
		t.Errorf("kept: %q %q", got, r.vars)
	}
}

// Where the app does not answer, the old values come back.
func TestSettingsGoBack(t *testing.T) {
	r := newSettingsRig(t, "running", 8081)
	if got := r.set(appsettings.Settings{Port: 8085, Memory: 1, LogMB: 10, Env: []appsettings.Var{{Name: "A", Value: "1"}}}); got != refusalRolledBack {
		t.Fatalf("%q %v", got, r.calls)
	}
	if !strings.Contains(r.lastRun(), "--publish 8081:3001") || !strings.Contains(r.lastRun(), "max-size=10mb") || strings.Contains(r.lastRun(), "--env-file") {
		t.Errorf("way back: %s", r.lastRun())
	}
	s, err := r.h.readSettings("uptime-kuma")
	if err != nil || s == nil || len(s.Env) != 0 || s.LogMB != 10 {
		t.Errorf("settings %+v %v", s, err)
	}
	if _, err := os.Stat(filepath.Join(r.h.stateDir, changeName("uptime-kuma"))); !os.IsNotExist(err) {
		t.Errorf("the record stayed: %v", err)
	}
}

func TestSettingsRecover(t *testing.T) {
	r := newSettingsRig(t, "running", 8081)
	image := "docker.io/louislam/uptime-kuma@sha256:" + strings.Repeat("1", 64)
	c := settingsChange{Step: stepRunning, Image: image, Folder: "/srv/oarfish-apps/uptime-kuma", OldPort: 8081, NewPort: 8085, Old: keptSettings{Memory: 1, LogMB: 5}}
	if err := r.h.keep(changeName("uptime-kuma"), c, maxSettingsFile); err != nil {
		t.Fatal(err)
	}
	if err := r.h.keepSettings("uptime-kuma", keptSettings{Memory: 4, LogMB: 50}); err != nil {
		t.Fatal(err)
	}
	r.h.recoverSettings(context.Background())
	if !strings.Contains(r.lastRun(), "--publish 8081:3001") || !strings.Contains(r.lastRun(), "max-size=5mb") {
		t.Errorf("%v", r.calls)
	}
}

// A stopped app stays stopped, and an update keeps the values.
func TestSettingsOfAStoppedApp(t *testing.T) {
	r := newSettingsRig(t, "exited", 8085)
	if got := r.set(appsettings.Settings{Port: 8085, Memory: 1, LogMB: 10}); got != refusalNone {
		t.Fatalf("%q %v", got, r.calls)
	}
	if !ran(r.calls, "stop oarfish-uptime-kuma") || r.calls[len(r.calls)-1] != "update --restart no oarfish-uptime-kuma" {
		t.Errorf("%v", r.calls)
	}
}

func TestSettingsRefusals(t *testing.T) {
	same := appsettings.Settings{Port: 8081, Memory: 1, LogMB: 10}
	for name, c := range map[string]struct {
		s    func(appsettings.Settings) appsettings.Settings
		want string
	}{
		"nothing changed": {func(s appsettings.Settings) appsettings.Settings { return s }, refusalExists},
		"port taken":      {func(s appsettings.Settings) appsettings.Settings { s.Port = 8088; return s }, refusalPortInUse},
		"port outside":    {func(s appsettings.Settings) appsettings.Settings { s.Port = 80; return s }, refusalEngineFailed},
		"keep unknown": {func(s appsettings.Settings) appsettings.Settings {
			s.Env = []appsettings.Var{{Name: "A", Keep: true}}
			return s
		}, refusalEngineFailed},
		"two lines": {func(s appsettings.Settings) appsettings.Settings {
			s.Env = []appsettings.Var{{Name: "A", Value: "1\nB=2"}}
			return s
		}, refusalEngineFailed},
	} {
		r := newSettingsRig(t, "running", 8081)
		if got := r.set(c.s(same)); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		if ran(r.calls, "rm --force") {
			t.Errorf("%s: the app was removed", name)
		}
	}
}

// withDrive gives the rig a drive with a folder of films.
func (r *settingsRig) withDrive(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(r.h.root, "/mnt/daten/Filme"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.drive(t, "30 1 8:1 / /mnt/daten rw - ext4 /dev/sda1 rw\n")
}

func (r *settingsRig) drive(t *testing.T, table string) {
	t.Helper()
	p := filepath.Join(r.h.root, "/proc/self/mountinfo")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
}

func films(inside string, write bool) *[]owncontainer.Folder {
	return &[]owncontainer.Folder{{Inside: inside, Drive: "daten", Path: "Filme", Write: write}}
}

// A folder of the person is read only unless asked for, stays with a change
// that does not name it, and goes with an empty list.
func TestSettingsFolders(t *testing.T) {
	r := newSettingsRig(t, "running", 8081)
	r.withDrive(t)
	want := appsettings.Settings{Port: 8081, Memory: 1, LogMB: 10, Folders: films("/films", false)}
	if got := r.set(want); got != refusalNone || !strings.Contains(r.lastRun(), "--volume /srv/oarfish-apps/uptime-kuma/data:/app/data --volume /mnt/daten/Filme:/films:ro ") {
		t.Fatalf("%q %s", got, r.lastRun())
	}
	if got := r.set(want); got != refusalExists {
		t.Errorf("the same again: %q", got)
	}
	want.Folders, want.Memory = nil, 2
	if got := r.set(want); got != refusalNone || !strings.Contains(r.lastRun(), ":/films:ro ") {
		t.Errorf("not named: %q %s", got, r.lastRun())
	}
	view, refusal := r.h.appSettingsView(context.Background(), r.id, roomy)
	if refusal != refusalNone || !view.Valid() || !slices.Equal(view.Folders, *films("/films", false)) {
		t.Errorf("view %+v %q", view, refusal)
	}
	want.Folders = films("/films", true)
	if got := r.set(want); got != refusalNone || !strings.Contains(r.lastRun(), "/mnt/daten/Filme:/films ") {
		t.Errorf("write: %q %s", got, r.lastRun())
	}
	want.Folders = &[]owncontainer.Folder{}
	if got := r.set(want); got != refusalNone || strings.Contains(r.lastRun(), "/films") {
		t.Errorf("taken out: %q %s", got, r.lastRun())
	}
}

// What cannot work is refused while the old container still runs.
func TestSettingsFolderRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		folders *[]owncontainer.Folder
		want    string
	}{
		"folder of the app":  {films("/app/data", false), refusalFolderLocked},
		"above it":           {films("/app", false), refusalFolderLocked},
		"below it":           {films("/app/data/films", false), refusalNone},
		"beside it":          {films("/app/data2", false), refusalNone},
		"no such folder":     {&[]owncontainer.Folder{{Inside: "/films", Drive: "daten", Path: "Weg"}}, refusalGivenGone},
		"no such drive":      {&[]owncontainer.Folder{{Inside: "/films", Drive: "usb", Path: "Filme"}}, refusalGivenGone},
		"data of the apps":   {&[]owncontainer.Folder{{Inside: "/films", Drive: "daten", Path: "oarfish-apps/x"}}, refusalEngineFailed},
		"own folder":         {&[]owncontainer.Folder{{Inside: "/films"}}, refusalEngineFailed},
		"out of the drive":   {&[]owncontainer.Folder{{Inside: "/films", Drive: "daten", Path: "../etc"}}, refusalEngineFailed},
		"system of the host": {films("/proc/x", false), refusalEngineFailed},
	} {
		r := newSettingsRig(t, "running", 8081)
		r.withDrive(t)
		got := r.set(appsettings.Settings{Port: 8081, Memory: 1, LogMB: 10, Folders: c.folders})
		if got != c.want || got != refusalNone && ran(r.calls, "rm --force") {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// An app whose drive is gone is not updated: neither version would start.
func TestUpdateNeedsTheFolders(t *testing.T) {
	r := newSettingsRig(t, "running", 8081)
	r.withDrive(t)
	if err := r.h.keepSettings("uptime-kuma", keptSettings{Memory: 1, LogMB: 5, Folders: *films("/films", false)}); err != nil {
		t.Fatal(err)
	}
	r.drive(t, "")
	on := roomy
	on.freeBytes = 5 << 30
	if got := r.h.updateContainer(context.Background(), r.id, on); got != refusalGivenGone || ran(r.calls, "stop ") || ran(r.calls, "pull") {
		t.Errorf("%q %v", got, r.calls)
	}
}
