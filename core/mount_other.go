//go:build !windows

package main

func freeLetters() []string { return []string{} }

func connectDisk(string, string) error          { return errMount }
func disconnectDisk(string, string, bool) error { return errMount }
