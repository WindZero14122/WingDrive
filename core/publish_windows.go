package main

import "syscall"

// Unlike os.Rename, MoveFile fails if a different writer created dest first.
func publish(src, dest string) error {
	from, err := syscall.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(dest)
	if err != nil {
		return err
	}
	return syscall.MoveFile(from, to)
}
