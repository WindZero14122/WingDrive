//go:build !windows

package main

func cryptSession([]byte, bool) ([]byte, error) { return nil, errStorage }
