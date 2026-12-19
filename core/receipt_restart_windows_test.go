//go:build windows

package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
)

// Any unexpected cloud operation fails the test instead of touching a network.
type receiptFixture struct {
	drive.Backend
	visible drive.Entry
	writes  int
	reads   int
}

type receiptEntry struct {
	name, digest string
	size         int64
	dir          bool
}

func (e receiptEntry) ID() string         { return e.name }
func (e receiptEntry) ParentID() string   { return "." }
func (e receiptEntry) Name() string       { return e.name }
func (e receiptEntry) Size() int64        { return e.size }
func (e receiptEntry) Mode() fs.FileMode  { return e.Type() | 0400 }
func (e receiptEntry) ModTime() time.Time { return time.Time{} }
func (e receiptEntry) IsDir() bool        { return e.dir }
func (e receiptEntry) Sys() any           { return nil }
func (e receiptEntry) Type() fs.FileMode {
	if e.dir {
		return fs.ModeDir
	}
	return 0
}
func (e receiptEntry) Info() (fs.FileInfo, error) { return e, nil }
func (e receiptEntry) ContentMD5() string         { return e.digest }
func (b *receiptFixture) Root() drive.Entry       { return receiptEntry{name: ".", dir: true} }
func (b *receiptFixture) List(context.Context, drive.Entry, drive.FileType) ([]drive.Entry, error) {
	b.reads++
	if b.visible == nil {
		return nil, nil
	}
	return []drive.Entry{b.visible}, nil
}
func (b *receiptFixture) Stat(_ context.Context, _ string) (drive.Entry, error) {
	b.reads++
	if b.visible != nil {
		return b.visible, nil
	}
	return nil, fs.ErrNotExist
}
func (b *receiptFixture) Put(context.Context, drive.Entry, string, io.Reader, int64, drive.PutOptions) error {
	b.writes++
	return fs.ErrPermission
}
func (b *receiptFixture) PutDigest(context.Context, drive.Entry, string, int64, drive.Digest, drive.PutOptions) error {
	b.writes++
	return fs.ErrPermission
}

func TestUnconfirmedUploadRetryAfterRestartOnlyChecksReceipt(t *testing.T) {
	const name = "wing-receipt-fixture.txt"
	data := []byte("synthetic pending receipt")
	md := md5.Sum(data)
	digest := hex.EncodeToString(md[:])
	dir := t.TempDir()
	file := filepath.Join(dir, "queue.dpapi")
	key := strings.Repeat("1", 32)
	ctx, stop := context.WithCancel(context.Background())
	stop() // Do not start background workers; each attempted worker step is driven below.
	open := func() *transferQueue {
		q := &transferQueue{file: file, ctx: ctx}
		if err := q.load(); err != nil {
			t.Fatal(err)
		}
		return q
	}
	q := open()
	q.items = []*transfer{{
		transferView: transferView{transferSpec: transferSpec{
			Upload: true, Local: filepath.Join(dir, name), Path: ".", Size: int64(len(data)),
		}, Key: key, State: "failed", Done: int64(len(data)), Error: "unconfirmed"},
		Checkpoint:     app.UploadCheckpoint{MD5: digest},
		ReceiptPending: true,
		ReceiptParent:  ".",
	}}
	if err := q.save(); err != nil {
		t.Fatal(err)
	}
	// The original staged copy is absent. Receipt reconciliation must not need it.
	cloud := &receiptFixture{}
	driveOne := func(q *transferQueue) *transfer {
		t.Helper()
		item := q.items[0]
		if item.State != "queued" {
			t.Fatalf("expected queued, got %q", item.State)
		}
		run, cancel := context.WithCancel(context.Background())
		item.cancel, item.State = cancel, "running"
		q.workDrive(run, drive.New(cloud), item, nil)
		if cloud.writes != 0 || cloud.reads == 0 {
			t.Fatalf("receipts must use read only: %+v", cloud)
		}
		return item
	}
	for _, entry := range []drive.Entry{
		nil,
		receiptEntry{name: "wrong-name.bin", size: int64(len(data)), digest: digest},
		receiptEntry{name: name, size: int64(len(data)), digest: strings.Repeat("f", 32)},
		receiptEntry{name: name, size: int64(len(data))},
		receiptEntry{name: name, size: int64(len(data)) + 1, digest: digest},
	} {
		q = open()
		if err := q.command(request{Op: "retryFailedUploads"}); err != nil {
			t.Fatal(err)
		}
		cloud.visible = entry
		got := driveOne(q)
		if got.State != "failed" || !got.ReceiptPending || got.Checkpoint.MD5 != digest || got.Key != key {
			t.Fatalf("unknown receipt lost retry state: %+v", got)
		}
	}
	q = open()
	if err := q.command(request{Op: "retryFailedUploads"}); err != nil {
		t.Fatal(err)
	}
	q = open()
	if q.items[0].State != "paused" || !q.items[0].ReceiptPending {
		t.Fatal("restart must keep the receipt but not start the upload")
	}
	if err := q.command(request{Op: "resume", ID: key}); err != nil {
		t.Fatal(err)
	}
	cloud.visible = receiptEntry{name: name, size: int64(len(data)), digest: digest}
	got := driveOne(q)
	if got.State != "done" || got.ReceiptPending || got.ReceiptParent != "" || got.Checkpoint != (app.UploadCheckpoint{}) {
		t.Fatalf("matching receipt did not complete: %+v", got)
	}
	q = open()
	if len(q.items) != 1 || q.items[0].Key != key || q.items[0].State != "done" || q.items[0].ReceiptPending {
		t.Fatal("completion did not persist or a duplicate appeared")
	}
	if _, err := os.Stat(q.items[0].Local); !os.IsNotExist(err) {
		t.Fatal("reconciliation recreated the source", err)
	}
}

// Snapshot immediately after the pre-commit journal write, without allowing
// the worker to record any outcome. This simulates a process crash precisely
// at the point where the cloud may have received the commit.
func TestOrdinaryUploadCommitIntentSurvivesCrash(t *testing.T) {
	const fileName = "crash-window-fixture.txt"
	data := []byte("synthetic ordinary upload")
	sum := md5.Sum(data)
	digest := hex.EncodeToString(sum[:])
	dir := t.TempDir()
	file := filepath.Join(dir, "queue.dpapi")
	key := strings.Repeat("2", 32)
	ctx, stop := context.WithCancel(context.Background())
	stop()
	open := func() *transferQueue {
		t.Helper()
		q := &transferQueue{file: file, ctx: ctx}
		if err := q.load(); err != nil {
			t.Fatal(err)
		}
		return q
	}
	item := &transfer{
		transferView: transferView{transferSpec: transferSpec{
			Upload: true, Local: filepath.Join(dir, fileName), Path: ".", Size: int64(len(data)),
		}, Key: key, State: "running"},
	}
	broken := &transferQueue{file: filepath.Join(dir, "nonexistent", "queue.dpapi"), items: []*transfer{item}}
	if err := broken.recordUploadCommit(item, digest, "."); !errors.Is(err, errQueue) || item.ReceiptPending || item.ReceiptParent != "" || item.Checkpoint.MD5 != "" {
		t.Fatalf("no durable write must abort the commit, without changing the in-memory marker: %v", err)
	}
	q := open()
	q.items = []*transfer{item}
	if err := q.recordUploadCommit(item, digest, "."); err != nil {
		t.Fatal(err)
	}
	if err := q.recordUploadCommit(item, strings.Repeat("f", 32), "new-parent"); !errors.Is(err, errQueue) || item.Checkpoint.MD5 != digest || item.ReceiptParent != "." {
		t.Fatal("a duplicate callback must not mutate intent or authorize a second send", err)
	}
	q = open() // Recovery after the possible commit. The original item was never finalized.
	item = q.items[0]
	if item.State != "paused" || !item.ReceiptPending || item.ReceiptParent != "." || item.Checkpoint.MD5 != digest {
		t.Fatalf("crash erased the pending receipt: %+v", item)
	}
	if err := q.command(request{Op: "restart", ID: key}); err != nil {
		t.Fatal(err)
	}
	if item.State != "queued" || !item.ReceiptPending || item.Checkpoint.MD5 != digest {
		t.Fatal("explicit restart cleared the receipt instead of scheduling a read-only check")
	}
	backend := &receiptFixture{visible: receiptEntry{name: fileName, size: int64(len(data)), digest: digest}}
	run, cancel := context.WithCancel(context.Background())
	item.State, item.cancel = "running", cancel
	q.workDrive(run, drive.New(backend), item, nil)
	if item.State != "done" || backend.writes != 0 || backend.reads == 0 {
		t.Fatalf("expected recovery by reading the receipt only: state=%s, reads=%d, writes=%d", item.State, backend.reads, backend.writes)
	}
}

func TestOrdinaryPrecommitConflictDoesNotClaimReceipt(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "fixture.bin")
	if err := os.WriteFile(file, []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	item := &transfer{
		transferView: transferView{
			transferSpec: transferSpec{Upload: true, Local: file, Path: ".", Size: info.Size()},
			Key:          strings.Repeat("3", 32), State: "running",
		},
		Modified: info.ModTime().UnixNano(),
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	q := &transferQueue{file: filepath.Join(dir, "queue.dpapi"), ctx: ctx, items: []*transfer{item}}
	backend := &receiptFixture{visible: receiptEntry{name: "fixture.bin", size: 9}}
	run, cancel := context.WithCancel(context.Background())
	item.cancel = cancel
	q.workDrive(run, drive.New(backend), item, nil)
	if item.State != "conflict" || item.ReceiptPending || item.Checkpoint.MD5 != "" || backend.writes != 0 {
		t.Fatalf("normal pre-commit conflict changed: state=%s, receipt=%v, writes=%d", item.State, item.ReceiptPending, backend.writes)
	}
}
