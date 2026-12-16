//go:build !windows

package main

func backupIdentity(string) (string, error) { return "", errBackupRoot }
