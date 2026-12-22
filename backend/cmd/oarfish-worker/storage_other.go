//go:build !linux

package main

import "errors"

var errNoStorage = errors.New("not on this system")

func claimDevice(string) (string, bool, error) { return "", false, errNoStorage }
func holdDevice(string) (func(), error)        { return nil, errNoStorage }
func nvmeHealthPage(string) ([]byte, error)    { return nil, errNoStorage }
