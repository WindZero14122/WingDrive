package main

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResumeFile(t *testing.T) {
	const text = "abcdefghijk"
	for _, mode := range []string{"resume", "tamper", "collision"} {
		t.Run(mode, func(t *testing.T) {
			item := &transfer{transferView: transferView{transferSpec: transferSpec{Local: filepath.Join(t.TempDir(), "file"), Size: int64(len(text))}, Key: strings.Repeat("a", 32)}}
			digest := fmt.Sprintf("%x", md5.Sum([]byte(text)))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			err := resumeFile(ctx, item, digest, func(offset int64) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(text[:5])), nil }, func(done int64) {
				if done == 5 {
					cancel()
				}
			})
			if err == nil {
				t.Fatal("published partial file")
			}
			if _, err := os.Stat(item.Local); !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			if mode == "tamper" {
				if err := os.WriteFile(item.part(), []byte("wrong"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			err = resumeFile(context.Background(), item, digest, func(offset int64) (io.ReadCloser, error) {
				if offset != 5 {
					t.Fatalf("offset %d", offset)
				}
				if mode == "collision" {
					if err := os.WriteFile(item.Local, []byte("mine"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return io.NopCloser(strings.NewReader(text[offset:])), nil
			}, func(int64) {})
			b, readErr := os.ReadFile(item.Local)
			switch mode {
			case "resume":
				if err != nil || string(b) != text {
					t.Fatal(err, readErr)
				}
			case "tamper":
				if !errors.Is(err, errIntegrity) || !errors.Is(readErr, fs.ErrNotExist) {
					t.Fatal(err, readErr)
				}
			case "collision":
				if err == nil || string(b) != "mine" {
					t.Fatal(err, readErr)
				}
			}
		})
	}
}

func TestEncryptedQueue(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows DPAPI")
	}
	file := filepath.Join(t.TempDir(), "queue.dpapi")
	q := &transferQueue{file: file}
	spec := transferSpec{ID: "123", Path: "private.bin", Local: filepath.Join(t.TempDir(), "private.bin"), Size: 22}
	if err := q.enqueue([]transferSpec{spec}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(q.enqueue([]transferSpec{spec}), errDuplicate) {
		t.Fatal("allowed competing writers")
	}
	raw, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(raw), "private") {
		t.Fatal("plaintext queue")
	}
	if err = os.WriteFile(q.items[0].part(), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	next := &transferQueue{file: file}
	if err = next.load(); err != nil || len(next.items) != 1 || next.items[0].Done != 3 || next.items[0].State != "paused" {
		t.Fatal("restore", err)
	}
	if !errors.Is(next.logout(), errRunning) {
		t.Fatal("lost paused task")
	}
	if err = next.command(request{Op: "discard", ID: next.items[0].Key}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(q.items[0].part()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("partial remains")
	}
}
