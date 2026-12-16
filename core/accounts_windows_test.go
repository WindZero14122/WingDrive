package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/gowsp/cloud189/pkg/app"
)

func fakeAccount(t *testing.T, name string) *app.Client {
	t.Helper()
	c, err := app.FromSession([]byte(`{"loginName":"` + name + `","sessionKey":"key-` + name + `","sessionSecret":"fake-secret"}`))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAccountIsolation(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	ctx := context.Background()
	s := session{store: defaultVault()}
	a := fakeAccount(t, "13000000001")
	b := fakeAccount(t, "13000000002")
	if err := s.store.save(a); err != nil {
		t.Fatal(err)
	}
	oldID := s.store.queueID
	if _, err := s.run(ctx, request{Op: "restore"}); err != nil {
		t.Fatal(err)
	}
	if err := s.savePins([]location{{Path: "privateA"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.canLeave(ctx, false); err != nil {
		t.Fatal(err)
	}
	job := &transfer{transferView: transferView{Key: oldID, State: "running", transferSpec: transferSpec{Local: filepath.Join(t.TempDir(), "data"), Upload: true}}}
	s.queue.items = []*transfer{job}
	if !errors.Is(s.activate(ctx, "", b, false), errRunning) {
		t.Fatal("switched active task")
	}
	job.State = "paused"
	if err := s.queue.save(); err != nil {
		t.Fatal(err)
	}
	if err := s.activate(ctx, "", b, false); err != nil {
		t.Fatal(err)
	}
	second := s.store.queueID
	if _, err := s.setAlias(oldID, "privateAlias"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.setAlias("bogus", "x"); err == nil {
		t.Fatal("unknown profile")
	}
	if oldID == second || len(s.store.pins) != 0 || len(s.queue.items) != 0 {
		t.Fatal("cross-account data")
	}
	if err := s.savePins([]location{{Path: "privateB"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.activate(ctx, "", b, false); err != nil || len(s.store.others) != 1 || s.store.queueID != second {
		t.Fatal("duplicate account", err)
	}
	if err := s.queue.release(false); err != nil {
		t.Fatal(err)
	}
	s = session{store: defaultVault()}
	if _, err := s.run(ctx, request{Op: "restore"}); err != nil {
		t.Fatal(err)
	}
	views, err := s.store.accounts(s.client)
	if err != nil || len(views) != 2 || views[0].Label != "130****0002" || views[1].ID != oldID {
		t.Fatal("accounts", err)
	}
	raw, err := os.ReadFile(s.store.file)
	if err != nil || bytes.Contains(raw, []byte("130000")) || bytes.Contains(raw, []byte("private")) {
		t.Fatal("plaintext")
	}
	stale := s.store
	lock, err := queueLock(filepath.Join(filepath.Dir(s.store.file), "tasks-"+oldID+".dpapi.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.run(ctx, request{Op: "switchAccount", ID: oldID}); !errors.Is(err, errQueue) || s.store.queueID != second {
		t.Fatal("locked target", err)
	}
	lock.Close()
	if _, err = s.run(ctx, request{Op: "switchAccount", ID: oldID}); err != nil {
		t.Fatal(err)
	}
	if s.store.alias != "privateAlias" || len(s.queue.items) != 1 || s.queue.items[0].State != "paused" || s.store.pins[0].Path != "privateA" {
		t.Fatal("lost first account")
	}
	if !errors.Is(stale.save(b), errStale) || !errors.Is(stale.clear(), errStale) {
		t.Fatal("stale login overwrote current")
	}
	if _, err = s.run(ctx, request{Op: "logout", ID: second}); !errors.Is(err, errRunning) {
		t.Fatal("forgot paused task")
	}
	s.queue.items = nil
	if _, err = s.run(ctx, request{Op: "logout", ID: second}); err != nil {
		t.Fatal(err)
	}
	if s.store.queueID != second || len(s.store.others) != 0 || s.store.pins[0].Path != "privateB" {
		t.Fatal("lost second account")
	}
	if _, err = s.run(ctx, request{Op: "logout"}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(s.store.file); !os.IsNotExist(err) {
		t.Fatal("session survived")
	}
}
