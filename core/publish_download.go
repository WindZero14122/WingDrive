package main

import (
	"errors"
	"syscall"
)

// Both operations must publish atomically and must never overwrite dest.
// In particular, conflicting and ambiguous failures may not be retried via
// a different primitive.
func atomicDownloadPublish(src, dest string, renameExclusive, linkExclusive func(string, string) error) error {
	err := renameExclusive(src, dest)
	if errors.Is(err, syscall.ENOSYS) || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.EOPNOTSUPP) {
		return linkExclusive(src, dest)
	}
	return err
}
