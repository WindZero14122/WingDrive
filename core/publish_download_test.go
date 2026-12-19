package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestAtomicDownloadPublishFallback(t *testing.T) {
	for _, tc := range []struct {
		errno              error
		fallback, occupied bool
	}{
		{syscall.ENOSYS, true, false}, {syscall.EINVAL, true, true}, {syscall.EOPNOTSUPP, true, false},
		{syscall.EEXIST, false, true}, {syscall.EPERM, false, false}, {syscall.EIO, false, false},
	} {
		t.Run(tc.errno.Error(), func(t *testing.T) {
			root := t.TempDir()
			src, dest := filepath.Join(root, "source.part"), filepath.Join(root, "result")
			if err := os.WriteFile(src, []byte("complete bytes"), 0600); err != nil {
				t.Fatal(err)
			}
			if tc.occupied {
				if err := os.WriteFile(dest, []byte("keep existing"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			attempts := 0
			err := atomicDownloadPublish(src, dest, func(string, string) error {
				return &os.LinkError{Op: "rename", Old: src, New: dest, Err: tc.errno}
			}, func(a, b string) error { attempts++; return os.Link(a, b) })
			if (attempts == 1) != tc.fallback {
				t.Fatalf("fallback count %d", attempts)
			}
			if tc.occupied && !errors.Is(err, fs.ErrExist) || !tc.occupied && tc.fallback && err != nil || !tc.fallback && !errors.Is(err, tc.errno) {
				t.Fatalf("result: %v", err)
			}
			if b, e := os.ReadFile(src); e != nil || string(b) != "complete bytes" {
				t.Fatal("part lost or modified")
			}
			b, e := os.ReadFile(dest)
			switch {
			case tc.occupied:
				if e != nil || string(b) != "keep existing" {
					t.Fatal("overwrote destination")
				}
			case tc.fallback:
				if e != nil || string(b) != "complete bytes" {
					t.Fatal("missing complete destination")
				}
			default:
				if !errors.Is(e, fs.ErrNotExist) {
					t.Fatal("exposed partial destination")
				}
			}
		})
	}
}
func TestAtomicDownloadPublishSuccessDoesNotFallback(t *testing.T) {
	got := atomicDownloadPublish("a", "b", func(a, b string) error {
		if a != "a" || b != "b" {
			t.Fatal("changed paths")
		}
		return nil
	}, func(string, string) error { t.Fatal("unnecessary fallback"); return nil })
	if got != nil {
		t.Fatal(got)
	}
}
