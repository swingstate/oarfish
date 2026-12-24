//go:build linux

package main

import (
	"errors"
	"io"
	"syscall"
)

// An upload (ADR 0017 A3.6): the checks come first, so that a refusal reaches
// the page before it sends a byte. Then the content comes on the socket, is
// written under a temporary name and gets its name only when every byte is
// there. The end of the input is the end of the file; anything but exactly the
// announced size removes it.

const maxUploadBytes = 1 << 30

func (w *writer) upload(root, path string, c changeWork) (string, changeResult) {
	var res changeResult
	if code := validNewName(c.Name); code != "" {
		return code, res
	}
	if c.Size < 0 || c.Size > maxUploadBytes {
		return filesTooMany, res
	}
	f, code := w.openFolder(root, path)
	if code != "" {
		return code, res
	}
	defer f.close()
	if code := w.becomeOwner(f); code != "" {
		return code, res
	}
	st, err := entryKind(f.fd, c.Name)
	switch {
	case err == nil && st.Mode&sFmt == syscall.S_IFDIR:
		return filesIsDirectory, res
	case err == nil && !c.Replace:
		res.Name = c.Name
		return filesExists, res
	case err != nil && !errors.Is(err, syscall.ENOENT):
		return refusalOfWrite(err), res
	}
	if free, _ := fsFree(f.fd); free < c.Size+keepFree {
		return filesNoSpace, res
	}
	tmp := tempPrefix + w.nonce()
	out, err := syscall.Openat(f.fd, tmp, syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return refusalOfWrite(err), res
	}
	kept := false
	defer func() {
		_ = syscall.Close(out)
		if !kept {
			_ = unlinkat(f.fd, tmp, 0)
		}
	}()
	if w.ready == nil || !w.ready() {
		return filesCancelled, res
	}
	buf := make([]byte, copyPiece)
	var got, checked int64
	unflushed := 0
	for {
		n, rerr := w.body.Read(buf)
		if n > 0 {
			if got += int64(n); got > c.Size {
				return filesChanged, res
			}
			for off := 0; off < n; {
				m, werr := syscall.Write(out, buf[off:n])
				if werr != nil {
					if errors.Is(werr, syscall.EINTR) {
						continue
					}
					return refusalOfWrite(werr), res
				}
				off += m
			}
			if unflushed += n; unflushed >= flushEvery {
				unflushed = 0
				if err := dropWritten(-1, out); err != nil {
					return refusalOfWrite(err), res
				}
				w.progress(0, 1, got)
			}
			if got-checked >= freeCheckEvery {
				checked = got
				if free, _ := fsFree(f.fd); free < keepFree/2 {
					return filesNoSpace, res
				}
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return filesWriteFailed, res
		}
	}
	if got != c.Size {
		return filesCancelled, res // the browser went away
	}
	if err := syscall.Fsync(out); err != nil {
		return refusalOfWrite(err), res
	}
	// Never the executable bit, whatever the file was (R1.4).
	if err := syscall.Fchmod(out, 0o644); err != nil {
		return refusalOfWrite(err), res
	}
	flags := uint(renameNoReplace)
	if c.Replace {
		flags = 0
	}
	if err := renameat2(f.fd, tmp, f.fd, c.Name, flags); err != nil {
		if errors.Is(err, syscall.EEXIST) {
			res.Name = c.Name
		}
		return refusalOfWrite(err), res
	}
	kept = true
	res.Entries, res.Bytes = 1, got
	return "none", res
}
