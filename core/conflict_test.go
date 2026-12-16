package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReplaceRechecksFile(t *testing.T) {
	for _, mode := range []string{"replace", "changed", "tamper"} {
		t.Run(mode, func(t *testing.T) {
			dest := filepath.Join(t.TempDir(), "original.txt")
			if err := os.WriteFile(dest, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			job := &transfer{transferView: transferView{transferSpec: transferSpec{Local: dest, Size: 3}, Key: strings.Repeat("a", 32)}}
			var conflict *collision
			if !errors.As(job.checkTarget(os.Lstat(dest)), &conflict) {
				t.Fatal("missing prompt")
			}
			job.replace = conflict.info
			digest := "22af645d1859cb5ca6da0c484f1f37ea"
			if mode == "tamper" {
				digest = strings.Repeat("0", 32)
			}
			err := resumeFile(context.Background(), job, digest, func(int64) (io.ReadCloser, error) {
				if mode == "changed" {
					if err := os.Rename(dest, dest+".old"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(dest, []byte("alt"), 0600); err != nil {
						t.Fatal(err)
					}
					tm := job.replace.ModTime()
					if err := os.Chtimes(dest, tm, tm); err != nil {
						t.Fatal(err)
					}
				}
				return io.NopCloser(strings.NewReader("new")), nil
			}, func(int64) {})
			b, readErr := os.ReadFile(dest)
			if readErr != nil {
				t.Fatal(readErr)
			}
			switch mode {
			case "replace":
				if err != nil || string(b) != "new" {
					t.Fatal(err, string(b))
				}
			case "changed":
				if !errors.As(err, &conflict) || string(b) != "alt" {
					t.Fatal(err, string(b))
				}
			case "tamper":
				if !errors.Is(err, errIntegrity) || string(b) != "old" {
					t.Fatal(err, string(b))
				}
			}
		})
	}
}

func TestConflictDecision(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI")
	}
	root := t.TempDir()
	job := &transfer{transferView: transferView{transferSpec: transferSpec{Local: filepath.Join(root, "a.txt")}, State: "conflict", Key: strings.Repeat("c", 32)}}
	reserved := &transfer{transferView: transferView{transferSpec: transferSpec{Local: filepath.Join(root, "a (2).txt")}, State: "paused", Key: strings.Repeat("d", 32)}}
	q := &transferQueue{file: filepath.Join(root, "queue"), items: []*transfer{job, reserved}}
	if err := os.WriteFile(filepath.Join(root, "a (1).txt"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := q.resolve(job, "keepBoth"); err != nil {
		t.Fatal(err)
	}
	if err := q.chooseName(context.Background(), nil, job); err != nil || filepath.Base(job.Local) != "a (3).txt" {
		t.Fatal(err, job.Local)
	}
	if err := q.resolve(job, "replace"); !errors.Is(err, fs.ErrInvalid) {
		t.Fatal(err)
	}
	job.State = "conflict"
	if err := os.WriteFile(job.part(), []byte("part"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := q.resolve(job, "skip"); err != nil || !job.finished() {
		t.Fatal(err)
	}
	if _, err := os.Stat(job.part()); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	restored := transferQueue{file: q.file}
	if err := restored.load(); err != nil || restored.items[0].State != "skipped" {
		t.Fatal(err)
	}
}
