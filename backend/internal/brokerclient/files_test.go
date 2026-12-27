package brokerclient

import (
	"slices"
	"strings"
	"testing"
)

const filesCID = "0123456789abcdef"

func TestFilesRequestShapes(t *testing.T) {
	q := FilesRequest{Root: "home", Path: "a<b", After: "c", Hidden: true}
	for op, want := range map[FilesOp]string{
		FilesRoots: `{"v":1,"op":"files.roots","correlation_id":"` + filesCID + `"}`,
		FilesList:  `{"v":1,"op":"files.list","correlation_id":"` + filesCID + `","root":"home","path":"a<b","after":"c","hidden":true}`,
		FilesView:  `{"v":1,"op":"files.view","correlation_id":"` + filesCID + `","root":"home","path":"a<b"}`,
		FilesRead:  `{"v":1,"op":"files.read","correlation_id":"` + filesCID + `","root":"home","path":"a<b"}`,
	} {
		b, ok := filesRequest(op, q, filesCID)
		if got := strings.ReplaceAll(strings.TrimSuffix(string(b), "\n"), `\u003c`, "<"); !ok || got != want {
			t.Errorf("%s: %s", op, got)
		}
	}
	if _, ok := filesRequest("files.write", q, filesCID); ok {
		t.Error("an unknown operation was built")
	}
	if _, ok := filesRequest(FilesView, q, "short"); ok {
		t.Error("a bad correlation id was sent")
	}
	long := FilesRequest{Root: "home", Path: strings.Repeat(`"`, 1024), After: strings.Repeat(`"`, 255)}
	if b, ok := filesRequest(FilesList, long, filesCID); !ok || len(b) > maxRequest {
		t.Errorf("the longest request has %d bytes, %v", len(b), ok)
	}
}

func TestDecodeFilesAnswer(t *testing.T) {
	if a, ok := decodeFilesAnswer([]byte(`{"v":1,"code":"success","roots":["home","mnt"]}`), FilesRoots); !ok || !slices.Equal(a.Roots, []string{"home", "mnt"}) {
		t.Errorf("%+v %v", a, ok)
	}
	if a, ok := decodeFilesAnswer([]byte(`{"v":1,"code":"rate_limited","retry_after_s":7}`), FilesList); !ok || a.RetryAfterS != 7 {
		t.Errorf("%+v %v", a, ok)
	}
	if a, ok := decodeFilesAnswer([]byte(`{"v":1,"code":"accepted","used":[{"name":"x","by":["web"]}]}`), FilesList); !ok || len(a.Used) != 1 || a.Used[0].Name != "x" || !slices.Equal(a.Used[0].By, []string{"web"}) {
		t.Errorf("used: %+v %v", a, ok)
	}
	for _, op := range []FilesOp{FilesView, FilesRoots} {
		if a, ok := decodeFilesAnswer([]byte(`{"v":1,"code":"accepted","used":[]}`), op); ok {
			t.Errorf("used with %s: %+v", op, a)
		}
	}
	if a, ok := decodeFilesAnswer([]byte(`{"v":1,"code":"accepted"}`), FilesView); !ok || a.Code != CodeAccepted {
		t.Errorf("%+v %v", a, ok)
	}
	for _, c := range []struct {
		op  FilesOp
		raw string
	}{
		{FilesList, `{"v":1,"code":"success"}`},
		{FilesRoots, `{"v":1,"code":"accepted"}`},
		{FilesRoots, `{"v":1,"code":"success"}`},
		{FilesRoots, `{"v":1,"code":"success","roots":null}`},
		{FilesList, `{"v":1,"code":"accepted","roots":["home"]}`},
		{FilesList, `{"v":1,"code":"rate_limited"}`},
		{FilesList, `{"v":1,"code":"busy","retry_after_s":1}`},
		{FilesList, `{"v":1,"code":"files_not_found"}`},
		{FilesList, `{"v":2,"code":"accepted"}`},
		{FilesList, `{"v":1,"code":"accepted","path":"x"}`},
		{FilesList, `{"v":1,"code":"accepted"} {}`},
	} {
		if a, ok := decodeFilesAnswer([]byte(c.raw), c.op); ok {
			t.Errorf("%s %s: %+v", c.op, c.raw, a)
		}
	}
}
