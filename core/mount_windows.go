package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var mpr = syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "mpr.dll"))

func freeLetters() []string {
	mask, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives").Call()
	list := []string{}
	if mask != 0 {
		for c := 'Z'; c >= 'D'; c-- {
			if mask&(1<<(c-'A')) == 0 {
				list = append(list, string(c))
			}
		}
	}
	return list
}

type netResource struct {
	scope, kind, display, usage      uint32
	local, remote, comment, provider *uint16
}

func connectDisk(letter, remote string) error {
	if !filepath.IsAbs(mpr.Name) {
		return errMount
	}
	local, _ := syscall.UTF16PtrFromString(letter + ":")
	unc, _ := syscall.UTF16PtrFromString(remote)
	res := netResource{kind: 1, local: local, remote: unc}
	const temporary = 4
	rc, _, _ := mpr.NewProc("WNetAddConnection2W").Call(uintptr(unsafe.Pointer(&res)), 0, 0, temporary)
	if rc != 0 {
		return syscall.Errno(rc)
	}
	return nil
}

func disconnectDisk(letter, remote string, force bool) error {
	local, _ := syscall.UTF16PtrFromString(letter + ":")
	var buf [2048]uint16
	n := uint32(len(buf))
	rc, _, _ := mpr.NewProc("WNetGetConnectionW").Call(uintptr(unsafe.Pointer(local)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if rc == 2250 {
		return nil
	}
	if rc != 0 {
		return errMount
	}
	if !strings.EqualFold(strings.TrimSuffix(syscall.UTF16ToString(buf[:]), `\`), remote) {
		return nil
	}
	var flag uintptr
	if force {
		flag = 1
	}
	rc, _, _ = mpr.NewProc("WNetCancelConnection2W").Call(uintptr(unsafe.Pointer(local)), 0, flag)
	if rc != 0 && rc != 2250 {
		return errMount
	}
	return nil
}
