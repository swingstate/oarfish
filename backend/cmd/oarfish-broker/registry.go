package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// The folder and the removals of the plugin registry and the host ledger (ADR
// 0015 P4, P10 H3; G8.2): root-only, below the broker's state directory. The
// files themselves are written with writeAtomic of admin.go. This file and the
// three of TR1b (admin.go, record.go, worker.go) are the only ones that write
// (TestOnlySystemctlExecutes).

var errNotPrivate = errors.New("folder not as required")

// ensurePrivateDir makes dir (root, 0700) when it is missing and checks it
// every time: a directory, not a link, owned by the broker's user, mode 0700.
func ensurePrivateDir(dir string) error {
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
	}
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		return errNotPrivate
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) {
		return errNotPrivate
	}
	return nil
}

// removeFile removes dir/name and syncs the folder.
func removeFile(dir, name string) error {
	if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDir(dir)
}
