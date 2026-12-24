//go:build linux

package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

func upload(r *writeRig, content io.Reader, c changeWork) (string, changeResult, bool) {
	asked := false
	r.w.body = content
	r.w.ready = func() bool { asked = true; return true }
	c.Action = actionUpload
	code, res := r.w.change("home", "u", c)
	return code, res, asked
}

func TestAnUploadArrivesWholeAndWithoutTheExecutableBit(t *testing.T) {
	r := newWriteRig(t)
	code, res, _ := upload(r, strings.NewReader("#!/bin/sh\n"), changeWork{Name: "x.sh", Size: 10})
	wantCode(t, code, "none")
	fi, err := os.Stat(r.dir + "/u/x.sh")
	if err != nil || fi.Mode().Perm() != 0o644 || res.Bytes != 10 || r.read(t, "u/x.sh") != "#!/bin/sh\n" {
		t.Fatalf("%v %+v %v", err, res, fi)
	}
}

func TestAnUploadOfAnotherLengthLeavesNothing(t *testing.T) {
	for name, body := range map[string]io.Reader{
		"short":  strings.NewReader("ab"),
		"long":   strings.NewReader("abcdefgh"),
		"broken": io.MultiReader(strings.NewReader("ab"), iotest.ErrReader(errors.New("gone"))),
	} {
		r := newWriteRig(t)
		code, _, _ := upload(r, body, changeWork{Name: "f", Size: 4})
		if code == "none" {
			t.Errorf("%s was kept", name)
		}
		if left, _ := os.ReadDir(r.dir + "/u"); len(left) != 0 {
			t.Errorf("%s left %v", name, left)
		}
	}
}

func TestAnUploadIsRefusedBeforeTheContentIsAskedFor(t *testing.T) {
	r := newWriteRig(t)
	r.put(t, "u/f", "old")
	for _, c := range []struct {
		c    changeWork
		want string
	}{
		{changeWork{Name: "f", Size: 1}, filesExists},
		{changeWork{Name: ".hidden", Size: 1}, filesBlocked},
		{changeWork{Name: "big", Size: maxUploadBytes + 1}, filesTooMany},
	} {
		code, _, asked := upload(r, strings.NewReader("x"), c.c)
		wantCode(t, code, c.want)
		if asked {
			t.Errorf("%s: the content was asked for", c.c.Name)
		}
	}
	code, _, _ := upload(r, strings.NewReader("new"), changeWork{Name: "f", Size: 3, Replace: true})
	wantCode(t, code, "none")
	if r.read(t, "u/f") != "new" {
		t.Fatal("not replaced")
	}
}
