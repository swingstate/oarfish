package owncontainer

import (
	"os/exec"
	"strings"
	"testing"
)

func TestReference(t *testing.T) {
	digest := "@sha256:" + strings.Repeat("a", 64)
	for typed, want := range map[string]string{
		"nginx":                       "docker.io/library/nginx:latest",
		"nginx:1.27":                  "docker.io/library/nginx:1.27",
		"linuxserver/plex":            "docker.io/linuxserver/plex:latest",
		"docker.io/nginx":             "docker.io/library/nginx:latest",
		"index.docker.io/a/b":         "docker.io/a/b:latest",
		"ghcr.io/a/b/c:v1":            "ghcr.io/a/b/c:v1",
		"registry.example.org:5000/a": "registry.example.org:5000/a:latest",
		"ghcr.io/a/b:v1" + digest:     "ghcr.io/a/b" + digest,
		"":                            "", "Nginx": "", "-v": "", "--privileged": "", "a b": "", "a/../b": "", "a//b": "", "a:": "",
		"localhost/a": "", "localhost:5000/a": "", "127.0.0.1/a": "", "192.168.1.2:5000/a": "", "http://a.example/b": "",
		"a@sha256:12": "", "a\nb": "", "docker-archive:/etc/passwd": "", "oci:/srv/x": "",
	} {
		got, ok := Reference(typed)
		if ok != (want != "") || ok && got != want {
			t.Errorf("%q: %q %v", typed, got, ok)
		}
		if ok {
			if again, ok := Reference(got); !ok || again != got {
				t.Errorf("%q is not stable: %q", got, again)
			}
		}
	}
}

func good() *Spec {
	return &Spec{Name: "web", Image: "docker.io/library/nginx:latest", MemoryMB: 128, LogMB: 5, MinFreeGB: 2,
		Ports:   []Port{{8090, 80, "tcp"}, {8090, 80, "udp"}},
		Folders: []Folder{{Inside: "/data"}, {Inside: "/music", Drive: "daten", Path: "Meine Musik/Alben", Write: true}},
		Env:     []Var{{Name: "TZ", Value: "Europe/Berlin"}, {Name: "P", Value: `"quo'ted" $x`}}, Args: []string{"--flag", "a b"}}
}

func TestValid(t *testing.T) {
	if !good().Valid() {
		t.Fatal("the good one")
	}
	for name, change := range map[string]func(*Spec){
		"name":             func(s *Spec) { s.Name = "a/b" },
		"name ends":        func(s *Spec) { s.Name = "a-" },
		"short image":      func(s *Spec) { s.Image = "nginx" },
		"port below 1024":  func(s *Spec) { s.Ports[0].Host = 80 },
		"port of Oarfish":  func(s *Spec) { s.Ports[0].Host = 8484 },
		"port twice":       func(s *Spec) { s.Ports[1].Proto = "tcp" },
		"protocol":         func(s *Spec) { s.Ports[0].Proto = "sctp" },
		"root inside":      func(s *Spec) { s.Folders[0].Inside = "/" },
		"proc inside":      func(s *Spec) { s.Folders[0].Inside = "/proc/x" },
		"run inside":       func(s *Spec) { s.Folders[0].Inside = "/run" },
		"up inside":        func(s *Spec) { s.Folders[0].Inside = "/a/../proc" },
		"options inside":   func(s *Spec) { s.Folders[0].Inside = "/a:rw" },
		"inside twice":     func(s *Spec) { s.Folders[0].Inside = "/music" },
		"same folder":      func(s *Spec) { s.Folders = []Folder{{Inside: "/a/b"}, {Inside: "/a-b"}} },
		"whole drive":      func(s *Spec) { s.Folders[1].Path = "" },
		"data of apps":     func(s *Spec) { s.Folders[1].Path = "oarfish-apps/pihole" },
		"hidden":           func(s *Spec) { s.Folders[1].Path = "a/.trash" },
		"up":               func(s *Spec) { s.Folders[1].Path = "a/../../etc" },
		"absolute":         func(s *Spec) { s.Folders[1].Path = "/etc" },
		"option in path":   func(s *Spec) { s.Folders[1].Path = "a:/b" },
		"drive":            func(s *Spec) { s.Folders[1].Drive = "../etc" },
		"path without":     func(s *Spec) { s.Folders[1].Drive = "" },
		"line in value":    func(s *Spec) { s.Env[0].Value = "a\nB=c" },
		"variable name":    func(s *Spec) { s.Env[0].Name = "A*" },
		"variable twice":   func(s *Spec) { s.Env[1].Name = "TZ" },
		"line in argument": func(s *Spec) { s.Args[0] = "a\x00" },
		"no memory limit":  func(s *Spec) { s.MemoryMB = 0 },
		"place":            func(s *Spec) { s.Place = "/etc" },
		"too many folders": func(s *Spec) { s.Folders = make([]Folder, 5) },
		"too many ports":   func(s *Spec) { s.Ports = make([]Port, 9) },
		"too long a value": func(s *Spec) { s.Env[0].Value = strings.Repeat("a", 1025) },
	} {
		s := good()
		change(s)
		if s.Valid() {
			t.Errorf("%s is taken", name)
		}
	}
}

// ADR 0023 D2: what is not possible has no member, and an unknown one fails.
func TestForbiddenMembers(t *testing.T) {
	for _, m := range []string{`"privileged":true`, `"network":"host"`, `"cap_add":["ALL"]`, `"devices":["/dev/gpiomem"]`,
		`"security_opt":["x"]`, `"pid":"host"`, `"user":"0"`, `"options":["-v"]`, `"NAME":"x"`, `"name":"b"`} {
		if _, err := Parse([]byte(`{"name":"a",` + m + `}`)); err == nil {
			t.Errorf("%s is taken", m)
		}
	}
	for _, raw := range []string{`{"name":"a"} {}`, `{"folders":[{"inside":"/a","source":"/etc"}]}`, `{"ports":[{"host":1,"host":2}]}`, `[]`} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("%s is taken", raw)
		}
	}
	if s, err := Parse([]byte(`{"name":"a","ports":[{"host":8090,"inside":80,"proto":"tcp"}]}`)); err != nil || s.Ports[0].Inside != 80 {
		t.Error(s, err)
	}
}

func TestCover(t *testing.T) {
	s := good()
	s.Cover([]string{"/var/lib/db/", "/data/sub", "/run/x", "/../etc", "/a:b"})
	if len(s.Folders) != 3 || s.Folders[2].Inside != "/var/lib/db" || !s.ValidStored() {
		t.Errorf("%+v", s.Folders)
	}
}

func FuzzReference(f *testing.F) {
	f.Add("ghcr.io/a/b:v1")
	f.Fuzz(func(t *testing.T, typed string) {
		ref, ok := Reference(typed)
		if !ok {
			return
		}
		if again, ok := Reference(ref); !ok || again != ref || ref[0] == '-' || strings.ContainsAny(ref, " \n\\") {
			t.Errorf("%q: %q", typed, ref)
		}
	})
}

func TestStandardLibraryOnly(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".").Output()
	if err != nil {
		t.Skip(err)
	}
	if got := strings.Fields(string(out)); len(got) != 1 {
		t.Errorf("depends on %v", got)
	}
}
