package main

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"time"

	"github.com/gowsp/cloud189/pkg/drive"
)

var familyReceiptDelays = []time.Duration{250 * time.Millisecond, 750 * time.Millisecond}

// Recheck only a temporarily absent leaf under the persisted commit parent.
// Legacy pending receipts are handled by the original single read-only check.
func reconcileFamilyReceipt(ctx context.Context, d uploadTargetObserver, t *transfer, delays []time.Duration) error {
	return reconcileFamilyReceiptWithin(ctx, d, t, delays, 5*time.Second)
}

func reconcileFamilyReceiptWithin(ctx context.Context, d uploadTargetObserver, t *transfer, delays []time.Duration, budget time.Duration) error {
	if t.BulkCommitParent == "" || !validToken(t.BulkCommit) {
		return errBulkReceipt
	}
	defer drive.TimeUploadStage(ctx, drive.UploadReceipt)()
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	dest := path.Join(t.Path, t.targetName())
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return errBulkReceipt
		}
		parent, entry, err := d.ObserveTarget(ctx, dest)
		if ctx.Err() != nil || parent == nil || !parent.IsDir() || parent.ID() != t.BulkCommitParent {
			return errBulkReceipt
		}
		if err == nil {
			if entry != nil && entry.ID() != "" && entry.Name() == t.targetName() && bulkCommitMatches(t, entry) {
				return nil
			}
			return errBulkReceipt
		}
		if entry != nil || !errors.Is(err, fs.ErrNotExist) || attempt >= len(delays) {
			return errBulkReceipt
		}
		timer := time.NewTimer(delays[attempt])
		select {
		case <-ctx.Done():
			timer.Stop()
			return errBulkReceipt
		case <-timer.C:
		}
	}
}
