package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

func openLocal(name string, reveal bool) error {
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	if !filepath.IsAbs(system) {
		return fs.ErrPermission
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := syscall.NewLazyDLL(filepath.Join(system, "ole32.dll"))
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if hr > 1 {
		return fs.ErrPermission
	}
	defer ole.NewProc("CoUninitialize").Call()
	shell := syscall.NewLazyDLL(filepath.Join(system, "shell32.dll"))
	file, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if reveal {
		var pidl uintptr
		hr, _, _ := shell.NewProc("SHParseDisplayName").Call(uintptr(unsafe.Pointer(file)), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0)
		if hr != 0 || pidl == 0 {
			return fs.ErrNotExist
		}
		defer ole.NewProc("CoTaskMemFree").Call(pidl)
		hr, _, _ = shell.NewProc("SHOpenFolderAndSelectItems").Call(pidl, 0, 0, 0)
		if hr != 0 {
			return fs.ErrPermission
		}
	} else {
		verb, _ := syscall.UTF16PtrFromString("open")
		rc, _, _ := shell.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, 1)
		if rc <= 32 {
			return fs.ErrPermission
		}
	}
	return nil
}
