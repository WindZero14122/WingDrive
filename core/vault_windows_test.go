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

func TestSessionLifecycle(t *testing.T) {
	if os.Getenv("WING_TEST_CHILD") == "1" {
		s := session{store: defaultVault()}
		ok, err := s.run(context.Background(), request{Op: "restore"})
		if err != nil || ok != true {
			t.Fatal("restore failed", err)
		}
		data, err := s.client.MarshalSession()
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
