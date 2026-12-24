package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// What runs as the user has the user's rights, and the rest of the program
// keeps its own.
func TestAsUserDropsOneThread(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs root")
	}
	dir := t.TempDir()
	for d := dir; d != "/" && d != "/tmp"; d = filepath.Dir(d) {
		os.Chmod(d, 0o755)
	}
	secret := filepath.Join(dir, "secret")
	if err := os.WriteFile(secret, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "home")
	if err := errors.Join(os.Mkdir(mine, 0o700), os.Chown(mine, 1234, 1234)); err != nil {
		t.Fatal(err)
	}
	var denied, made error
	if err := asUser(1234, 1234, func() {
		_, denied = os.ReadFile(secret)
		made = os.WriteFile(filepath.Join(mine, "x"), nil, 0o600)
	}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(denied, os.ErrPermission) || made != nil {
		t.Errorf("denied %v, made %v", denied, made)
	}
	fi, err := os.Stat(filepath.Join(mine, "x"))
	if err != nil || fi.Sys().(*syscall.Stat_t).Uid != 1234 {
		t.Errorf("the file belongs to another: %v", err)
	}
	if _, err := os.ReadFile(secret); err != nil {
		t.Errorf("the program lost its own rights: %v", err)
	}
	if asUser(0, 0, func() { t.Error("ran as root") }) == nil {
		t.Error("root was accepted")
	}
}
