package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gowsp/cloud189/pkg/drive"
)

// Compare content with the cloud's MD5, never compare clocks across devices.
func syncDigest(ctx context.Context, local string) (string, error) {
	info, err := os.Lstat(local)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errUnsafeTree
	}
	f, err := os.Open(local)
	if err != nil {
		return "", err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", errUnsafeTree
	}
	h := md5.New()
	buf := make([]byte, 256<<10)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	end, err := f.Stat()
	if err != nil || info.Size() != end.Size() || !info.ModTime().Equal(end.ModTime()) {
		return "", drive.ErrChanged
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Include implied parent directories as well as empty directory tasks. Reject
// case aliases and file/directory collisions before submitting either direction.
func indexSync(root string, items []transferSpec, index map[string]transferSpec) error {
	for _, s := range items {
		if !within(root, s.Local) {
			return errUnsafeTree
		}
		for {
			key := strings.ToUpper(s.Local)
			if prev, ok := index[key]; ok && (prev.Local != s.Local || prev.Dir != s.Dir) {
				return errUnsafeTree
			}
			index[key] = s
			if s.Local == root {
				break
			}
			s.Local = filepath.Dir(s.Local)
			s.Dir = true
		}
	}
	return nil
}

func (q *transferQueue) scanSync(ctx context.Context, b *backupRule, d folderSource) (int, error) {
	if identity, err := backupIdentity(b.Local); err != nil || identity != b.Identity {
		return 0, errBackupRoot
	}
	up := folderPlan{remaining: maxJobs}
	down := folderPlan{remaining: maxJobs, digests: map[string]string{}}
	spec := transferSpec{Upload: true, Dir: true, Root: filepath.Dir(b.Local), Local: b.Local, Family: b.Family, Path: b.Path, Base: b.Path}
	if err := up.upload(ctx, spec, 0); err != nil {
		return 0, err
	}
	remote := path.Join(b.Path, filepath.Base(b.Local))
	e, err := d.StatContext(ctx, remote)
	if err == nil {
		if !e.IsDir() || e.ID() == "" {
			return 0, errUnsafeTree
		}
		spec.Upload, spec.Path, spec.ID, spec.Root = false, remote, e.ID(), b.Local
		if err = down.download(ctx, d, spec, 0); err != nil {
			return 0, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	local, cloud := map[string]transferSpec{}, map[string]transferSpec{}
	if err = indexSync(b.Local, up.tasks, local); err != nil {
		return 0, err
	}
	if err = indexSync(b.Local, down.tasks, cloud); err != nil {
		return 0, err
	}
	q.mu.Lock()
	common := maps.Clone(b.Common)
	pending := map[string]bool{}
	for _, t := range q.items {
		if !t.finished() {
			pending[strings.ToUpper(t.Local)] = true
		}
	}
	q.mu.Unlock()
	equal := map[string]string{}
	var todo []transferSpec
	for _, s := range up.tasks {
		key := strings.ToUpper(s.Local)
		if pending[key] || isPart(s.Local) {
			continue
		}
		other, exists := cloud[key]
		if !exists {
			todo = append(todo, s)
			continue
		}
		if s.Local != other.Local || s.Dir != other.Dir {
			return 0, errUnsafeTree
		}
		if s.Dir {
			continue
		}
		rel, _ := filepath.Rel(b.Local, s.Local)
		lh, err := syncDigest(ctx, s.Local)
		if err != nil {
			return 0, err
		}
		rh := down.digests[s.Local]
		switch {
		case lh == rh:
			equal[rel] = lh
		case lh == common[rel]:
			todo = append(todo, other)
		default:
			todo = append(todo, s)
		}
	}
	for _, s := range down.tasks {
		key := strings.ToUpper(s.Local)
		if pending[key] || isPart(s.Local) {
			continue
		}
		if prev, ok := local[key]; ok {
			if prev.Local != s.Local || prev.Dir != s.Dir {
				return 0, errUnsafeTree
			}
		} else {
			todo = append(todo, s)
		}
	}
	for key, a := range local {
		if c, ok := cloud[key]; ok && (a.Local != c.Local || a.Dir != c.Dir) {
			return 0, errUnsafeTree
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.rule(b.ID) != b || b.Paused {
		return 0, errBackupRule
	}
	prev := b.Common
	b.Common = maps.Clone(prev)
	if b.Common == nil {
		b.Common = map[string]string{}
	}
	maps.Copy(b.Common, equal)
	if len(todo) > 0 {
		err = q.enqueueFor(todo, b.ID)
	} else if !maps.Equal(prev, b.Common) {
		err = q.save()
	} else {
		err = nil
	}
	if err != nil {
		b.Common = prev
		return 0, err
	}
	if len(todo) > 0 {
		q.start()
	}
	return len(todo), nil
}

func isPart(file string) bool {
	name := strings.ToLower(filepath.Base(file))
	return strings.HasPrefix(name, ".wing-") && strings.HasSuffix(name, ".part")
}

// Reversing a conflict starts another exclusive attempt, never an overwrite.
func (q *transferQueue) reverseSync(t *transfer) error {
	if !t.TwoWay || t.Dir || t.State != "conflict" || t.observed == nil || t.NewName != "" || t.Done != 0 && !t.Upload {
		return fs.ErrInvalid
	}
	b := q.rule(t.BackupID)
	if b == nil {
		return errBackupRule
	}
	rel, err := filepath.Rel(b.Local, t.Local)
	if err != nil || !filepath.IsLocal(rel) {
		return errUnsafeTree
	}
	remote := path.Join(b.Path, filepath.Base(b.Local), filepath.ToSlash(rel))
	if t.Upload && path.Join(t.Path, t.targetName()) != remote || !t.Upload && t.Path != remote {
		return fs.ErrInvalid
	}
	spec := transferSpec{Family: t.Family, Local: t.Local, Path: remote, Base: b.Path, Root: b.Local}
	if t.Upload {
		e, ok := t.observed.(drive.Entry)
		if !ok {
			return fs.ErrInvalid
		}
		spec.ID, spec.Size = e.ID(), e.Size()
	} else {
		spec.Upload, spec.Path, spec.Root = true, path.Dir(remote), filepath.Dir(b.Local)
	}
	old := q.items
	q.items = make([]*transfer, 0, len(old))
	for _, job := range old {
		if job != t {
			q.items = append(q.items, job)
		}
	}
	if err := q.enqueueFor([]transferSpec{spec}, b.ID); err != nil {
		q.items = old
		return err
	}
	return nil
}
