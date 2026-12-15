//go:build !windows

package main

import "os"

func queueLock(string) (*os.File, error) { return nil, errStorage }

func cryptSession([]byte, bool) ([]byte, error) { return nil, errStorage }
