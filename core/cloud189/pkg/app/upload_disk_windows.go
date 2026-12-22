//go:build windows

package app

import (
	"errors"
	"syscall"
)

func winDiskFull(err error) bool {
	return errors.Is(err, syscall.Errno(112)) || errors.Is(err, syscall.Errno(39))
}
