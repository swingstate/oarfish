package main

import (
	"strings"
	"testing"
)

func TestEngineFailureIsKept(t *testing.T) {
	var b strings.Builder
	logEngineFailure(&b, []string{"stop", "x"}, 125, []byte("one\ntwo\nthree\nfour\nError: conmon\x1b gone\n"))
	if got, want := b.String(), "podman stop failed (exit 125): two | three | four | Error: conmon gone\n"; got != want {
		t.Errorf("%q", got)
	}
	b.Reset()
	logEngineFailure(&b, []string{"inspect", "x"}, 125, []byte("no such container"))
	logEngineFailure(&b, nil, 1, nil)
	if b.Len() != 0 {
		t.Errorf("%q", b.String())
	}
	logEngineFailure(&b, []string{"run"}, 1, []byte(strings.Repeat("a", 2000)))
	if b.Len() > maxEngineReason+60 {
		t.Errorf("%d", b.Len())
	}
}
