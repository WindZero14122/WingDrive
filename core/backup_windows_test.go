package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // plan and persist without network workers
	q := &transferQueue{ctx: ctx, file: filepath.Join(t.TempDir(), "queue.dpapi")}
	local := t.TempDir()
	file := filepath.Join(local, "abc.txt")
	if err := os.WriteFile(file, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	add := request{Op: "addBackup", Local: local, Family: "12", Path: "Agent Space"}
	rules, err := q.configureBackup(add)
	if err != nil || len(rules) != 1 {
		t.Fatal(rules, err)
	}
	id := rules[0].ID
	if _, err = q.configureBackup(add); !errors.Is(err, errBackupRule) {
		t.Fatal(err)
	}
	scan := func(count int) {
		t.Helper()
		n, err := q.scanBackup(context.Background(), id)
		if err != nil || n != count {
			t.Fatal(n, err)
		}
	}
	scan(1)
	scan(0)
	item := q.items[0]
	if item.Family != "12" || item.Path != "Agent Space/"+filepath.Base(local) || item.BackupIdentity == "" {
		t.Fatal(item)
	}
	item.State = "done"
	q.markBackup(item)
	if err = q.command(request{Op: "clearDone"}); err != nil {
		t.Fatal(err)
	}
	q = &transferQueue{ctx: ctx, file: q.file}
	if err = q.load(); err != nil || len(q.items) != 0 {
		t.Fatal(err)
	}
	scan(0)
	if err = os.WriteFile(file, []byte("second edition"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = q.configureBackup(request{Op: "pauseBackup", ID: id}); err != nil {
		t.Fatal(err)
	}
	if _, err = q.scanBackup(context.Background(), id); !errors.Is(err, errBackupRule) {
		t.Fatal(err)
	}
	if _, err = q.configureBackup(request{Op: "resumeBackup", ID: id}); err != nil {
		t.Fatal(err)
	}
	scan(1)
	if err = os.Rename(local, local+"-old"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(local, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = q.scanBackup(context.Background(), id); !errors.Is(err, errBackupRoot) {
		t.Fatal(err)
	}
	if _, err = q.configureBackup(request{Op: "removeBackup", ID: id}); err != nil || len(q.backups) != 0 || len(q.items) != 1 {
		t.Fatal(err)
	}
	if _, err = q.configureBackup(request{Op: "addBackup", Path: ".", Local: filepath.Dir(q.file)}); !errors.Is(err, errBackupRoot) {
		t.Fatal(err)
	}
}
