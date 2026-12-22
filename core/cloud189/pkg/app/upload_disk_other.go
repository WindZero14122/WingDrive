//go:build !windows

package app

func winDiskFull(error) bool { return false }
