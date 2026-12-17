package main

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"time"

	"github.com/gowsp/cloud189/pkg/drive"
)

type familyUploadObserverFunc func() (drive.Entry, drive.Entry, error)

func (f familyUploadObserverFunc) ObserveTarget(context.Context, string) (drive.Entry, drive.Entry, error) {
	return f()
}

type observedUploadFile struct{ treeEntry }

func (observedUploadFile) Mode() fs.FileMode  { return 0600 }
func (observedUploadFile) ModTime() time.Time { return time.Unix(42, 0) }

func TestFamilyUploadGuardRevalidatesParentAndNewConflict(t *testing.T) {
	ctx := context.Background()
	task := &transfer{transferView: transferView{transferSpec: transferSpec{Upload: true}}}
	var expectedParent string
	parent := "original"
	var file drive.Entry
	var lookupError error = fs.ErrNotExist
	lookup := familyUploadObserverFunc(func() (drive.Entry, drive.Entry, error) {
		if parent == "" {
			return nil, nil, lookupError
		}
		return treeEntry{name: parent, dir: true}, file, lookupError
	})
	check := func() error {
		return task.checkFamilyUploadTarget(ctx, lookup, "target/file.txt", &expectedParent)
	}
	if err := check(); err != nil || expectedParent != "original" {
		t.Fatalf("bind original directory: %s, %v", expectedParent, err)
	}
	parent = "replacement"
	if err := check(); !errors.Is(err, drive.ErrUploadParentChanged) || expectedParent != "original" {
		t.Fatalf("rebound to a different folder before commit: %s, %v", expectedParent, err)
	}
	parent = ""
	if err := check(); !errors.Is(err, drive.ErrUploadParentChanged) {
		t.Fatalf("removed/renamed path was not rejected: %v", err)
	}
	parent = "original"
	file = observedUploadFile{treeEntry{name: "file.txt"}}
	lookupError = nil
	var conflict *collision
	if err := check(); !errors.As(err, &conflict) || conflict.info != file {
		t.Fatalf("fresh collision was not preserved: %v", err)
	}
	task.replace = file
	if err := check(); err != nil {
		t.Fatalf("explicit, unchanged overwrite was not honored: %v", err)
	}
	file = observedUploadFile{treeEntry{name: "replacement-identity"}}
	if err := check(); !errors.As(err, &conflict) || conflict.info != file {
		t.Fatalf("replacement with the same size/time was not rejected: %v", err)
	}
}
