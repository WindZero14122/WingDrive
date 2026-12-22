package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// Open relative to the volume directory, never resolving reparse points in
// any component. For an upload open relative to the already identified rule
// root instead. No path-based second open is needed for reading file bytes.
var backupNtOpen = syscall.NewLazyDLL("ntdll.dll").NewProc("NtCreateFile")

type backupUnicode struct {
	Length, MaximumLength uint16
	Buffer                *uint16
}
type backupObj struct {
	Length            uint32
	Root              syscall.Handle
	Name              *backupUnicode
	Flags             uint32
	Security, Quality uintptr
}
type backupStatus struct{ Status, Information uintptr }

var errBackupLink = errors.New("backup source is a reparse point")

func backupOpenAt(parent *os.File, rel string, data bool) (*os.File, string, error) {
	if !filepath.IsLocal(rel) || rel == "." {
		return nil, "", errBackupRoot
	}
	units, e := syscall.UTF16FromString(rel)
	if e != nil || len(units) > 32767 {
		return nil, "", errBackupRoot
	}
	name := backupUnicode{uint16(2 * (len(units) - 1)), uint16(2 * len(units)), &units[0]}
	obj := backupObj{Root: syscall.Handle(parent.Fd()), Name: &name, Flags: 0x1000} // OBJ_DONT_REPARSE; exact case
	obj.Length = uint32(unsafe.Sizeof(obj))
	var h syscall.Handle
	var ios backupStatus
	access := uintptr(0x100080) // SYNCHRONIZE | FILE_READ_ATTRIBUTES
	if data {
		access |= 1
	} // FILE_READ_DATA / FILE_LIST_DIRECTORY
	st, _, _ := backupNtOpen.Call(uintptr(unsafe.Pointer(&h)), access, uintptr(unsafe.Pointer(&obj)), uintptr(unsafe.Pointer(&ios)), 0, 0, 3, 1, 0x200020, 0, 0) // share read/write (no delete), FILE_OPEN, OPEN_REPARSE_POINT | SYNCHRONOUS_IO_NONALERT
	runtime.KeepAlive(parent)
	runtime.KeepAlive(units)
	runtime.KeepAlive(name)
	if uint32(st) == 0xc000050b {
		return nil, "", errBackupLink
	}
	if int32(st) < 0 {
		return nil, "", fmt.Errorf("open backup source: NTSTATUS 0x%08x", uint32(st))
	}
	f := os.NewFile(uintptr(h), filepath.Join(parent.Name(), rel))
	var info syscall.ByHandleFileInformation
	if e = syscall.GetFileInformationByHandle(h, &info); e != nil {
		f.Close()
		return nil, "", e
	}
	if info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		f.Close()
		return nil, "", errBackupLink
	}
	if info.FileIndexHigh == 0 && info.FileIndexLow == 0 {
		f.Close()
		return nil, "", errBackupRoot
	}
	return f, fmt.Sprintf("%x:%x:%x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}
func backupOpenRoot(local, expected string) (*os.File, error) {
	v := filepath.VolumeName(local)
	if len(v) != 2 || !filepath.IsAbs(local) {
		return nil, errBackupRoot
	}
	vol, err := os.Open(v + string(filepath.Separator))
	if err != nil {
		return nil, err
	}
	defer vol.Close()
	f, id, err := backupOpenAt(vol, strings.TrimPrefix(local, v+string(filepath.Separator)), true)
	if err != nil {
		return nil, errBackupRoot
	}
	if id != expected {
		f.Close()
		return nil, errBackupRoot
	}
	return f, nil
}
