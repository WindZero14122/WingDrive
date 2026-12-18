package main

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"time"

	"github.com/gowsp/cloud189/pkg/drive"
)

type receiptObserver func(context.Context, string) (drive.Entry, drive.Entry, error)

func (f receiptObserver) ObserveTarget(ctx context.Context, dest string) (drive.Entry, drive.Entry, error) {
	return f(ctx, dest)
}

type receiptFile struct {
	observedUploadFile
	digest string
}

func (f receiptFile) ContentMD5() string { return f.digest }

func TestFamilyReceiptOnlyRechecksAbsenceInPinnedParent(t *testing.T) {
	const md5 = "11111111111111111111111111111111"
	const leaf = "file.txt"
	parent := treeEntry{name: "original", dir: true}
	entry := receiptFile{observedUploadFile{treeEntry{name: leaf}}, md5}
	for _, tc := range []struct {
		name         string
		pin          string
		first        error
		found        drive.Entry
		actualParent drive.Entry
		cancel       bool
		wantCalls    int
		ok           bool
	}{
		{"transient leaf absence", "original", fs.ErrNotExist, entry, parent, false, 2, true},
		{"persistent absence", "original", fs.ErrNotExist, nil, parent, false, 3, false},
		{"missing original parent", "original", fs.ErrNotExist, entry, nil, false, 1, false},
		{"replaced parent", "original", nil, entry, treeEntry{name: "replacement", dir: true}, false, 1, false},
		{"legacy unpinned receipt", "", nil, entry, parent, false, 0, false},
		{"wrong digest", "original", nil, receiptFile{entry.observedUploadFile, "22222222222222222222222222222222"}, parent, false, 1, false},
		{"wrong name", "original", nil, receiptFile{observedUploadFile{treeEntry{name: "other.txt"}}, md5}, parent, false, 1, false},
		{"non-absence cloud failure", "original", fs.ErrPermission, entry, parent, false, 1, false},
		{"cancel during first lookup", "original", fs.ErrNotExist, entry, parent, true, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			item := &transfer{BulkCommit: md5, BulkCommitParent: tc.pin, transferView: transferView{transferSpec: transferSpec{Local: leaf, Path: "dest", Size: entry.Size()}}}
			calls := 0
			observer := receiptObserver(func(_ context.Context, dest string) (drive.Entry, drive.Entry, error) {
				calls++
				if dest != "dest/file.txt" {
					t.Fatalf("wrong queried path: %s", dest)
				}
				if tc.cancel {
					cancel()
				}
				if calls == 1 && tc.first != nil || tc.found == nil {
					return tc.actualParent, nil, tc.first
				}
				return tc.actualParent, tc.found, nil
			})
			err := reconcileFamilyReceipt(ctx, observer, item, []time.Duration{0, 0})
			if calls != tc.wantCalls || (err == nil) != tc.ok || err != nil && !errors.Is(err, errBulkReceipt) {
				t.Fatalf("calls %d, err %v", calls, err)
			}
		})
	}
}
