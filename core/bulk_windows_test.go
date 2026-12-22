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
	cp := app.UploadCheckpoint{UploadID: "test-receipt", MD5: bulkTestID, Parent: "p", Parts: -1, PlanVersion: 1, SliceBytes: 50 << 20, SourceBytes: 49150705091, Completed: 937, Scope: "/person", SourceName: "synthetic"}
	q.items[0].Checkpoint = cp
	q.items[0].BulkCommit = bulkTestID
	q.items[0].BulkCommitParent = "test-parent-identity"
	q.items[0].State = "running"
	if e := q.save(); e != nil {
		t.Fatal(e)
	}
	q, b = reopenBulk(t, b)
	if t0 := q.items[0]; t0.State != "queued" || t0.Checkpoint != cp || t0.BulkCommit != bulkTestID || t0.BulkCommitParent != "test-parent-identity" {
		t.Fatalf("%+v", t0)
	}
	// Flushing a receipt failure must preserve its parent after shadow removal.
	q.items[0].State = "failed"
	if e := b.flush(); e != nil || len(q.items) != 0 {
		t.Fatalf("failed shadow was not flushed: %d, %v", len(q.items), e)
	}
	q, b = reopenBulk(t, b)
	row, e := b.item(g.ID, rows[1].Key)
	if e != nil || row.BulkCommitParent != "test-parent-identity" || row.Checkpoint != cp {
		t.Fatalf("manifest lost commit parent: %+v, %v", row, e)
	}
	if e := b.changeItem(g, request{ItemID: row.Key, Action: "retry"}); e != nil {
		t.Fatal(e)
	}
	if e := b.admit(); e != nil || len(q.items) != 1 || q.items[0].BulkCommitParent != "test-parent-identity" {
		t.Fatalf("re-admission lost commit parent: %d, %v", len(q.items), e)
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

func TestBulkResumeLegacyLimitAndReachNewLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("500,000-row Windows scale regression")
	}
	_, b := testBulkQueue(t)
	g := bulkFixtureGroup(t, b)
	const legacyLimit = 100000
	insert := func(first, end int) {
		t.Helper()
		for from := first; from < end; from += bulkScanBatch {
			rows := make([]*transfer, 0, bulkScanBatch)
			for i := from; i < min(end, from+bulkScanBatch); i++ {
				rows = append(rows, bulkFixtureRow(g, i))
			}
			if err := b.insertBatch(g, rows); err != nil {
				t.Fatal(err)
			}
		}
	}
	insert(0, legacyLimit)
	done := bulkFixtureRow(g, 0)
	done.State = "done"
	if err := b.storeItem(done); err != nil {
		t.Fatal(err)
	}
	failed := bulkFixtureRow(g, 1)
	failed.State = "failed"
	if err := b.storeItem(failed); err != nil {
		t.Fatal(err)
	}
	g.Error = "批量任务已达到 10 万项安全上限，已停止收录新文件。"
	if err := b.saveGroup(g); err != nil {
		t.Fatal(err)
	}
	// Mimic the previous version's schema, then close and reload its manifest.
	if err := b.store.db.exec("DROP INDEX items_group_seq"); err != nil {
		t.Fatal(err)
	}
	if err := b.q.save(); err != nil {
		t.Fatal(err)
	}
	_, b = reopenBulk(t, b)
	g = b.groups[g.ID]
	if _, err := b.command(request{Op: "bulkResume", ID: g.ID}); err != nil {
		t.Fatal(err)
	}
	g = b.groups[g.ID]
	if g.Error != "" || g.Paused || g.ScanComplete {
		t.Fatalf("did not resume the existing partial scan: %+v", g)
	}
	// An on-disk rescan restarts at the beginning. A repeated prefix must
	// preserve terminal states and cannot consume the expanded quota twice.
	insert(0, maxBulkFiles-1)
	if err := b.insertBatch(g, []*transfer{bulkFixtureRow(g, maxBulkFiles-1), bulkFixtureRow(g, maxBulkFiles)}); !errors.Is(err, errBulkLimit) {
		t.Fatalf("last batch should retain its in-limit prefix: %v", err)
	}
	atLimit, err := b.counts(g.ID)
	if err != nil || atLimit.Total != maxBulkFiles || atLimit.Done != 1 || atLimit.Failed != 1 {
		t.Fatalf("at limit %+v: %v", atLimit, err)
	}
	if err := b.insertBatch(g, []*transfer{bulkFixtureRow(g, maxBulkFiles-1)}); err != nil {
		t.Fatalf("revisiting a known row must still work at the limit: %v", err)
	}
	if err := b.insertBatch(g, []*transfer{bulkFixtureRow(g, maxBulkFiles)}); !errors.Is(err, errBulkLimit) {
		t.Fatalf("expected limit rejection, got %v", err)
	}
	if err := b.q.save(); err != nil {
		t.Fatal(err)
	}
	_, b = reopenBulk(t, b)
	stats, err := b.counts(g.ID)
	if err != nil || stats != atLimit {
		t.Fatalf("cached counts diverged from durable manifest: %+v vs %+v, %v", atLimit, stats, err)
	}
	last, err := b.detail(g, request{Offset: maxBulkFiles - 1, Count: 2})
	if err != nil || len(last.Items) != 1 || last.Items[0].Key != bulkFixtureRow(g, maxBulkFiles-1).Key || last.NextOffset != -1 {
		t.Fatalf("last page %+v: %v", last, err)
	}
	rejected, err := b.item(g.ID, bulkFixtureRow(g, maxBulkFiles).Key)
	if rejected != nil || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("over-limit row survived rollback: %+v, %v", rejected, err)
	}
	closeBulk(t, b)
}

func TestBulkCountsDoNotMoveWhenFlushRollsBack(t *testing.T) {
	q, b := testBulkQueue(t)
	g := bulkFixtureGroup(t, b)
	row := bulkFixtureRow(g, 0)
	if err := b.insertBatch(g, []*transfer{row}); err != nil {
		t.Fatal(err)
	}
	row.State = "done"
	missing := bulkFixtureRow(g, 1)
	missing.State = "done"
	q.items = []*transfer{row, missing}
	if err := b.flush(); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected second row to abort transaction, got %v", err)
	}
	counts, err := b.counts(g.ID)
	if err != nil || counts.Total != 1 || counts.Done != 0 {
		t.Fatalf("counts moved after rollback: %+v, %v", counts, err)
	}
	fromDB, err := b.item(g.ID, row.Key)
	if err != nil || fromDB.State != "queued" {
		t.Fatalf("row changed despite rollback: %+v, %v", fromDB, err)
	}
	closeBulk(t, b)
}

func TestBulkLimitStopsScanningButDrainsAdmittedRows(t *testing.T) {
	q, b := testBulkQueue(t)
	g := bulkFixtureGroup(t, b)
	if err := b.insertBatch(g, []*transfer{bulkFixtureRow(g, 0), bulkFixtureRow(g, 1)}); err != nil {
		t.Fatal(err)
	}
	g.Error = "limit reached"
	if err := b.saveGroup(g); err != nil {
		t.Fatal(err)
	}
	if err := b.admit(); err != nil || len(q.items) != 0 {
		t.Fatalf("legacy error must wait for manual resume, got %d rows, %v", len(q.items), err)
	}
	g.ScanLimit = maxBulkFiles
	if err := b.saveGroup(g); err != nil {
		t.Fatal(err)
	}
	if b.scanRunnable(g.ID) {
		t.Fatal("limited group reopened its scan")
	}
	progress, err := b.summary(g)
	if err != nil || progress.State != "running" || progress.ScanLimit != maxBulkFiles || progress.Error == "" {
		t.Fatalf("draining state %+v, %v", progress, err)
	}
	if err := b.admit(); err != nil || len(q.items) != 2 {
		t.Fatalf("limited group should continue uploads; admitted %d, %v", len(q.items), err)
	}
	if _, err := b.command(request{Op: "bulkPause", ID: g.ID}); err != nil {
		t.Fatal(err)
	}
	if b.transferRunnable(g.ID) {
		t.Fatal("paused group admitted further uploads")
	}
	if _, err := b.command(request{Op: "bulkResume", ID: g.ID}); err != nil {
		t.Fatal(err)
	}
	if b.scanRunnable(g.ID) || !b.transferRunnable(g.ID) {
		t.Fatal("same-cap resume should only unpause existing uploads")
	}
	for _, row := range q.items {
		// Resume goes through the real queue worker gate. This isolated fixture
		// has no session; reaching the login failure proves it was eligible.
		if row.State != "failed" || row.Error == "" {
			t.Fatalf("worker did not pick up limited task: %+v", row)
		}
		row.State = "done"
	}
	if err := b.flush(); err != nil {
		t.Fatal(err)
	}
	g = b.groups[g.ID]
	progress, err = b.summary(g)
	if err != nil || progress.State != "failed" || progress.Done != 2 || progress.Error == "" {
		t.Fatalf("drained but incomplete result %+v, %v", progress, err)
	}
	g.ScanLimit--
	if err := b.saveGroup(g); err != nil {
		t.Fatal(err)
	}
	if b.scanRunnable(g.ID) {
		t.Fatal("a larger cap must not resume scanning automatically")
	}
	if _, err := b.command(request{Op: "bulkResume", ID: g.ID}); err != nil || !b.scanRunnable(g.ID) {
		t.Fatalf("explicit resume with new room must restart scanning: %v", err)
	}
	closeBulk(t, b)
}

func TestBulkSummaryTrafficDoesNotPersistOrAffectCounts(t *testing.T) {
	q, b := testBulkQueue(t)
	g := bulkFixtureGroup(t, b)
	row := bulkFixtureRow(g, 0)
	if err := b.insertBatch(g, []*transfer{row}); err != nil {
		t.Fatal(err)
	}
	body := q.uploadBodyReader(q.ctx, row, strings.NewReader("sample"))
	buf := make([]byte, 6)
	if n, err := body.Read(buf); n != len(buf) || err != nil {
		t.Fatalf("read = %d, %v", n, err)
	}
	stats, err := b.summary(g)
	if err != nil || stats.UploadBytes != 6 || stats.Total != 1 || stats.Done != 0 {
		t.Fatalf("stats %+v: %v", stats, err)
	}
	if err := q.save(); err != nil {
		t.Fatal(err)
	}
	_, b = reopenBulk(t, b)
	stats, err = b.summary(g)
	if err != nil || stats.UploadBytes != 0 || stats.Total != 1 || stats.Done != 0 {
		t.Fatalf("stats on new helper %+v: %v", stats, err)
	}
	closeBulk(t, b)
}
