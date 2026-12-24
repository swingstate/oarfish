//go:build !linux

package main

import (
	"errors"
	"os"
)

// The classes of ADR 0021 work on Linux only.

func ownerOf(os.FileInfo) int { return -1 }

func asUser(int, int, func()) error { return errors.New("linux only") }

type keysDir struct{}

func openKeys(string, accountUser, bool, bool) (*keysDir, string) { return nil, refusalAccountHome }
func (*keysDir) Close()                                           {}
func (*keysDir) read(string) ([]byte, bool)                       { return nil, false }
func (*keysDir) write([]byte) bool                                { return false }
