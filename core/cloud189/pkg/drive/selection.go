package drive

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"strings"
)

var ErrChanged = errors.New("selection changed")
var ErrTransferUncertain = errors.New("checked transfer outcome uncertain")

type checkedTransferContextKey struct{}

// IsCheckedTransfer reports whether this is a non-replayable checked transfer.
func IsCheckedTransfer(ctx context.Context) bool {
	checked, _ := ctx.Value(checkedTransferContextKey{}).(bool)
	return checked
}

type Selection struct{ Name, ID string }

// Resolve once and pass the checked IDs to the batch API. A name alone can
// refer to a replacement file between selection and confirmation.
func (f *FS) ApplySelection(ctx context.Context, op, dir string, selected []Selection, to *FS, target string) error {
	return f.applySelection(ctx, op, dir, selected, to, target, "")
}

// ApplyCheckedTransfer uses the same checked source and dispatches the exact
// resolved destination ID, never a newly resolved directory after validation.
func (f *FS) ApplyCheckedTransfer(ctx context.Context, op, dir string, selected Selection, to *FS, target, expectedTargetID string) error {
	if (op != "copy" && op != "move") || expectedTargetID == "" {
		return fs.ErrInvalid
	}
	return f.applySelection(context.WithValue(ctx, checkedTransferContextKey{}, true), op, dir, []Selection{selected}, to, target, expectedTargetID)
}

func (f *FS) applySelection(ctx context.Context, op, dir string, selected []Selection, to *FS, target, expectedTargetID string) error {
	if len(selected) == 0 || !fs.ValidPath(dir) || to == nil {
		return fs.ErrInvalid
	}
	parent, err := f.StatContext(ctx, dir)
	if err != nil {
		return err
	}
	if !parent.IsDir() {
		return fs.ErrInvalid
	}
	entries, err := f.backend.List(ctx, parent, All)
	if err != nil {
		return err
	}
	byName := map[string]Entry{}
	for _, e := range entries {
		byName[e.Name()] = e
	}
	seen := map[string]bool{}
	files := make([]Entry, 0, len(selected))
	for _, s := range selected {
		e := byName[s.Name]
		if e == nil || s.ID == "" || s.ID != e.ID() || seen[s.ID] || path.Base(s.Name) != s.Name || !fs.ValidPath(s.Name) || s.Name == "." {
			return ErrChanged
		}
		seen[s.ID] = true
		files = append(files, e)
	}
	defer f.invalidate(parent)
	switch op {
	case "delete":
		return f.backend.Remove(ctx, files...)
	case "rename":
		if len(files) != 1 || !fs.ValidPath(target) || strings.TrimSpace(target) == "" || target == "." || strings.ContainsAny(target, `<>:"/\|?*`+"\x00") {
			return fs.ErrInvalid
		}
		if byName[target] != nil {
			return fs.ErrExist
		}
		return f.backend.Rename(ctx, files[0], target)
	case "copy", "move":
	default:
		return fs.ErrInvalid
	}
	if !fs.ValidPath(target) || strings.ContainsAny(target, "\\\x00") || op == "move" && to != f {
		return fs.ErrInvalid
	}
	if f == to {
		if dir == target {
			return fs.ErrInvalid
		}
		for _, e := range files {
			src := path.Join(dir, e.Name())
			if target == src || strings.HasPrefix(target, src+"/") {
				return fs.ErrInvalid
			}
		}
	}
	dest, err := to.StatContext(ctx, target)
	if err != nil {
		return err
	}
	if !dest.IsDir() {
		return fs.ErrInvalid
	}
	if expectedTargetID != "" && dest.ID() != expectedTargetID {
		return ErrChanged
	}
	children, err := to.backend.List(ctx, dest, All)
	if err != nil {
		return err
	}
	for _, e := range children {
		if expectedTargetID != "" && strings.EqualFold(e.Name(), files[0].Name()) {
			return fs.ErrExist
		}
		if src := byName[e.Name()]; src != nil && seen[src.ID()] {
			return fs.ErrExist
		}
	}
	defer to.invalidate(dest)
	if op == "move" {
		return f.backend.MoveWithOptions(ctx, dest, ConflictError, files...)
	}
	if f == to {
		return f.backend.CopyWithOptions(ctx, dest, ConflictError, files...)
	}
	if copier, ok := to.backend.(personalToFamilyCopier); ok {
		return copier.CopyFromPersonal(ctx, dest, files...)
	}
	if copier, ok := f.backend.(familyToPersonalCopier); ok {
		return copier.CopyToPersonal(ctx, dest, files...)
	}
	return fs.ErrInvalid
}
