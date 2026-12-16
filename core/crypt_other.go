//go:build !windows && !android

package main

import "os"

type queueStore struct{}

func (*transferQueue) readSnapshot() (queueSnapshot, bool, error) {
	return queueSnapshot{}, false, errQueue
}
func (*transferQueue) writeSnapshot(queueSnapshot) error { return errQueue }

func openLocal(string, bool) error { return os.ErrPermission }

func queueLock(string) (*os.File, error) { return nil, errStorage }

func cryptSession([]byte, bool) ([]byte, error) { return nil, errStorage }
