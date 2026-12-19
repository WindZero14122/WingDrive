package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"wingdrive/core/internal/mobilevault"
)

type queueStore struct{}

var mobileKey *mobilevault.Vault

func init() {
	if os.Getenv("WING_MOBILE_PIPE") != "1" {
		return
	}
	var err error
	mobileKey, err = mobilevault.Start(os.Stdin)
	if err != nil {
		os.Exit(1)
	}
}

func cryptSession(data []byte, protect bool) ([]byte, error) {
	if mobileKey == nil {
		return nil, errStorage
	}
	return mobileKey.Crypt("session", data, protect)
}
func queueLock(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func openLocal(string, bool) error { return os.ErrPermission }

const mobileLimit = 32 << 20

func (q *transferQueue) readSnapshot() (queueSnapshot, bool, error) {
	var saved queueSnapshot
	if mobileKey == nil {
		return saved, false, errQueue
	}
	f, err := os.Open(q.file)
	if errors.Is(err, os.ErrNotExist) {
		saved.Limits.Parallel = 2
		return saved, false, nil
	}
	if err != nil {
		return saved, false, errQueue
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, mobileLimit+1))
	if err != nil || len(raw) > mobileLimit {
		return saved, false, errQueue
	}
	data, err := mobileKey.Crypt(filepath.Base(q.file), raw, false)
	defer clear(data)
	if err != nil || json.Unmarshal(data, &saved) != nil {
		return saved, false, errQueue
	}
	return saved, false, nil
}
func (q *transferQueue) writeSnapshot(saved queueSnapshot) error {
	if mobileKey == nil {
		return errQueue
	}
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	defer clear(data)
	raw, err := mobileKey.Crypt(filepath.Base(q.file), data, true)
	if err != nil || len(raw) > mobileLimit {
		return errQueue
	}
	if err := writeAtomic(q.file, raw); err != nil {
		return err
	}
	if len(saved.AndroidCompletions) == 0 {
		return nil
	}
	return syncAndroidProofParent(q.file)
}
func syncAndroidProofParent(file string) error {
	dir, err := os.Open(filepath.Dir(file))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
