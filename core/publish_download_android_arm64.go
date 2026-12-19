//go:build android && arm64

package main

import (
	"os"
	"syscall"
	"unsafe"
)

func publishDownload(src, dest string) error {
	return atomicDownloadPublish(src, dest, renameDownloadNoReplace, publish)
}

// Use the Linux kernel's arm64 renameat2 syscall: unlike a libc wrapper,
// this does not require a newer Android API level than the app's API 26.
// A kernel/filesystem lacking RENAME_NOREPLACE can only fall back to an
// equally exclusive hard link, not os.Rename.
func renameDownloadNoReplace(src, dest string) error {
	from, err := syscall.BytePtrFromString(src)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: src, New: dest, Err: err}
	}
	to, err := syscall.BytePtrFromString(dest)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: src, New: dest, Err: err}
	}
	atCurrent := -100 // Linux AT_FDCWD
	const renameNoReplace = 1
	_, _, errno := syscall.Syscall6(syscall.SYS_RENAMEAT2, uintptr(atCurrent), uintptr(unsafe.Pointer(from)), uintptr(atCurrent), uintptr(unsafe.Pointer(to)), renameNoReplace, 0)
	if errno != 0 {
		return &os.LinkError{Op: "rename", Old: src, New: dest, Err: errno}
	}
	return nil
}
