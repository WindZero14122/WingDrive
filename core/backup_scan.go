package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"math"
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
	SourceChanged                                                       int
	StampLimit                                                          bool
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

// Reserve both the original source basename and the actual transfer destination:
// Keep Both can change the latter while the original upload is still active.
func backupReserved(items []*transfer) map[queueTarget]bool {
	m := map[queueTarget]bool{}
	for _, t := range items {
		if t.finished() {
			continue
		}
		m[t.destination()] = true
		if t.Upload {
			m[queueTarget{true, t.Family, t.Path, foldTarget(filepath.Base(t.Local))}] = true
		}
	}
	return m
}

// A v1 rule and all successful file stamps occupy one encrypted DB row
// (16 MiB limit). Reserve headroom for the AEAD and storage metadata, and
// account for not-yet-finished uploads before any new rows are queued.
var errBackupStampLimit = errors.New("backup stamp budget full")

const backupStampRowBudget = 8 << 20

func backupRowFits(b *backupRule, items []*transfer, specs []transferSpec, limit int) bool {
	clone := *b
	clone.Files = maps.Clone(b.Files)
	if clone.Files == nil {
		clone.Files = map[string][2]int64{}
	}
	charge := func(local string) bool {
		rel, e := filepath.Rel(b.Local, local)
		if e != nil || !filepath.IsLocal(rel) {
			return false
		}
		clone.Files[rel] = [2]int64{math.MinInt64, math.MinInt64}
		return true
	}
	for _, t := range items {
		if t.BackupID == b.ID && t.Upload && !t.finished() && !charge(t.Local) {
			return false
		}
	}
	for _, s := range specs {
		if !charge(s.Local) {
			return false
		}
	}
	raw, e := json.Marshal(clone)
	return e == nil && len(raw)+64 <= limit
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
	for _, t := range q.items {
		if t.BackupStampHeld && t.BackupID == id {
			q.mu.Unlock()
			r.StampLimit = true
			return r, nil
		}
	}
	after := b.ScanAfter
	before := false
	stamps := maps.Clone(b.Files)
	reserved := backupReserved(q.items)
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
		if after != "" && backupOrder(rel) <= after {
			before = true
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
	return q.commitBackupCycle(ctx, b, root, batch, r, after, before)
}
func backupOrder(rel string) string { return strings.ReplaceAll(filepath.ToSlash(rel), "/", "\x00") }
func (q *transferQueue) commitBackupBatch(ctx context.Context, b *backupRule, root *os.File, batch []backupLeaf, r backupScanReport) (backupScanReport, error) {
	return q.commitBackupCycle(ctx, b, root, batch, r, "", false)
}
func (q *transferQueue) commitBackupCycle(ctx context.Context, b *backupRule, root *os.File, batch []backupLeaf, r backupScanReport, after string, before bool) (backupScanReport, error) {
	id := b.ID
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.rule(id) != b || b.ScanAfter != after {
		return r, errBackupRule
	}
	if e := ctx.Err(); e != nil {
		return r, e
	}
	check, e := backupOpenRoot(b.Local, b.Identity)
	if e != nil {
		return r, errBackupRoot
	}
	defer check.Close()
	for _, t := range q.items {
		if t.BackupStampHeld && t.BackupID == id {
			r.StampLimit = true
			r.Pending = false
			return r, nil
		}
	}
	reserved := backupReserved(q.items)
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
		// The rule root remains pinned separately. A descendant moving,
		// locking or becoming a link is a leaf failure, not a rule failure.
		f, key := root, b.Identity
		if rel != "." {
			f, key, e = backupOpenAt(root, rel, true)
			if e != nil {
				if errors.Is(e, errBackupLink) {
					r.Links++
				} else {
					r.SourceChanged++
				}
				continue
			}
		}
		info, statErr := f.Stat()
		if rel != "." {
			f.Close()
		}
		if statErr != nil || key != s.backupSourceID || info.IsDir() != s.Dir || (!s.Dir && !info.Mode().IsRegular()) || backupStamp(info) != leaf.stamp {
			r.SourceChanged++
			continue
		}
		s.backupSourceInfo = info
		specs = append(specs, s)
	}
	nextCursor := ""
	if r.Pending && len(batch) > 0 {
		rel, _ := filepath.Rel(b.Local, batch[len(batch)-1].spec.Local)
		nextCursor = backupOrder(rel)
	} else if before {
		r.Pending = true
	}
	if len(specs) == 0 {
		if nextCursor != after {
			b.ScanAfter = nextCursor
			if e = q.save(); e != nil {
				b.ScanAfter = after
				return r, e
			}
		}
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
			if need > 0 && e == nil && ok && v == [2]int64{t.Size, t.Modified} && t.BackupID == id && !t.BackupStampHeld && t.State == "done" {
				need--
				continue
			}
			next = append(next, t)
		}
		q.items = next
	}
	n := min(len(specs), maxJobs-len(q.items))
	if n < len(specs) {
		if n > 0 {
			rel, _ := filepath.Rel(b.Local, specs[n-1].Local)
			nextCursor = backupOrder(rel)
		}
		r.Pending = true
	}
	if n == 0 {
		q.items = old
		return r, nil
	}
	b.ScanAfter = nextCursor
	if !backupRowFits(b, q.items, specs[:n], backupStampRowBudget) {
		b.ScanAfter = after
		q.items = old
		r.StampLimit = true
		r.Pending = false
		return r, nil
	}
	if e = q.enqueueFor(specs[:n], id); e != nil {
		b.ScanAfter = after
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
