package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
)

// An overwrite decision is valid for one attempt and one observed file only.
type collision struct{ info fs.FileInfo }

func (*collision) Error() string { return "destination exists" }
func (*collision) Unwrap() error { return fs.ErrExist }

func (t *transfer) finished() bool { return t.State == "done" || t.State == "skipped" }
func (t *transfer) targetName() string {
	if t.Upload && t.NewName != "" {
		return t.NewName
	}
	return filepath.Base(t.Local)
}
func (t *transfer) checkTarget(info fs.FileInfo, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		if t.replace != nil {
			return drive.ErrChanged
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fs.ErrExist
	}
	// Windows may defer the file ID lookup. Cache it before asking the user.
	if !t.Upload && !os.SameFile(info, info) {
		return fs.ErrPermission
	}
	old := t.replace
	if old != nil && old.Size() == info.Size() && old.ModTime().Equal(info.ModTime()) {
		if t.Upload {
			a, b := old.(drive.Entry), info.(drive.Entry)
			if a.ID() != "" && a.ID() == b.ID() && strings.EqualFold(contentMD5(a), contentMD5(b)) {
				return nil
			}
		} else if os.SameFile(old, info) {
			return nil
		}
	}
	return &collision{info}
}

type uploadTargetObserver interface {
	ObserveTarget(context.Context, string) (drive.Entry, drive.Entry, error)
}

// Bind this attempt to the folder first resolved at the canonical destination.
// A folder move/replacement must fail closed even when the new leaf is absent.
func (t *transfer) checkFamilyUploadTarget(ctx context.Context, d uploadTargetObserver, dest string, parentID *string) error {
	parent, item, err := d.ObserveTarget(ctx, dest)
	return t.checkFamilyUploadObservation(parent, item, err, parentID)
}

func (t *transfer) checkFamilyUploadObservation(parent, item drive.Entry, err error, parentID *string) error {
	if parent == nil {
		if *parentID != "" && errors.Is(err, fs.ErrNotExist) {
			return drive.ErrUploadParentChanged
		}
		if err != nil {
			return err
		}
		return drive.ErrUploadParentChanged
	}
	if !parent.IsDir() || parent.ID() == "" || (*parentID != "" && *parentID != parent.ID()) {
		return drive.ErrUploadParentChanged
	}
	if err := t.checkTarget(item, err); err != nil {
		return err
	}
	*parentID = parent.ID()
	return nil
}

func contentMD5(info fs.FileInfo) string {
	if hash, ok := info.(interface{ ContentMD5() string }); ok {
		return hash.ContentMD5()
	}
	return ""
}

func (q *transferQueue) resolve(t *transfer, op string) error {
	if t.State != "conflict" || t.Dir {
		return fs.ErrInvalid
	}
	old := *t
	switch op {
	case "skip":
		if !t.Upload {
			if err := removePart(t); err != nil {
				return err
			}
		}
		t.State = "skipped"
		t.Checkpoint = app.UploadCheckpoint{}
		t.Done = 0
	case "replace", "keepBoth":
		if op == "replace" {
			if t.observed == nil {
				return drive.ErrChanged
			}
			t.replace = t.observed
		} else {
			t.KeepBoth = true
			if t.Upload {
				t.Checkpoint = app.UploadCheckpoint{}
				t.Done = 0
			}
		}
		t.State = "queued"
	default:
		return fs.ErrInvalid
	}
	t.observed = nil
	t.Error = ""
	if err := q.save(); err != nil {
		*t = old
		return err
	}
	return nil
}

func (q *transferQueue) chooseName(ctx context.Context, d *drive.FS, t *transfer) error {
	if !t.Upload {
		if err := localParents(t, true); err != nil {
			return err
		}
	}
	name := t.targetName()
	ext := filepath.Ext(name)
	if ext == name {
		ext = ""
	}
	for i := 1; i <= 1000; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		candidate := fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
		local := filepath.Join(filepath.Dir(t.Local), candidate)
		var err error
		if t.Upload {
			_, err = d.StatContext(ctx, path.Join(t.Path, candidate))
		} else {
			_, err = os.Lstat(local)
		}
		if err == nil {
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		q.mu.Lock()
		taken := false
		for _, other := range q.items {
			if other == t || other.finished() || other.Upload != t.Upload {
				continue
			}
			if t.Upload && t.Family == other.Family && t.Path == other.Path && strings.EqualFold(other.targetName(), candidate) || !t.Upload && strings.EqualFold(other.Local, local) {
				taken = true
				break
			}
		}
		if !taken {
			if t.Upload {
				t.NewName = candidate
			} else {
				t.Local = local
			}
			t.KeepBoth = false
			err = q.save()
			q.mu.Unlock()
			return err
		}
		q.mu.Unlock()
	}
	return fs.ErrExist
}
