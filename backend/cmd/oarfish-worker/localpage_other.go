//go:build !linux

package main

import "context"

func localPage(context.Context, int, string) bool { return false }
