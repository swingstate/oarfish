package services

import (
	"slices"
	"testing"

	"github.com/swingstate/oarfish/backend/internal/backupsvc"
	"github.com/swingstate/oarfish/backend/internal/files"
)

// The third read shape (G8.3, D-C124, ADR 0015 A5): one property of a
// plugin's unit, and nothing else.
func TestMainPIDShape(t *testing.T) {
	want := []string{"show", "--no-pager", "--property=MainPID", "--", "oarfish-plugin-probe.service"}
	if !slices.Equal(shapeMainPID("oarfish-plugin-probe.service"), want) || !allowedShape(want) {
		t.Fatal(shapeMainPID("oarfish-plugin-probe.service"))
	}
	// Every unit that Files starts (ADR 0017 F-6, A3), by its exact name, and no
	// more: a unit that is missing here fails each of its operations.
	if !slices.Equal(filesUnits, files.Units) {
		t.Errorf("filesUnits %q, Files starts %q", filesUnits, files.Units)
	}
	for _, u := range files.Units {
		if !allowedShape(shapeMainPID(u)) {
			t.Errorf("refused %s", u)
		}
	}
	for _, args := range [][]string{
		{"show", "--no-pager", "--property=MainPID", "--", "oarfish-op-proof.service"},
		{"show", "--no-pager", "--property=MainPID", "--", "oarfish-op-files-other.service"},
		{"show", "--no-pager", "--property=MainPID", "--", "ssh.service"},
		{"show", "--no-pager", "--property=MainPID", "--", "oarfish.service"},
		{"show", "--no-pager", "--property=MainPID", "--", "oarfish-plugin-a.service"},
		{"show", "--no-pager", "--property=MainPID", "--", "oarfish-plugin-ab.c.service"},
		{"show", "--no-pager", "--property=MainPID", "--", "oarfish-plugin-Probe.service"},
		{"show", "--no-pager", "--property=MainPID,Environment", "--", "oarfish-plugin-probe.service"},
		{"show", "--no-pager", "--property=Environment", "--", "oarfish-plugin-probe.service"},
		{"show", "--no-pager", "--property=MainPID", "oarfish-plugin-probe.service", "--"},
		{"show", "--property=MainPID", "--", "oarfish-plugin-probe.service"},
	} {
		if allowedShape(args) {
			t.Errorf("allowed %q", args)
		}
	}
}

func TestMainPIDRead(t *testing.T) {
	cases := []struct {
		out  string
		exit string
		pid  int
	}{
		{"MainPID=4242\n", "", 4242},
		{"MainPID=0\n", "", 0},
		{"MainPID=\n", "", 0},
		{"MainPID=12 13\n", "", 0},
		{"MainPID=0012\n", "", 0},
		{"Environment=x\n", "", 0},
		{"MainPID=4242\n", "3", 0},
	}
	for _, c := range cases {
		f := newFakeSystemctl(t)
		f.set(1, "out", c.out)
		if c.exit != "" {
			f.set(1, "exit", c.exit)
		}
		r, _ := testReader(t, f)
		pid, err := r.mainPID("oarfish-plugin-probe.service")
		if pid != c.pid || (c.pid == 0) != (err != nil) {
			t.Errorf("%q exit %q: %d %v", c.out, c.exit, pid, err)
		}
		if f.count() != 1 || !slices.Equal(f.args(1), shapeMainPID("oarfish-plugin-probe.service")) {
			t.Errorf("calls %d %q", f.count(), f.args(1))
		}
	}
	f := newFakeSystemctl(t)
	r, _ := testReader(t, f)
	if _, err := r.mainPID("ssh.service"); err == nil || f.count() != 0 {
		t.Error("a unit outside the plugin form was read")
	}
}

// The service asks for the MainPID of the backup worker; a unit that is not
// allowed here makes every backup fail.
func TestMainPIDOfTheBackupWorker(t *testing.T) {
	if !mainPIDUnit(backupsvc.Unit) || !allowedShape(shapeMainPID(backupsvc.Unit)) {
		t.Errorf("%s may not be asked for", backupsvc.Unit)
	}
}
