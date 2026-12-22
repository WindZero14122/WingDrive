package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const backupBatch = 256
const backupSiblingLimit = 65536

type backupScanReport struct {
	Added, Links, Names, Conflicts, Unreadable, TooWide, TooDeep, Other int
	Pending                                                             bool
}
type backupLeaf struct {
	spec  transferSpec
	stamp [2]int64
}

func backupSafeNames(names []string, r *backupScanReport) []string {
	hits := map[string]int{}
	for _, n := range names {
		hits[foldTarget(n)]++
	}
	safe := names[:0]
	for _, n := range names {
		if !safeComponent(n) {
			r.Names++
			continue
		}
		if hits[foldTarget(n)] != 1 {
			r.Conflicts++
			continue
		}
		safe = append(safe, n)
	}
	slices.Sort(safe)
	return safe
}
func backupStamp(info fs.FileInfo) [2]int64 {
	n := info.Size()
	if info.IsDir() {
		n = 0
	}
	return [2]int64{n, info.ModTime().UnixNano()}
}
func (q *transferQueue) scanBackup(ctx context.Context, id string) (int, error) {
	r, e := q.scanBackupReport(ctx, id)
	return r.Added, e
}
func (q *transferQueue) scanBackupReport(ctx context.Context, id string) (r backupScanReport, err error) {
	q.mu.Lock()
	b := q.rule(id)
	if b == nil || b.Paused || b.TwoWay {
		q.mu.Unlock()
		return r, errBackupRule
	}
	stamps := maps.Clone(b.Files)
	reserved := map[queueTarget]bool{}
	for _, t := range q.items {
		if !t.finished() {
			reserved[t.destination()] = true
		}
	}
	q.mu.Unlock()
	root, e := backupOpenRoot(b.Local, b.Identity)
	if e != nil {
		return r, e
	}
	defer root.Close()
	var batch []backupLeaf
	skip := func(e error) {
		if errors.Is(e, errBackupLink) {
			r.Links++
		} else {
			r.Unreadable++
		}
	}
	add := func(rel, remote, identity string, i fs.FileInfo) {
		s := transferSpec{Upload: true, Dir: i.IsDir(), Root: filepath.Dir(b.Local), Base: b.Path, Family: b.Family, Path: remote, Local: filepath.Join(b.Local, rel), backupSourceID: identity}
		stamp := backupStamp(i)
		s.backupSourceStamp = stamp
		if v, ok := stamps[rel]; ok && v == stamp {
			return
		}
		if reserved[queueTarget{true, b.Family, remote, foldTarget(filepath.Base(s.Local))}] {
			return
		}
		if len(batch) >= backupBatch {
			r.Pending = true
			return
		}
		batch = append(batch, backupLeaf{s, stamp})
	}
	var walk func(*os.File, string, string, string, int) error
	walk = func(dir *os.File, rel, remote, identity string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 128 {
			r.TooDeep++
			return nil
		}
		// Read the complete sibling set before choosing any names. Never choose
		// an arbitrary winner, even at the batch boundary.
		var names []string
		for len(names) <= backupSiblingLimit {
			if e := ctx.Err(); e != nil {
				return e
			}
			page, e := dir.Readdirnames(512)
			names = append(names, page...)
			if errors.Is(e, io.EOF) {
				break
			}
			if e != nil {
				return e
			}
		}
		if len(names) > backupSiblingLimit {
			r.TooWide++
			return nil
		}
		if len(names) == 0 {
			i, e := dir.Stat()
			if e != nil {
				return e
			}
			add(rel, remote, identity, i)
			return nil
		}
		names = backupSafeNames(names, &r)
		dest := path.Join(remote, filepath.Base(dir.Name()))
		for _, n := range names {
			if err := ctx.Err(); err != nil {
				return err
			}
			if strings.HasPrefix(n, ".wing-") && strings.HasSuffix(n, ".part") {
				r.Other++
				continue
			}
			f, key, e := backupOpenAt(dir, n, true)
			if e != nil {
				skip(e)
				continue
			}
			i, e := f.Stat()
			if e == nil {
				switch {
				case i.IsDir():
					e = walk(f, filepath.Join(rel, n), dest, key, depth+1)
				case i.Mode().IsRegular():
					add(filepath.Join(rel, n), dest, key, i)
				default:
					r.Other++
				}
			}
			f.Close()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e != nil {
				skip(e)
			}
			if r.Pending {
				return nil
			}
		}
		return nil
	}
	if e = walk(root, ".", b.Path, b.Identity, 0); e != nil {
		return r, e
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.rule(id) != b {
		return r, errBackupRule
	}
	if e = ctx.Err(); e != nil {
		return r, e
	}
	clear(reserved)
	for _, t := range q.items {
		if !t.finished() {
			reserved[t.destination()] = true
		}
	}
	var specs []transferSpec
	for _, leaf := range batch {
		s := leaf.spec
		rel, e := filepath.Rel(b.Local, s.Local)
		if e != nil || !filepath.IsLocal(rel) {
			return r, errBackupRoot
		}
		if v, ok := b.Files[rel]; ok && v == leaf.stamp {
			continue
		}
		if reserved[queueTarget{true, b.Family, s.Path, foldTarget(filepath.Base(s.Local))}] {
			continue
		}
		specs = append(specs, s)
	}
	if len(specs) == 0 {
		return r, nil
	}
	// Recycle only this rule's recorded successful rows when queue space is
	// needed. Unrelated history and all unsettled rows are left untouched.
	old := q.items
	if need := len(old) + len(specs) - maxJobs; need > 0 {
		next := make([]*transfer, 0, len(old))
		for _, t := range old {
			rel, e := filepath.Rel(b.Local, t.Local)
			v, ok := b.Files[rel]
			if need > 0 && e == nil && ok && v == [2]int64{t.Size, t.Modified} && t.BackupID == id && t.State == "done" {
				need--
				continue
			}
			next = append(next, t)
		}
		q.items = next
	}
	n := min(len(specs), maxJobs-len(q.items))
	if n < len(specs) {
		r.Pending = true
	}
	if n == 0 {
		q.items = old
		return r, nil
	}
	if e = q.enqueueFor(specs[:n], id); e != nil {
		q.items = old
		return r, e
	}
	r.Added = n
	q.start()
	return r, nil
}
func backupSource(t *transfer) (*os.File, string, error) {
	root, e := backupOpenRoot(t.BackupFolder, t.BackupIdentity)
	if e != nil {
		return nil, "", e
	}
	rel, e := filepath.Rel(t.BackupFolder, t.Local)
	if e != nil || !filepath.IsLocal(rel) {
		root.Close()
		return nil, "", errBackupRoot
	}
	f, key := root, t.BackupIdentity
	if rel != "." {
		f, key, e = backupOpenAt(root, rel, true)
		root.Close()
		if e != nil {
			return nil, "", e
		}
	}
	if t.BackupSourceID != "" && key != t.BackupSourceID {
		f.Close()
		return nil, "", errBackupRoot
	}
	return f, key, nil
}
