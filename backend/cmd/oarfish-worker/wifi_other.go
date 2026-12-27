//go:build !linux

package main

func nl80211Interfaces() [][]byte { return nil }
