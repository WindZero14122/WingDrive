package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gowsp/cloud189/pkg/app"
)

const bulkTestID = "123456789012345678901234567890ab"
const bulkSecondID = "012345678901234567890123456789ab"

func testBulkQueue(t *testing.T) (*transferQueue, *bulkWindows) {
	t.Helper()
	dir := t.TempDir()
	q := &transferQueue{ctx: context.Background(), file: filepath.Join(dir, "tasks-test.dpapi"), limits: limits{Parallel: 3}}
	rt, e := openBulk(q)
	if e != nil {
		t.Fatal(e)
	}
	b := rt.(*bulkWindows)
	q.bulk = b
	return q, b
}

func closeBulk(t *testing.T, b *bulkWindows) {
	t.Helper()
	if e := b.leave(false); e != nil {
		t.Fatal(e)
	}
}

func reopenBulk(t *testing.T, b *bulkWindows) (*transferQueue, *bulkWindows) {
	t.Helper()
	file := b.q.file
	closeBulk(t, b)
	q := &transferQueue{ctx: context.Background(), file: file}
	if e := q.load(); e != nil {
		t.Fatal(e)
	}
	rt, e := openBulk(q)
	if e != nil {
		t.Fatal(e)
	}
	out := rt.(*bulkWindows)
	q.bulk = out
	return q, out
}

func bulkFixtureGroup(t *testing.T, b *bulkWindows) bulkGroup {
	t.Helper()
	var e error
	b.store, e = openBulkDB(b.file, true)
	if e != nil {
		t.Fatal(e)
	}
	src := filepath.Join(filepath.Dir(b.file), "secret-source")
	if e = os.Mkdir(src, 0700); e != nil {
		t.Fatal(e)
	}
	identity, e := backupIdentity(src)
	if e != nil {
		t.Fatal(e)
	}
	g := bulkGroup{ID: bulkTestID, Local: src, Path: "secret-target", Identity: identity}
	if e = b.saveGroup(g); e != nil {
		t.Fatal(e)
	}
	return g
}

func bulkFixtureRow(g bulkGroup, n int) *transfer {
	rel := fmt.Sprintf("private-%05d.test", n)
	return &transfer{BulkID: g.ID, Modified: 42, transferView: transferView{Key: bulkChildKey(g.ID, rel), State: "queued", transferSpec: transferSpec{
		Upload: true, Size: 32, Root: filepath.Dir(g.Local), Base: g.Path, Local: filepath.Join(g.Local, rel),
		Family: g.Family, Path: path.Join(g.Path, filepath.Base(g.Local)),
	}}}
}

func TestBulkManifestScale(t *testing.T) {
	for _, n := range []int{10000, 50000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			q, b := testBulkQueue(t)
			g := bulkFixtureGroup(t, b)
			for start := 0; start < n; start += bulkScanBatch {
				var rows []*transfer
				for i := start; i < min(n, start+bulkScanBatch); i++ {
					rows = append(rows, bulkFixtureRow(g, i))
				}
				if e := b.insertBatch(g, rows); e != nil {
					t.Fatal(e)
				}
			}
			g.ScanComplete = true
			if e := b.saveGroup(g); e != nil {
				t.Fatal(e)
			}
			f, e := b.summary(g)
			if e != nil || f.Total != n || f.State != "running" {
				t.Fatalf("%+v %v", f, e)
			}
			if e = b.admit(); e != nil || len(q.items) != bulkWindow {
				t.Fatalf("admitted %d: %v", len(q.items), e)
			}
			for i, item := range q.items {
				item.State = "done"
				if i%100 == 0 {
					item.State = "conflict"
				}
			}
			if e = b.flush(); e != nil || len(q.items) != 0 {
				t.Fatalf("not evicted %d: %v", len(q.items), e)
			}
			if e = b.admit(); e != nil || len(q.items) != bulkWindow {
				t.Fatalf("next window %d: %v", len(q.items), e)
			}
			d, e := b.detail(g, request{Offset: n - 2})
			if e != nil || len(d.Items) != 2 || d.NextOffset != -1 || d.Total != n {
				t.Fatalf("%+v %v", d, e)
			}
			d, e = b.detail(g, request{StateFilter: "conflict", Count: 2})
			if e != nil || d.Total != 4 || len(d.Items) != 2 || d.NextOffset != 2 {
				t.Fatalf("%+v %v", d, e)
			}
			raw, e := os.ReadFile(b.file)
			if e != nil || bytes.Contains(raw, []byte("secret-source")) || bytes.Contains(raw, []byte("private-00000")) {
				t.Fatal("cleartext manifest leak or read failed")
			}
			closeBulk(t, b)
		})
	}
}

func TestBulkRecoveryAcrossBothAdmissionAndTerminalWindows(t *testing.T) {
	q, b := testBulkQueue(t)
	g := bulkFixtureGroup(t, b)
	rows := []*transfer{bulkFixtureRow(g, 1), bulkFixtureRow(g, 2)}
	if e := b.insertBatch(g, rows); e != nil {
		t.Fatal(e)
	}
	// First crash: persistent manifest, no queue reservation.
	q, b = reopenBulk(t, b)
	if e := b.admit(); e != nil || len(q.items) != 2 {
		t.Fatalf("%d, %v", len(q.items), e)
	}
	// Second crash: queue reservation saved, manifest still queued.
	q, b = reopenBulk(t, b)
	if e := b.admit(); e != nil || len(q.items) != 2 || q.items[0].Key != rows[0].Key {
		t.Fatalf("%d, %v", len(q.items), e)
	}
	// Third crash: terminal result reached the manifest, old queue file did not change.
	done := *q.items[0]
	done.State = "done"
	done.Done = done.Size
	if e := b.storeItem(&done); e != nil {
		t.Fatal(e)
	}
	q, b = reopenBulk(t, b)
	if len(q.items) != 2 || q.items[0].State != "done" {
		t.Fatal("stale committed shadow is runnable")
	}
	if e := b.flush(); e != nil || len(q.items) != 1 || q.items[0].Key != rows[1].Key {
		t.Fatalf("%d, %v", len(q.items), e)
	}
	if e := b.admit(); e != nil || len(q.items) != 1 {
		t.Fatalf("duplicated %d: %v", len(q.items), e)
	}
	// Secret upload checkpoint and uncertain commit intent survive restart.
	q.items[0].Checkpoint = app.UploadCheckpoint{UploadID: "test-receipt", MD5: bulkTestID, Parts: 1}
	q.items[0].BulkCommit = bulkTestID
	q.items[0].State = "running"
	if e := q.save(); e != nil {
		t.Fatal(e)
	}
	q, b = reopenBulk(t, b)
	if t0 := q.items[0]; t0.State != "queued" || t0.Checkpoint.Parts != 1 || t0.BulkCommit != bulkTestID {
		t.Fatalf("%+v", t0)
	}
	closeBulk(t, b)
}

func TestBulkStartIdempotencyAndEmptyRoot(t *testing.T) {
	_, b := testBulkQueue(t)
	src := filepath.Join(filepath.Dir(b.file), "foo")
	if e := os.Mkdir(src, 0700); e != nil {
		t.Fatal(e)
	}
	r := request{Op: "bulkStart", ID: bulkTestID, Local: src, Path: "base", Family: "family7"}
	first, e := b.startGroup(r)
	if e != nil {
		t.Fatal(e)
	}
	if len(b.groups) != 1 {
		t.Fatal("missing persisted group")
	}
	r.ID = bulkSecondID
	other, e := b.startGroup(r)
	if e != nil || other.ID != first.ID || len(b.groups) != 1 {
		t.Fatalf("%+v %v", other, e)
	}
	r.ID, r.Path = bulkTestID, "different"
	if _, e = b.startGroup(r); !errors.Is(e, fs.ErrInvalid) {
		t.Fatalf("must not reuse ID: %v", e)
	}
	g := b.groups[bulkTestID]
	var rows []*transfer
	if e = scanBulkTree(g, func(item *transfer) error { rows = append(rows, item); return nil }, func() error { return nil }); e != nil {
		t.Fatal(e)
	}
	if len(rows) != 1 || !rows[0].Dir || !bulkIdentity(g, rows[0]) || rows[0].Path != "base" {
		t.Fatalf("bad empty root: %+v", rows)
	}
	if e = b.insertBatch(g, rows); e != nil {
		t.Fatal(e)
	}
	_, b = reopenBulk(t, b)
	res, e := b.detail(g, request{})
	if e != nil || len(res.Items) != 1 || res.Items[0].Local != src {
		t.Fatalf("%+v %v", res, e)
	}
	g.Paused = true
	if e = b.saveGroup(g); e != nil {
		t.Fatal(e)
	}
	if e = b.discardGroup(g); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(src); e != nil {
		t.Fatal("discard touched source")
	}
	closeBulk(t, b)
}

type bulkTestEntry struct {
	hash string
	size int64
}

func (e bulkTestEntry) Name() string               { return "target" }
func (e bulkTestEntry) Size() int64                { return e.size }
func (e bulkTestEntry) Mode() fs.FileMode          { return 0600 }
func (e bulkTestEntry) ModTime() time.Time         { return time.Unix(1, 0) }
func (e bulkTestEntry) IsDir() bool                { return false }
func (e bulkTestEntry) Sys() any                   { return nil }
func (e bulkTestEntry) Type() fs.FileMode          { return 0 }
func (e bulkTestEntry) Info() (fs.FileInfo, error) { return e, nil }
func (e bulkTestEntry) ID() string                 { return "id" }
func (e bulkTestEntry) ParentID() string           { return "parent" }
func (e bulkTestEntry) ContentMD5() string         { return e.hash }

func TestBulkReplaceRequiresExactVerifiableObservation(t *testing.T) {
	original := bulkTestEntry{hash: bulkTestID, size: 10}
	observation := observeBulk(original)
	if observation == nil || !observation.matches(original) ||
		observation.matches(bulkTestEntry{hash: "", size: 10}) ||
		observation.matches(bulkTestEntry{hash: bulkSecondID, size: 10}) ||
		observation.matches(bulkTestEntry{hash: bulkTestID, size: 11}) ||
		observeBulk(bulkTestEntry{hash: "", size: 10}) != nil {
		t.Fatal("unverified or changed remote object could be overwritten")
	}
}

func TestBulkReceiptNeedsExactSizeAndHash(t *testing.T) {
	item := &transfer{BulkCommit: bulkTestID, transferView: transferView{transferSpec: transferSpec{Size: 10}}}
	if !bulkCommitMatches(item, bulkTestEntry{hash: strings.ToUpper(bulkTestID), size: 10}) ||
		bulkCommitMatches(item, bulkTestEntry{hash: "", size: 10}) ||
		bulkCommitMatches(item, bulkTestEntry{hash: bulkTestID, size: 11}) || bulkCommitMatches(item, nil) {
		t.Fatal("receipt checked incorrectly")
	}
}

func TestBulkWireActionsDoNotOfferBlindOverwrite(t *testing.T) {
	row := &transfer{transferView: transferView{State: "conflict"}}
	if got := strings.Join(bulkActions(row), ","); got != "retry,skip,keepBoth" {
		t.Fatal(got)
	}
	row.BulkConfirm = observeBulk(bulkTestEntry{hash: bulkTestID, size: 10})
	if got := strings.Join(bulkActions(row), ","); got != "retry,skip,keepBoth,replace" {
		t.Fatal(got)
	}
	row.BulkCommit = bulkTestID
	if got := strings.Join(bulkActions(row), ","); got != "retry,skip" {
		t.Fatal(got)
	}
	row.BulkCommit = ""
	row.Dir = true
	if got := strings.Join(bulkActions(row), ","); got != "retry,skip" {
		t.Fatal(got)
	}
}

func TestUnavailableBulkStoreStillAllowsOrdinaryQueue(t *testing.T) {
	dir := t.TempDir()
	queueFile := filepath.Join(dir, "tasks-"+bulkTestID+".dpapi")
	q := &transferQueue{ctx: context.Background(), file: queueFile, limits: limits{Parallel: 3}}
	q.items = []*transfer{
		{transferView: transferView{Key: bulkTestID, State: "done", transferSpec: transferSpec{Local: filepath.Join(dir, "normal")}}},
		{BulkID: bulkTestID, transferView: transferView{Key: bulkSecondID, State: "queued", transferSpec: transferSpec{Local: filepath.Join(dir, "bulk"), Upload: true}}},
	}
	if e := q.save(); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(queueFile+".bulk.db", []byte("corrupt"), 0600); e != nil {
		t.Fatal(e)
	}
	s := session{store: vault{file: filepath.Join(dir, "session"), queueID: bulkTestID}}
	got, e := s.transfers(context.Background(), request{Op: "jobs"})
	if e != nil {
		t.Fatal(e)
	}
	defer s.queue.release(false)
	jobs := got.([]transferView)
	if len(jobs) != 1 || jobs[0].Key != bulkTestID {
		t.Fatalf("ordinary jobs: %+v", jobs)
	}
	if _, e = s.transfers(context.Background(), request{Op: "bulkList"}); !errors.Is(e, errBulkStorage) {
		t.Fatalf("bulk list: %v", e)
	}
}
