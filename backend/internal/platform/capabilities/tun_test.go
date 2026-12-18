package capabilities

import (
	"testing"
	"testing/fstest"
)

// Each value of ADR 0016 T6, from fixtures.
func TestTunState(t *testing.T) {
	file := func(data string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(data)} }
	const other = "c! /dev/fuse 0600 - - - 10:229\n"
	const tun = "c! /dev/net/tun 0600 - - - 10:200\n"
	module := "sys/module/fuse/initstate"
	for _, c := range []struct {
		name string
		fs   fstest.MapFS
		want string
		ok   bool
		why  string
	}{
		{"loaded or built in", fstest.MapFS{"sys/module/tun/initstate": file("live\n")}, TunPresent, true, ""},
		{"in the device class", fstest.MapFS{"sys/class/misc/tun/dev": file("10:200\n")}, TunPresent, true, ""},
		{"in the static nodes", fstest.MapFS{module: file(""), "run/tmpfiles.d/static-nodes.conf": file(other + tun)}, TunLoadable, true, ""},
		{"not in the static nodes", fstest.MapFS{module: file(""), "run/tmpfiles.d/static-nodes.conf": file("# a comment\n" + other)}, TunAbsent, false, ReasonNotFound},
		{"no list", fstest.MapFS{module: file("")}, TunUnknown, false, ReasonUnreadable},
		{"an empty list proves nothing", fstest.MapFS{module: file(""), "run/tmpfiles.d/static-nodes.conf": file("\n")}, TunUnknown, false, ReasonUnreadable},
		{"a list over the limit", fstest.MapFS{module: file(""), "run/tmpfiles.d/static-nodes.conf": {Data: make([]byte, maxStaticNodes+1)}}, TunUnknown, false, ReasonUnreadable},
		{"no module folder to check", fstest.MapFS{"run/tmpfiles.d/static-nodes.conf": file(other)}, TunUnknown, false, ReasonUnreadable},
		{"a commented line is no node", fstest.MapFS{module: file(""), "run/tmpfiles.d/static-nodes.conf": file("# " + tun + other)}, TunAbsent, false, ReasonNotFound},
		{"/dev itself proves nothing", fstest.MapFS{module: file(""), "dev/net/tun": file("")}, TunUnknown, false, ReasonUnreadable},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := TunState(c.fs); got != c.want {
				t.Errorf("TunState = %q, want %q", got, c.want)
			}
			got, ok := Detect(c.fs).Get(Tun)
			if !ok || got.Available != c.ok || got.Reason != c.why {
				t.Errorf("capability = %+v, want available %v reason %q", got, c.ok, c.why)
			}
		})
	}
}
