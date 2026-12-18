package main

import (
	"context"
	"time"

	"github.com/gowsp/cloud189/pkg/app"
)

const maxDeferredReceipts = 8
const maxDeferredReceiptNetwork = 2

type deferredReceipt struct {
	task   transfer
	cancel context.CancelFunc
}

func (b *bulkWindows) scheduleReceipt(t *transfer, observer uploadTargetObserver) {
	b.scheduleReceiptWithDelay(t, observer, 3*time.Second)
}

// The queue mutex owns admission, cancellation, and applying an outcome.
// A deferred observation never reserves a transfer slot or survives restart.
func (b *bulkWindows) scheduleReceiptWithDelay(t *transfer, observer uploadTargetObserver, delay time.Duration) {
	if b.q.ctx.Err() != nil || b.receipts[t.Key] != nil || len(b.receipts) >= maxDeferredReceipts {
		return
	}
	if b.receiptRow(t) == nil {
		return
	}
	if b.receipts == nil {
		b.receipts = make(map[string]*deferredReceipt)
		b.receiptNetwork = make(chan struct{}, maxDeferredReceiptNetwork)
	}
	snapshot := &deferredReceipt{task: *t}
	ctx, cancel := context.WithTimeout(b.q.ctx, 16*time.Second)
	snapshot.cancel = cancel
	b.receipts[t.Key] = snapshot
	go b.checkDeferredReceipt(familyUploadTiming(ctx, &snapshot.task), snapshot, observer, delay, b.receiptNetwork)
}

func (b *bulkWindows) receiptRow(expected *transfer) *transfer {
	group, ok := b.groups[expected.BulkID]
	if !ok || b.store == nil || !b.transferRunnable(group.ID) || !bulkIdentity(group, expected) {
		return nil
	}
	for _, job := range b.q.items {
		if job.Key == expected.Key {
			return nil
		}
	}
	row, err := b.item(group.ID, expected.Key)
	if err != nil || row.State != "failed" || row.BulkCommit != expected.BulkCommit ||
		row.BulkCommitParent == "" || row.BulkCommitParent != expected.BulkCommitParent ||
		row.Path != expected.Path || row.Family != expected.Family || row.Local != expected.Local ||
		row.NewName != expected.NewName || row.Size != expected.Size || row.Modified != expected.Modified ||
		!bulkIdentity(group, row) {
		return nil
	}
	return row
}

func (b *bulkWindows) checkDeferredReceipt(ctx context.Context, item *deferredReceipt, observer uploadTargetObserver, delay time.Duration, network chan struct{}) {
	var confirmed bool
	defer func() {
		b.q.mu.Lock()
		defer b.q.mu.Unlock()
		if b.receipts[item.task.Key] != item {
			return
		}
		defer delete(b.receipts, item.task.Key)
		defer item.cancel()
		if !confirmed || ctx.Err() != nil {
			return
		}
		row := b.receiptRow(&item.task)
		if row == nil {
			return
		}
		row.State, row.Error, row.Done = "done", "", row.Size
		row.Checkpoint = app.UploadCheckpoint{}
		if err := b.storeItem(row); err != nil {
			b.storeErr = err
		}
	}()

	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	select {
	case <-ctx.Done():
		return
	case network <- struct{}{}:
	}
	defer func() { <-network }()
	b.q.mu.Lock()
	ready := ctx.Err() == nil && b.receipts[item.task.Key] == item && b.receiptRow(&item.task) != nil
	b.q.mu.Unlock()
	if !ready {
		return
	}
	const budget = 10 * time.Second
	confirmed = reconcileFamilyReceiptWithin(ctx, observer, &item.task, []time.Duration{2 * time.Second, 3 * time.Second}, budget) == nil
}

func (b *bulkWindows) cancelReceipts(groupID, key string) {
	for id, receipt := range b.receipts {
		if (groupID == "" || receipt.task.BulkID == groupID) && (key == "" || key == id) {
			receipt.cancel()
		}
	}
}
