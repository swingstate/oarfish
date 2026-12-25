package main

import (
	"slices"
	"strings"
	"testing"
)

func writeLine(op, members string) string {
	return filesLine(op, testCID, `"grant":"`+testGrant+`",`+members)
}

func TestFilesWriteIsAcceptedAndCarriesTheChange(t *testing.T) {
	r := newFilesRig(t)
	r.onRun = func(r *rig) {
		req := r.workerRequest(t)
		ch, _ := req["change"].(map[string]any)
		if req["op"] != opFilesCopy || req["class"] != classFilesWrite || req["root"] != "home" || req["path"] != "u/src" || ch == nil ||
			ch["dest_root"] != "srv" || ch["replace"] != true || ch["expect"] != float64(5) {
			t.Errorf("request %v", req)
		}
		if _, has := req["grant"]; has {
			t.Error("the grant went to the worker")
		}
	}
	a := r.ask(t, writeLine(opFilesCopy, `"root":"home","path":"u/src","names":["a","b"],"dest_root":"srv","dest_path":"","replace":true,"expect":5`))
	if a.Code != codeAccepted {
		t.Fatalf("%+v", a)
	}
	c, _ := lookupClass(classFilesWrite)
	if runs := r.runList(); len(runs) != 1 || !slices.Equal(runs[0], workerArgv(c)) {
		t.Fatalf("%q", runs)
	}
	rec := r.records(t)
	if len(rec) != 1 || rec[0].Result != "started" || rec[0].Target != "files/home" || rec[0].Op != opFilesCopy {
		t.Fatalf("record %+v", rec)
	}
}

func TestFilesWriteNeedsTheAdministrationMode(t *testing.T) {
	r := newFilesRig(t)
	r.onRun = nil
	other := filesLine(opFilesMkdir, testCID, `"grant":"`+strings.Repeat("b", 64)+`","root":"home","path":"u","name":"x"`)
	if a := r.ask(t, other); a.Code != codeAdminRequired {
		t.Fatalf("%+v", a)
	}
	if len(r.runList()) != 0 {
		t.Error("a worker started without a grant")
	}
}

func TestFilesCountNeedsNoGrant(t *testing.T) {
	r := newFilesRig(t)
	r.onRun = nil
	line := filesLine(opFilesCount, testCID, `"root":"home","path":"u","names":["a"]`)
	if a := r.ask(t, line); a.Code != codeAccepted {
		t.Fatalf("%+v", a)
	}
}

func TestFilesWriteRefusesBadForms(t *testing.T) {
	for name, members := range map[string]struct {
		op, m string
		want  code
	}{
		"root":        {opFilesMkdir, `"root":"etc","path":"","name":"x"`, codeFilesRootUnknown},
		"path":        {opFilesMkdir, `"root":"home","path":"../x","name":"x"`, codeFilesPathInvalid},
		"name":        {opFilesMkdir, `"root":"home","path":"u","name":"a/b"`, codeFilesPathInvalid},
		"new name":    {opFilesRename, `"root":"home","path":"u","names":["a"],"new_name":"","replace":false`, codeFilesPathInvalid},
		"two renames": {opFilesRename, `"root":"home","path":"u","names":["a","b"],"new_name":"c","replace":false`, codeFilesPathInvalid},
		"dest root":   {opFilesMove, `"root":"home","path":"u","names":["a"],"dest_root":"x","dest_path":"","replace":false,"expect":0`, codeFilesRootUnknown},
		"dest path":   {opFilesMove, `"root":"home","path":"u","names":["a"],"dest_root":"srv","dest_path":"../x","replace":false,"expect":0`, codeFilesPathInvalid},
		"bad name":    {opFilesDelete, `"root":"home","path":"u","names":["a",".."],"expect":0,"trash_percent":5,"permanent":false`, codeFilesPathInvalid},
	} {
		r := newFilesRig(t)
		r.onRun = nil
		if a := r.ask(t, writeLine(members.op, members.m)); a.Code != members.want {
			t.Errorf("%s: %+v", name, a)
		}
		if len(r.runList()) != 0 {
			t.Errorf("%s: a worker started", name)
		}
	}
}

func TestFilesWriteOneAtATimeAndRated(t *testing.T) {
	r := newFilesRig(t)
	r.onRun = nil
	r.setActive("oarfish-op-files-write.service", true)
	if a := r.ask(t, writeLine(opFilesMkdir, `"root":"home","path":"u","name":"x"`)); a.Code != codeBusy {
		t.Fatalf("%+v", a)
	}
	r.setActive("oarfish-op-files-write.service", false)
	for i := 0; i < filesWriteRate[opFilesMkdir]; i++ {
		if a := r.ask(t, writeLine(opFilesMkdir, `"root":"home","path":"u","name":"x"`)); a.Code != codeAccepted {
			t.Fatalf("%d: %+v", i, a)
		}
	}
	if a := r.ask(t, writeLine(opFilesMkdir, `"root":"home","path":"u","name":"x"`)); a.Code != codeRateLimited {
		t.Errorf("%+v", a)
	}
}

func TestFilesWriteWorkerUnitKeepsTheSetuidCapabilityAndBindsReadWrite(t *testing.T) {
	c, _ := lookupClass(classFilesWrite)
	v := workerArgv(c)
	for _, want := range []string{"--property=CapabilityBoundingSet=CAP_DAC_READ_SEARCH CAP_SETUID CAP_SETGID", "--property=BindPaths=-/home", "--property=ReadWritePaths=-/home"} {
		if !slices.Contains(v, want) {
			t.Errorf("%s missing", want)
		}
	}
	for _, not := range []string{"--property=NoNewPrivileges=yes", "--property=BindReadOnlyPaths=-/home", "--property=RestrictAddressFamilies=AF_INET"} {
		if slices.Contains(v, not) {
			t.Errorf("%s present", not)
		}
	}
	if !slices.Contains(v, "--property=PrivateNetwork=yes") || !slices.Contains(v, "--property=IPAddressDeny=any") {
		t.Error("the class has a network")
	}
}

func TestFilesUploadCarriesTheSize(t *testing.T) {
	r := newFilesRig(t)
	r.onRun = nil
	if a := r.ask(t, writeLine(opFilesUpload, `"root":"home","path":"u","name":"a","size":1073741824,"replace":false`)); a.Code != codeAccepted {
		t.Fatalf("%+v", a)
	}
	r = newFilesRig(t)
	r.onRun = nil
	if a := r.ask(t, writeLine(opFilesUpload, `"root":"home","path":"u","name":"a","size":1073741825,"replace":false`)); a.Code != codeBadRequest {
		t.Fatalf("too large: %+v", a)
	}
}

func TestTheFurtherFilesOperations(t *testing.T) {
	good := map[string]string{
		opFilesSave:    `"root":"home","path":"u","name":"a","size":3,"base_size":0,"base_mtime":5,"trash_percent":5`,
		opFilesSymlink: `"root":"home","path":"u","name":"l","target":"a/b"`,
		opFilesChmod:   `"root":"home","path":"u","names":["a"],"mode":488,"recursive":true,"expect":3`,
		opFilesPack:    `"root":"home","path":"u","names":["a"],"name":"a.zip","expect":1`,
		opFilesUnpack:  `"root":"home","path":"u","names":["a.zip"]`,
	}
	for op, members := range good {
		r := newFilesRig(t)
		r.onRun = nil
		if a := r.ask(t, writeLine(op, members)); a.Code != codeAccepted {
			t.Errorf("%s: %+v", op, a)
		}
	}
	for op, members := range map[string]string{
		opFilesSave:    `"root":"home","path":"u","name":"a","size":1048577,"base_size":0,"base_mtime":5,"trash_percent":5`,
		opFilesSymlink: `"root":"home","path":"u","name":"l","target":""`,
		opFilesChmod:   `"root":"home","path":"u","names":["a"],"mode":2048,"recursive":false,"expect":0`,
		opFilesPack:    `"root":"home","path":"u","names":["a"],"name":"../a.zip","expect":1`,
		opFilesUnpack:  `"root":"home","path":"u","names":["a.zip","b.zip"]`,
	} {
		r := newFilesRig(t)
		r.onRun = nil
		if a := r.ask(t, writeLine(op, members)); a.Code == codeAccepted {
			t.Errorf("%s was accepted", op)
		}
	}
}
