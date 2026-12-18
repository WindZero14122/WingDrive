package main

import (
	"context"
	"io/fs"
	"testing"
	"time"

	"github.com/gowsp/cloud189/pkg/drive"
)

type deferredSizedReceipt struct{ receiptFile }

func (deferredSizedReceipt) Size() int64 { return 32 }

func deferredReceiptFixture(t *testing.T) (*transferQueue, *bulkWindows, bulkGroup, *transfer) {
	t.Helper()
	q, b := testBulkQueue(t)
	g := bulkFixtureGroup(t, b)
	g.Family, g.ScanComplete = "family", true
	if err := b.saveGroup(g); err != nil {
		t.Fatal(err)
	}
	row := bulkFixtureRow(g, 1)
	if err := b.insertBatch(g, []*transfer{row, bulkFixtureRow(g, 2)}); err != nil {
		t.Fatal(err)
	}
	row.State, row.BulkCommit, row.BulkCommitParent = "failed", bulkTestID, "pinned"
	if err := b.storeItem(row); err != nil {
		t.Fatal(err)
	}
	return q, b, g, row
}

func waitDeferredReceipt(t *testing.T, b *bulkWindows, key string) {
	t.Helper()
	for expires := time.Now().Add(4 * time.Second); time.Now().Before(expires); {
		b.q.mu.Lock()
		pending := b.receipts[key] != nil
		b.q.mu.Unlock()
		if !pending {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("deferred receipt did not terminate")
}

func TestDeferredFamilyReceiptDoesNotReserveUploadSlotAndPersists(t *testing.T) {
	q, b, g, row := deferredReceiptFixture(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	name := row.targetName()
	observer := receiptObserver(func(ctx context.Context, _ string) (drive.Entry, drive.Entry, error) {
		close(entered)
		select {
		case <-release:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		return treeEntry{name: "pinned", dir: true}, deferredSizedReceipt{receiptFile{observedUploadFile{treeEntry{name: name}}, bulkTestID}}, nil
	})
	q.mu.Lock()
	q.limits.Parallel = 1
	b.scheduleReceiptWithDelay(row, observer, 0)
	// Mutation of the discarded shadow's scalar identity cannot alter the stored expectation.
	key := row.Key
	row.NewName = "not-the-committed-name"
	q.mu.Unlock()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("observer did not enter")
	}
	q.mu.Lock()
	if err := b.admit(); err != nil || len(q.items) != 1 || q.items[0].Key == key || q.items[0].cancel != nil {
		q.mu.Unlock()
		t.Fatalf("normal upload could not reserve first slot while receipt blocked: %v", err)
	}
	q.mu.Unlock()
	close(release)
	waitDeferredReceipt(t, b, key)
	_, b = reopenBulk(t, b)
	defer closeBulk(t, b)
	got, err := b.item(g.ID, key)
	if err != nil || got.State != "done" || got.Done != got.Size || got.Error != "" || len(b.receipts) != 0 {
		t.Fatalf("result not durable or unexpected replay: %+v %v", got, err)
	}
}

func TestDeferredFamilyReceiptHonorsPauseSkipDiscardAndAccountClose(t *testing.T) {
	for _, action := range []string{"pause", "skip", "discard", "leave"} {
		t.Run(action, func(t *testing.T) {
			q, b, g, row := deferredReceiptFixture(t)
			// Remove the queued sibling from this test only so discard is eligible.
			sibling := bulkFixtureRow(g, 2)
			sibling.State = "skipped"
			if err := b.storeItem(sibling); err != nil {
				t.Fatal(err)
			}
			entered := make(chan struct{})
			exited := make(chan struct{})
			obs := receiptObserver(func(ctx context.Context, _ string) (drive.Entry, drive.Entry, error) {
				close(entered)
				defer close(exited)
				<-ctx.Done()
				// Simulate a just-returned positive response racing cancellation.
				return treeEntry{name: "pinned", dir: true}, deferredSizedReceipt{receiptFile{observedUploadFile{treeEntry{name: row.targetName()}}, bulkTestID}}, nil
			})
			q.mu.Lock()
			b.scheduleReceiptWithDelay(row, obs, 0)
			q.mu.Unlock()
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("observer did not enter")
			}
			actionDone := make(chan error, 1)
			go func() {
				if action == "leave" {
					actionDone <- q.release(false)
					return
				}
				q.mu.Lock()
				defer q.mu.Unlock()
				switch action {
				case "pause":
					_, err := b.command(request{Op: "bulkPause", ID: g.ID})
					actionDone <- err
				case "skip":
					actionDone <- b.changeItem(g, request{ItemID: row.Key, Action: "skip"})
				case "discard":
					actionDone <- b.discardGroup(g)
				}
			}()
			select {
			case err := <-actionDone:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("operation deadlocked")
			}
			select {
			case <-exited:
			case <-time.After(time.Second):
				t.Fatal("observation not cancelled promptly")
			}
			waitDeferredReceipt(t, b, row.Key)
			if action == "leave" {
				_, b = reopenBulk(t, b)
			}
			defer closeBulk(t, b)
			got, err := b.item(g.ID, row.Key)
			switch action {
			case "discard":
				if !isAbsentReceiptRow(err) {
					t.Fatalf("discard revived: %+v %v", got, err)
				}
			case "skip":
				if err != nil || got.State != "skipped" {
					t.Fatalf("skip lost: %+v %v", got, err)
				}
			default:
				if err != nil || got.State != "failed" {
					t.Fatalf("cancelled receipt changed: %+v %v", got, err)
				}
			}
		})
	}
}

func isAbsentReceiptRow(err error) bool { return err == fs.ErrNotExist }

func TestDeferredFamilyReceiptsAreBoundedAndNotRestored(t *testing.T) {
	q, b, g, first := deferredReceiptFixture(t)
	rows := []*transfer{first}
	for n := 3; n < 3+maxDeferredReceipts; n++ {
		row := bulkFixtureRow(g, n)
		if err := b.insertBatch(g, []*transfer{row}); err != nil {
			t.Fatal(err)
		}
		row.State, row.BulkCommit, row.BulkCommitParent = "failed", bulkTestID, "pinned"
		if err := b.storeItem(row); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	calls := make(chan struct{}, len(rows))
	observer := receiptObserver(func(ctx context.Context, _ string) (drive.Entry, drive.Entry, error) {
		calls <- struct{}{}
		<-ctx.Done()
		return nil, nil, ctx.Err()
	})
	q.mu.Lock()
	for _, row := range rows {
		b.scheduleReceiptWithDelay(row, observer, 0)
	}
	n := len(b.receipts)
	q.mu.Unlock()
	if n != maxDeferredReceipts {
		t.Fatalf("scheduled %d deferred probes", n)
	}
	for j := 0; j < maxDeferredReceiptNetwork; j++ {
		select {
		case <-calls:
		case <-time.After(time.Second):
			t.Fatal("expected active network reader")
		}
	}
	select {
	case <-calls:
		t.Fatal("read concurrency limit exceeded")
	case <-time.After(30 * time.Millisecond):
	}
	q.mu.Lock()
	if err := q.save(); err != nil {
		q.mu.Unlock()
		t.Fatal(err)
	}
	q.mu.Unlock()
	if err := q.release(false); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		waitDeferredReceipt(t, b, row.Key)
	}
	_, b = reopenBulk(t, b)
	defer closeBulk(t, b)
	if len(b.receipts) != 0 {
		t.Fatal("restored auto-probes after account release")
	}
	for _, row := range rows {
		failed, err := b.item(g.ID, row.Key)
		if err != nil || failed.State != "failed" || failed.BulkCommit != bulkTestID {
			t.Fatalf("pending receipt lost: %+v %v", failed, err)
		}
	}
}
