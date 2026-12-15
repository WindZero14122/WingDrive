package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDownload(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "下载.txt")
	write := func(w io.Writer) (int64, error) { _, err := io.WriteString(w, "abc"); return 3, err }
	if err := save(dest, func(w io.Writer) (int64, error) { return 10, nil }); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatal(files)
	}
	if err := save(dest, write); err != nil {
		t.Fatal(err)
	}
	if err := save(dest, write); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dest); err != nil || string(b) != "abc" {
		t.Fatal(err, string(b))
	}
}

func TestNames(t *testing.T) {
	for _, s := range []string{".", "..", "", "../a", "a/b", `a\b`, "a\x00"} {
		if validLeaf(s) {
			t.Fatal(s)
		}
	}
	if !validLeaf("我的 文件.zip") {
		t.Fatal("valid name rejected")
	}
}

func TestNoSession(t *testing.T) {
	s := session{}
	for _, op := range []string{"list", "upload", "download", "mkdir", "families"} {
		if _, err := s.run(context.Background(), request{Op: op}); !errors.Is(err, fs.ErrPermission) {
			t.Fatal(op, err)
		}
	}
}

func TestCloseCancelsRequest(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	started := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		serve(r, func(ctx context.Context, _ request) (any, error) { close(started); <-ctx.Done(); return nil, ctx.Err() }, func(any) {})
	}()
	io.WriteString(w, "{}\n")
	<-started
	w.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("still running")
	}
}
