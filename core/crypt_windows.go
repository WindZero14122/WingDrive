package main

import (
	"bytes"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

type dataBlob struct {
	size uint32
	data *byte
}

var crypt32 = syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "crypt32.dll"))

func cryptSession(data []byte, protect bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 1<<20 {
		return nil, errStorage
	}
	if !filepath.IsAbs(crypt32.Name) {
		return nil, errStorage
	}
	name := "CryptUnprotectData"
	if protect {
		name = "CryptProtectData"
	}
	proc := crypt32.NewProc(name)
	if err := proc.Find(); err != nil {
		return nil, err
	}
	in := dataBlob{uint32(len(data)), &data[0]}
	var out dataBlob
	// CRYPTPROTECT_UI_FORBIDDEN, current user scope. Both optional descriptions are NULL.
	success, _, err := proc.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if success == 0 {
		return nil, err
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(out.data)))
	buf := unsafe.Slice(out.data, out.size)
	defer clear(buf)
	return bytes.Clone(buf), nil
}
