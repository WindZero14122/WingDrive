package main

import (
	"context"
	"path"
	"strings"
	"unicode"

	"github.com/gowsp/cloud189/pkg/drive"
)

func validReceiptParent(parent string) bool {
	return parent != "" && len(parent) <= 256 && strings.TrimSpace(parent) == parent &&
		strings.IndexFunc(parent, unicode.IsControl) == -1
}

// A legacy pending row without a parent ID cannot prove where its request was
// committed. Stay uncertain, with no content replay, directory creation, or
// inference based on an otherwise identical file under a mutable path.
func reconcileOrdinaryUploadReceipt(ctx context.Context, observer uploadTargetObserver, t *transfer) (drive.Entry, error) {
	if !t.ReceiptPending || !validReceiptParent(t.ReceiptParent) ||
		!validToken(t.Checkpoint.MD5) || ctx.Err() != nil {
		return nil, drive.ErrUploadUnconfirmed
	}
	parent, entry, err := observer.ObserveTarget(ctx, path.Join(t.Path, t.targetName()))
	if err != nil || ctx.Err() != nil || parent == nil || !parent.IsDir() || parent.ID() != t.ReceiptParent ||
		entry == nil || entry.ID() == "" || entry.IsDir() || entry.Name() != t.targetName() ||
		entry.Size() != t.Size || !strings.EqualFold(t.Checkpoint.MD5, contentMD5(entry)) {
		return nil, drive.ErrUploadUnconfirmed
	}

	// Family root is an account/family-scoped protocol address, not a
	// numeric folder ID. ObserveTarget uses StatChild scoped to that root.
	familyRoot := t.Family != "" && t.Path == "." && parent.ID() == "family:"+t.Family
	if !familyRoot && entry.ParentID() != t.ReceiptParent {
		return nil, drive.ErrUploadUnconfirmed
	}
	return entry, nil
}
