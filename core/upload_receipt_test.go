package main

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
)

type pinnedReceiptEntry struct {
	drive.Entry
	id, parent, name, digest string
	size                     int64
	dir                      bool
}

func (e pinnedReceiptEntry) ID() string         { return e.id }
func (e pinnedReceiptEntry) ParentID() string   { return e.parent }
func (e pinnedReceiptEntry) Name() string       { return e.name }
func (e pinnedReceiptEntry) Size() int64        { return e.size }
func (e pinnedReceiptEntry) IsDir() bool        { return e.dir }
func (e pinnedReceiptEntry) ContentMD5() string { return e.digest }

type pinnedReceiptObserver struct {
	parent, leaf drive.Entry
	err          error
	reads        int
	path         string
}

func (o *pinnedReceiptObserver) ObserveTarget(_ context.Context, target string) (drive.Entry, drive.Entry, error) {
	o.reads++
	o.path = target
	return o.parent, o.leaf, o.err
}

func TestOrdinaryReceiptRequiresPinnedParentAndExactLeaf(t *testing.T) {
	digest := strings.Repeat("a", 32)
	task := &transfer{
		transferView: transferView{transferSpec: transferSpec{
			Upload: true, Family: "family1", Path: "target", Local: filepath.Join(t.TempDir(), "leaf.bin"), Size: 9,
		}},
		ReceiptPending: true, ReceiptParent: "original",
		Checkpoint: app.UploadCheckpoint{MD5: digest},
	}
	parent := pinnedReceiptEntry{id: "original", dir: true}
	leaf := pinnedReceiptEntry{id: "file", parent: "original", name: "leaf.bin", digest: digest, size: 9}
	for _, tc := range []struct {
		name, pinned string
		parent, leaf drive.Entry
		read         int
		verify       bool
	}{
		{"same", "original", parent, leaf, 1, true},
		{"legacy_unpinned", "", parent, leaf, 0, false},
		{"replaced_target", "original", pinnedReceiptEntry{id: "replacement", dir: true}, leaf, 1, false},
		{"wrong_leaf_parent", "original", parent, pinnedReceiptEntry{id: "file", parent: "replacement", name: "leaf.bin", digest: digest, size: 9}, 1, false},
		{"unknown_leaf_id", "original", parent, pinnedReceiptEntry{parent: "original", name: "leaf.bin", digest: digest, size: 9}, 1, false},
		{"absent", "original", parent, nil, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task.ReceiptParent = tc.pinned
			o := &pinnedReceiptObserver{parent: tc.parent, leaf: tc.leaf}
			_, err := reconcileOrdinaryUploadReceipt(context.Background(), o, task)
			if (err == nil) != tc.verify || (err != nil && !errors.Is(err, drive.ErrUploadUnconfirmed)) || o.reads != tc.read {
				t.Fatalf("verify=%v reads=%d err=%v", tc.verify, o.reads, err)
			}
			if o.reads != 0 && o.path != "target/leaf.bin" {
				t.Fatalf("observed wrong path: %q", o.path)
			}
		})
	}
}

func TestOrdinaryCommitGuardRejectsReplacedParentBeforeCommit(t *testing.T) {
	task := &transfer{}
	o := &pinnedReceiptObserver{parent: pinnedReceiptEntry{id: "original", dir: true}, err: fs.ErrNotExist}
	var parent string
	if err := task.checkFamilyUploadTarget(context.Background(), o, "target/leaf", &parent); err != nil || parent != "original" {
		t.Fatalf("did not pin selected parent: %q %v", parent, err)
	}
	o.parent = pinnedReceiptEntry{id: "replacement", dir: true}
	if err := task.checkFamilyUploadTarget(context.Background(), o, "target/leaf", &parent); !errors.Is(err, drive.ErrUploadParentChanged) || parent != "original" {
		t.Fatalf("parent replacement not stopped: %q %v", parent, err)
	}
}

func TestOrdinaryFamilyRootReceiptRequiresExactScopedRoot(t *testing.T) {
	digest := strings.Repeat("b", 32)
	task := &transfer{
		transferView:   transferView{transferSpec: transferSpec{Upload: true, Family: "100", Path: ".", Local: "leaf", Size: 5}},
		ReceiptPending: true, ReceiptParent: "family:100", Checkpoint: app.UploadCheckpoint{MD5: digest},
	}
	o := &pinnedReceiptObserver{
		parent: pinnedReceiptEntry{id: "family:100", dir: true},
		leaf:   pinnedReceiptEntry{id: "leaf-id", parent: "numeric-root-id", name: "leaf", size: 5, digest: digest},
	}
	if _, err := reconcileOrdinaryUploadReceipt(context.Background(), o, task); err != nil {
		t.Fatal(err)
	}
	task.Family = "200"
	if _, err := reconcileOrdinaryUploadReceipt(context.Background(), o, task); !errors.Is(err, drive.ErrUploadUnconfirmed) {
		t.Fatal("nonmatching family root was accepted", err)
	}
}
