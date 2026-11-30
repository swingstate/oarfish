package auth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeviceCookieIssueRenewAndVerify(t *testing.T) {
	c := newCounted(t)
	c.setup(t)
	v, err := c.m.IssueDevice("")
	if err != nil {
		t.Fatal(err)
	}
	id, ok := c.m.DeviceID(v)
	if !ok || len(id) != 32 {
		t.Fatalf("a fresh cookie does not verify (%q)", v)
	}
	// A renewal keeps the id; a cookie that does not verify gets a new one.
	again, _ := c.m.IssueDevice(v)
	if again != v {
		t.Fatal("a renewal changed the cookie")
	}
	other, _ := c.m.IssueDevice(strings.Repeat("0", 32) + "." + strings.Repeat("0", 64))
	if id2, _ := c.m.DeviceID(other); id2 == id || other == "" {
		t.Fatal("a forged cookie was renewed")
	}
}

func TestDeviceCookieForgedOrTruncatedIsNoCookie(t *testing.T) {
	c := newCounted(t)
	c.setup(t)
	v, _ := c.m.IssueDevice("")
	id, mac, _ := strings.Cut(v, ".")
	flip := []byte(mac)
	if flip[0] == '0' {
		flip[0] = '1'
	} else {
		flip[0] = '0'
	}
	for name, bad := range map[string]string{
		"wrong mac":  id + "." + string(flip),
		"truncated":  v[:len(v)-2],
		"no dot":     id + mac,
		"empty":      "",
		"upper case": strings.ToUpper(v),
		"extra":      v + "0",
		"only id":    id + ".",
		"not hex":    strings.Repeat("g", 32) + "." + mac,
		"id swapped": strings.Repeat("a", 32) + "." + mac,
	} {
		if _, ok := c.m.DeviceID(bad); ok {
			t.Errorf("%s: accepted", name)
		}
	}
	// A forged cookie counts as no cookie: the attempt is in L3 (loopback).
	att := Attempt{Device: id + "." + string(flip)}
	tk, w := c.m.lanes.admit(att, deviceOf(c.m, att))
	if w != 0 || tk.lane != laneLoopback {
		t.Fatalf("a forged cookie got lane %v", tk.lane)
	}
}

func deviceOf(m *Manager, att Attempt) string { id, _ := m.DeviceID(att.Device); return id }

// A password change replaces the key: every earlier cookie is void.
func TestPasswordChangeVoidsDeviceCookies(t *testing.T) {
	c := newCounted(t)
	sess := c.setup(t)
	v, _ := c.m.IssueDevice("")
	if _, ok := c.m.DeviceID(v); !ok {
		t.Fatal("setup")
	}
	if err := c.m.ChangePassword(ctx, sess, sentinelPassword, "another-password-456"); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.m.DeviceID(v); ok {
		t.Fatal("a device cookie survived the password change")
	}
	// The new key is the one on disk: a restart keeps the new cookies valid.
	nv, _ := c.m.IssueDevice(v)
	m2 := openManager(t, c.dir, NewHasherWithParams(cheap))
	if _, ok := m2.DeviceID(nv); !ok {
		t.Fatal("the new key was not stored")
	}
	if _, ok := m2.DeviceID(v); ok {
		t.Fatal("the old key came back after a restart")
	}
}

// The state of L1 is dropped with the key.
func TestPasswordChangeForgetsL1State(t *testing.T) {
	c := newCounted(t)
	sess := c.setup(t)
	att := c.known(t, "192.0.2.60")
	for i := 0; i < FailuresBeforeBackoff; i++ {
		c.clock.Advance(20 * time.Second)
		c.fail(t, att)
	}
	if err := c.m.ChangePassword(ctx, sess, sentinelPassword, "another-password-456"); err != nil {
		t.Fatal(err)
	}
	if n := len(c.m.lanes.known); n != 0 {
		t.Fatalf("%d cookies remembered after the key change", n)
	}
}

func TestDeviceKeyFile(t *testing.T) {
	dir := t.TempDir()
	m := openManager(t, dir, NewHasherWithParams(cheap))
	path := filepath.Join(dir, AuthDirName, DeviceKeyName)
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("device key: %v %v", fi, err)
	}
	v, _ := m.IssueDevice("")
	// Written once: a second start reads the same key.
	m2 := openManager(t, dir, NewHasherWithParams(cheap))
	if _, ok := m2.DeviceID(v); !ok {
		t.Fatal("the key changed at a restart")
	}
	// A corrupt file is replaced by a new key; the cookies are void, the start works.
	if err := os.WriteFile(path, []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m3 := openManager(t, dir, NewHasherWithParams(cheap))
	if _, ok := m3.DeviceID(v); ok {
		t.Fatal("a corrupt key file kept the old cookies")
	}
	data, _ := os.ReadFile(path)
	if _, ok := parseDeviceKey(data); !ok {
		t.Fatalf("the key file was not rewritten: %q", data)
	}
}

func TestParseDeviceKey(t *testing.T) {
	good := strings.Repeat("ab", 32)
	for in, want := range map[string]bool{
		good: true, good + "\n": true, "": false, good[:62]: false, good + "00": false,
		strings.ToUpper(good): false, good + "\n\n": false, strings.Repeat("zz", 32): false,
	} {
		if _, ok := parseDeviceKey([]byte(in)); ok != want {
			t.Errorf("%q: %v, want %v", in, ok, want)
		}
	}
}

func TestSessionEndedIsDistinct(t *testing.T) {
	if errors.Is(ErrSessionEnded, ErrWrongPassword) {
		t.Fatal("the errors must differ")
	}
}

func FuzzParseDeviceCookie(f *testing.F) {
	f.Add(strings.Repeat("a", 32) + "." + strings.Repeat("b", 64))
	f.Add("")
	f.Add(".")
	f.Fuzz(func(t *testing.T, v string) {
		id, mac, ok := ParseDeviceCookie(v)
		if ok && (len(id) != 32 || len(mac) != 32 || v != id+"."+hexOf(mac)) {
			t.Fatalf("accepted %q as %q %x", v, id, mac)
		}
	})
}

func hexOf(b []byte) string {
	const d = "0123456789abcdef"
	out := make([]byte, 0, 2*len(b))
	for _, x := range b {
		out = append(out, d[x>>4], d[x&15])
	}
	return string(out)
}

func FuzzParseDeviceKey(f *testing.F) {
	f.Add([]byte(strings.Repeat("ab", 32) + "\n"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, data []byte) {
		if key, ok := parseDeviceKey(data); ok && len(key) != deviceKeyBytes {
			t.Fatalf("accepted a key of %d bytes", len(key))
		}
	})
}
