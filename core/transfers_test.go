package main

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestRetryFailedUploadsPreservesCheckpointsAndOtherTasks(t *testing.T) {
	makeJob := func(key, state string, upload bool) *transfer {
		return &transfer{
			transferView: transferView{
				transferSpec: transferSpec{Upload: upload, Local: filepath.Join(t.TempDir(), key), Path: ".", Size: 100},
				Key:          strings.Repeat(key, 32), State: state, Error: "old", Done: 42,
			},
			Checkpoint: app.UploadCheckpoint{UploadID: "checkpoint", Parts: 1},
		}
	}
	failed := makeJob("a", "failed", true)
	failed.ReceiptPending = true
	bulk := makeJob("b", "failed", true)
	bulk.BulkID = strings.Repeat("b", 32)
	other := []*transfer{makeJob("c", "failed", false), makeJob("d", "done", true), makeJob("e", "paused", true), makeJob("f", "conflict", true), bulk}
	all := append([]*transfer{failed}, other...)

	q := &transferQueue{items: all, file: filepath.Join(t.TempDir(), "missing", "queue.dpapi")}
	if err := q.command(request{Op: "retryFailedUploads"}); !errors.Is(err, errQueue) || q.items[0] != failed || failed.State != "failed" {
		t.Fatal("failed persistence changed the live queue", err)
	}
	if runtime.GOOS != "windows" {
		return
	}
	q.file = filepath.Join(t.TempDir(), "queue.dpapi")
	if err := q.command(request{Op: "retryFailedUploads"}); err != nil {
		t.Fatal(err)
	}
	got := q.items[0]
	if got.State != "queued" || got.Error != "" || got.Key != failed.Key || got.Done != failed.Done || got.Checkpoint != failed.Checkpoint || !got.ReceiptPending {
		t.Fatalf("wrong retried task: %+v", got.transferView)
	}
	for i, old := range other {
		if q.items[i+1] != old {
			t.Fatalf("unrelated task %s was changed", old.Key)
		}
	}
	if err := q.command(request{Op: "retryFailedUploads"}); err != nil || q.items[0] != got {
		t.Fatalf("repeat queued a duplicate: %v", err)
	}
}

func TestUploadMissingMessagesDistinguishLocalAndCloud(t *testing.T) {
	item := &transfer{transferView: transferView{transferSpec: transferSpec{Upload: true}}}
	if got := jobFailureMessage(item, localUploadError(fs.ErrNotExist)); !strings.Contains(got, "本地源文件") {
		t.Fatal(got)
	}
	if got := jobFailureMessage(item, fs.ErrNotExist); !strings.HasPrefix(got, "云端") {
		t.Fatal(got)
	}
	if got := jobFailureMessage(item, fmt.Errorf("%w: %w", drive.ErrUploadUnconfirmed, fs.ErrNotExist)); !strings.Contains(got, "云端结果未确认") {
		t.Fatal(got)
	}
}

func TestFoldTarget(t *testing.T) {
	for _, a := range []string{"K", "k", "K", "Σ", "σ", "ς", "I", "ı", "资料", "资料A", "资料a"} {
		for _, b := range []string{"K", "K", "σ", "ς", "ı", "资料", "资料a"} {
			if (foldTarget(a) == foldTarget(b)) != strings.EqualFold(a, b) {
				t.Fatal(a, b)
			}
		}
	}
}

func TestSharedLimit(t *testing.T) {
	var p pacer
	p.set(10)
	ctx := context.Background()
	start := time.Now()
	for range 3 {
		n, err := p.take(ctx, 8192)
		if n != 1024 || err != nil {
			t.Fatal(n, err)
		}
	}
	if time.Since(start) < 190*time.Millisecond {
		t.Fatal("limit not applied")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.take(cancelled, 8192); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	p.set(0)
	if n, err := p.take(ctx, 8192); err != nil || n != 8192 {
		t.Fatal(n, err)
	}
}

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
	legacy, err := cryptSession([]byte("[]"), true)
	if err != nil || os.WriteFile(file, legacy, 0600) != nil || q.load() != nil || q.limits.Parallel != 3 {
		t.Fatal("legacy restore")
	}
	l := limits{2, 256, 128}
	if err := q.command(request{Op: "setLimits", Limits: l}); err != nil {
		t.Fatal(err)
	}
	if err := q.command(request{Op: "setLimits", Limits: limits{9, 0, 0}}); err == nil {
		t.Fatal("invalid limit")
	}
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
	if err = next.load(); err != nil || next.limits != l || len(next.items) != 1 || next.items[0].Done != 3 || next.items[0].State != "paused" {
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
