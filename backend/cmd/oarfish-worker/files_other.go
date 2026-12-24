//go:build !linux

package main

import (
	"errors"
	"io"
)

// The device runs Linux; elsewhere the program only builds for its tests, and
// no root exists.
type noFiles struct{}

func (noFiles) Exists(fileRoot) bool { return false }

func (noFiles) Page(fileRoot, []string, *page) ([]fileEntry, string) { return nil, filesRootMissing }

func (noFiles) Open(fileRoot, []string) (openedFile, int64, string) { return nil, 0, filesRootMissing }

func productionFiles() fileSource { return noFiles{} }

func inheritedStream() (io.WriteCloser, error) { return nil, errors.New("no stream") }

// filesWriteRequest: no write without Linux.
func filesWriteRequest(request, func() (io.WriteCloser, error)) string { return filesRootMissing }
