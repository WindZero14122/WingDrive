//go:build !windows

package main

import (
	"errors"
	"os"
)

var errBackupLink = errors.New("unsupported backup source")

func backupOpenRoot(string, string) (*os.File, error)               { return nil, errBackupRoot }
func backupOpenAt(*os.File, string, bool) (*os.File, string, error) { return nil, "", errBackupRoot }
