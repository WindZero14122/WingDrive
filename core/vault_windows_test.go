package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/gowsp/cloud189/pkg/app"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestExclusiveQueue(t *testing.T) {
	name := filepath.Join(t.TempDir(), "tasks.lock")
	first, err := queueLock(name)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := queueLock(name); err == nil {
		other.Close()
		t.Fatal("concurrent writer")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := queueLock(name)
	if err != nil {
		t.Fatal(err)
	}
	second.Close()
}

func TestSessionLifecycle(t *testing.T) {
	if os.Getenv("WING_TEST_CHILD") == "1" {
		s := session{store: defaultVault()}
		ok, err := s.run(context.Background(), request{Op: "restore"})
		if err != nil || ok != true {
			t.Fatal("restore failed", err)
		}
		data, err := s.client.MarshalSession()
		if len(s.store.pins) != 2 || s.store.pins[1].Family != "12" {
			t.Fatal("missing saved locations")
		}
		if err != nil || !bytes.Contains(data, []byte("fake-family-secret")) {
			t.Fatal("family session missing")
		}
		return
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s := session{store: defaultVault()}
	ctx := context.Background()
	if ok, err := s.run(ctx, request{Op: "restore"}); err != nil || ok != false {
		t.Fatal(ok, err)
	}
	c, err := app.FromSession([]byte(`{"sessionKey":"fake-key","sessionSecret":"fake-secret","familySessionSecret":"fake-family-secret","accessToken":"fake-token"}`))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.store.save(c); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(s.store.file)
	if err != nil || bytes.Contains(raw, []byte("fake-")) {
		t.Fatal("plaintext or missing file", err)
	}
	if _, err = s.run(ctx, request{Op: "restore"}); err != nil || len(s.store.pins) != 0 {
		t.Fatal("legacy restore", err)
	}
	stale := s
	if err = s.savePins([]location{{"", "private-dir"}, {"12", "private-dir"}}); err != nil {
		t.Fatal(err)
	}
	if err = stale.savePins(nil); !errors.Is(err, errPins) {
		t.Fatal("stale write accepted")
	}
	raw, err = os.ReadFile(s.store.file)
	if err != nil || bytes.Contains(raw, []byte("private-dir")) {
		t.Fatal("unencrypted location")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSessionLifecycle$")
	cmd.Env = append(os.Environ(), "WING_TEST_CHILD=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err = s.run(ctx, request{Op: "restore"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.run(ctx, request{Op: "logout"}); err != nil || s.client != nil {
		t.Fatal("logout", err)
	}
	if _, err = os.Stat(s.store.file); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("session remains")
	}
	if files, err := os.ReadDir(filepath.Dir(s.store.file)); err != nil || len(files) != 0 {
		t.Fatal("temporary files remain")
	}
	if err = os.WriteFile(s.store.file, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.store.load(); !errors.Is(err, errStorage) {
		t.Fatal("accepted corrupt session")
	}
}
