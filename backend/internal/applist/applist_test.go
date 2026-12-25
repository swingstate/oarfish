package applist

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFloorIsTheRepositoryList(t *testing.T) {
	b, err := os.ReadFile("../../../release/apps/apps.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, floor) {
		t.Fatal("floor.json differs from release/apps/apps.json: copy the file")
	}
	l, err := Floor()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range l.Apps {
		if a.Needs() != "" {
			t.Errorf("%s requires %s", a.ID, a.Needs())
		}
	}
}

const one = `{"schema_version":1,"list_number":2,"apps":[{"id":"a","name":"A","summary":{"de":"x","en":"x"},"website":"https://a.example","licence":"MIT","version":"1","image":"docker.io/library/a@sha256:0000000000000000000000000000000000000000000000000000000000000000","port":80,"folders":[{"name":"data","inside":"/data","kind":"state"}],"env":["K=v"],"memory_mb":64,"architectures":["arm64"],"health":{"path":"/","seconds":60},"state":"offered"}]}`

func TestParseRefuses(t *testing.T) {
	if _, err := Parse([]byte(one)); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string][2]string{
		"unknown member":    {`"state":"offered"`, `"state":"offered","command":["sh"]`},
		"member twice":      {`"port":80`, `"port":80,"port":81`},
		"other case":        {`"port":80`, `"Port":80`},
		"trailing data":     {`"state":"offered"}]}`, `"state":"offered"}]}{}`},
		"tag alone":         {`@sha256:0000000000000000000000000000000000000000000000000000000000000000`, `:latest`},
		"no registry host":  {`docker.io/library/a@`, `a@`},
		"option as image":   {`docker.io/library/a@`, `-v.x/a@`},
		"volume option":     {`"inside":"/data"`, `"inside":"/data:Z"`},
		"system folder":     {`"inside":"/data"`, `"inside":"/proc/x"`},
		"climbing folder":   {`"inside":"/data"`, `"inside":"/data/../x"`},
		"folder name":       {`"name":"data"`, `"name":"../x"`},
		"kind":              {`"kind":"state"`, `"kind":"host"`},
		"env name":          {`"K=v"`, `"-K=v"`},
		"env line break":    {`"K=v"`, `"K=v\nL=w"`},
		"port":              {`"port":80`, `"port":70000`},
		"website":           {`https://a.example`, `javascript:alert(1)`},
		"turned text":       {`"name":"A"`, `"name":"A\u202e"`},
		"state":             {`"state":"offered"`, `"state":"gone"`},
		"withdrawn, silent": {`"state":"offered"`, `"state":"withdrawn"`},
		"list number":       {`"list_number":2`, `"list_number":0`},
		"architecture":      {`["arm64"]`, `[]`},
	} {
		in := strings.Replace(one, r[0], r[1], 1)
		if in == one {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Parse(append([]byte(one), bytes.Repeat([]byte(" "), MaxFile)...)); err == nil {
		t.Error("too large: accepted")
	}
}

func TestUnknownRequirement(t *testing.T) {
	l, err := Parse([]byte(strings.Replace(one, `"state":"offered"`, `"requires":["gpu"],"state":"offered"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if a, ok := l.Find("a"); !ok || a.Needs() != "gpu" {
		t.Fatal("the requirement is not reported")
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(one))
	f.Add(floor)
	f.Fuzz(func(t *testing.T, b []byte) {
		if l, err := Parse(b); err == nil && len(l.Apps) == 0 {
			t.Fatal("a list without an app")
		}
	})
}

// The root side imports this package: it stays standard library only.
func TestStandardLibraryOnly(t *testing.T) {
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go")
	out, err := exec.Command(goTool, "list", "-deps", "-f", "{{.ImportPath}} {{.Standard}}", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		path, std, _ := strings.Cut(line, " ")
		if std != "true" && path != "github.com/swingstate/oarfish/backend/internal/applist" || path == "net" || path == "os/exec" {
			t.Errorf("depends on %s", path)
		}
	}
}
