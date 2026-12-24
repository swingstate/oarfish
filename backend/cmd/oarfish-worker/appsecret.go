// The first password of an app that makes one itself (ADR 0019 A17). It is
// taken from the app's own log into a file of the app's folder, which the
// person reads with the page Dateien. It is in no answer, journal or state.

package main

import (
	"context"
	"os"
	"strings"
	"syscall"
	"time"
)

const (
	secretFile = "passwort.txt"
	secretWait = 90 * time.Second
)

// keepSecret waits for the line with after in the app's log and writes what
// follows it. An app that was set up before prints none, and the file of then
// stays. A password that cannot be taken does not fail the setup.
func (h packageHost) keepSecret(ctx context.Context, name, after, folder string, uid, gid int) {
	ctx, cancel := context.WithTimeout(ctx, secretWait)
	defer cancel()
	every := h.secretEvery
	if every == 0 {
		every = 3 * time.Second
	}
	for {
		out, code, err := h.run(ctx, podmanTool, []string{"logs", name})
		if err == nil && code == 0 {
			if _, rest, found := strings.Cut(string(out), after); found {
				if line, _, whole := strings.Cut(rest, "\n"); whole && line != "" {
					h.writeSecret(folder, strings.TrimSpace(line), uid, gid)
					return
				}
			}
			// The app says when it found a password of an earlier setup.
			if strings.Contains(string(out), "Password already set") {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// writeSecret makes the file anew, without following a link, for the engine's
// user alone. The folder is that user's.
func (h packageHost) writeSecret(folder, secret string, uid, gid int) {
	dir, err := os.OpenFile(h.path(folder), os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return
	}
	defer dir.Close()
	_ = syscall.Unlinkat(int(dir.Fd()), secretFile)
	fd, err := syscall.Openat(int(dir.Fd()), secretFile, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return
	}
	f := os.NewFile(uintptr(fd), secretFile)
	defer f.Close()
	// The content before the owner: the unit has no CAP_FOWNER.
	if _, err := f.WriteString(secret + "\n"); err != nil {
		return
	}
	_ = f.Chown(uid, gid)
}
