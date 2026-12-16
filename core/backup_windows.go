package main

import (
	"fmt"
	"path/filepath"
	"syscall"
)

func backupIdentity(local string) (string, error) {
	if len(filepath.VolumeName(local)) != 2 {
		return "", errBackupRoot
	}
	for dir := local; ; dir = filepath.Dir(dir) {
		p, err := syscall.UTF16PtrFromString(dir)
		if err != nil {
			return "", err
		}
		attr, err := syscall.GetFileAttributes(p)
		if err != nil || attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attr&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 {
			return "", errBackupRoot
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	p, err := syscall.UTF16PtrFromString(local)
	if err != nil {
		return "", err
	}
	h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return "", err
	}
	defer syscall.CloseHandle(h)
	var info syscall.ByHandleFileInformation
	if err = syscall.GetFileInformationByHandle(h, &info); err != nil || info.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileIndexHigh == 0 && info.FileIndexLow == 0 {
		return "", errBackupRoot
	}
	return fmt.Sprintf("%x:%x:%x", info.VolumeSerialNumber, info.FileIndexHigh, info.FileIndexLow), nil
}
