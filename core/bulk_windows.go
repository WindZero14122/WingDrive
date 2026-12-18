package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/gowsp/cloud189/pkg/app"
)

const bulkWindow = 400
const maxBulkGroups = 32
const maxBulkFiles = 500000
const bulkScanBatch = 250

var errBulkPaused = errors.New("bulk scan paused")

const bulkSourceV1 = "source-v1"
const maxSourceScanVisits = 2 * maxBulkFiles

type bulkGroup struct {
	SourcePolicy                      string `json:",omitempty"`
	SourceLocal                       string `json:",omitempty"` // on disk only: older readers reject filtered records
	ID, Local, Family, Path, Identity string
	Paused, ScanComplete              bool
	Error                             string
	// Older failures have no recorded limit and require explicit resume.
	ScanLimit int
}

type bulkSummary struct {
	SourceOnly                                      bool `json:",omitempty"`
	ID, Name, Local, Family, Path, State, Error     string
	Scanned, Total, Done, Failed, Conflict, Skipped int
	ScanLimit                                       int
	UploadBytes                                     int64
}

type bulkDetails struct {
	Items             []bulkDetailItem
	NextOffset, Total int
}

type bulkDetailItem struct {
	transferView
	Actions        []string
	ReceiptPending bool
}

func bulkActions(t *transfer) []string {
	actions := []string{}
	if t.State != "failed" && t.State != "conflict" {
		return actions
	}
	actions = append(actions, "retry", "skip")
	if t.State == "conflict" && !t.Dir && t.BulkCommit == "" {
		actions = append(actions, "keepBoth")
		if t.BulkConfirm != nil {
			actions = append(actions, "replace")
		}
	}
	return actions
}

type bulkWindows struct {
	q        *transferQueue
	file     string
	store    *bulkDB
	groups   map[string]bulkGroup
	scanning map[string]bool
	storeErr error
	// The queue mutex owns all manifest writes and these derived counts.
	stats          map[string]bulkSummary
	receipts       map[string]*deferredReceipt
	receiptNetwork chan struct{}
}

func openBulk(q *transferQueue) (bulkRuntime, error) {
	b := &bulkWindows{q: q, file: q.file + ".bulk.db", groups: map[string]bulkGroup{}, scanning: map[string]bool{}, stats: map[string]bulkSummary{}}
	store, err := openBulkDB(b.file, false)
	if errors.Is(err, fs.ErrNotExist) {
		for _, item := range q.items {
			if item.BulkID != "" {
				return nil, errQueue
			}
		}
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	b.store = store
	if err = b.loadGroups(); err != nil {
		store.db.close()
		return nil, err
	}
	for _, t := range q.items {
		if t.BulkID == "" {
			continue
		}
		g, ok := b.groups[t.BulkID]
		if !ok || !bulkIdentity(g, t) {
			store.db.close()
			return nil, errQueue
		}
		row, e := b.item(t.BulkID, t.Key)
		if e != nil || row.Local != t.Local || row.Modified != t.Modified || row.Size != t.Size {
			store.db.close()
			return nil, errQueue
		}
		if row.State != "queued" {
			// A crash can leave an old pending shadow in the queue after the
			// final manifest outcome was persisted. It must not run.
			t.State = row.State
		} else if g.Paused && t.State == "queued" {
			t.State = "paused"
		} else if !g.Paused && t.State == "paused" {
			// The durable group command may have succeeded immediately
			// before the legacy queue shadow could save its new state.
			t.State = "queued"
		}
	}
	return b, nil
}

func bulkIdentity(g bulkGroup, t *transfer) bool {
	rel, err := filepath.Rel(g.Local, t.Local)
	expectedPath := g.Path
	if rel != "." {
		expectedPath = path.Join(g.Path, filepath.Base(g.Local), filepath.ToSlash(filepath.Dir(rel)))
	}
	return err == nil && filepath.IsLocal(rel) && t.BulkID == g.ID && t.Upload &&
		t.Key == bulkChildKey(g.ID, rel) && t.Family == g.Family &&
		t.Root == filepath.Dir(g.Local) && t.Base == g.Path &&
		t.Path == expectedPath &&
		(rel != "." || t.Path == g.Path && t.Dir)
}

func bulkChildKey(id, relative string) string {
	digest := sha256.Sum256([]byte(id + "\x00" + foldTarget(filepath.ToSlash(relative))))
	return hex.EncodeToString(digest[:16])
}

func (b *bulkWindows) loadGroups() error {
	return b.store.db.selectBulk("SELECT id,data FROM groups", nil, func(s queueStmt) error {
		id, e := s.blob(0, 32)
		if e != nil || !validToken(string(id)) || len(b.groups) >= maxBulkGroups {
			return errQueue
		}
		raw, e := s.blob(1, maxQueueRow)
		if e != nil {
			return e
		}
		var g bulkGroup
		if b.store.read("group."+string(id), raw, &g) != nil || g.ID != string(id) ||
			!fs.ValidPath(g.Path) || strings.ContainsAny(g.Path, "\\\x00") || g.Identity == "" {
			return errQueue
		}
		switch g.SourcePolicy {
		case "":
			if g.SourceLocal != "" {
				return errQueue
			}
		case bulkSourceV1:
			if g.Local != "" || !filepath.IsAbs(g.SourceLocal) {
				return errQueue
			}
			g.Local, g.SourceLocal = g.SourceLocal, ""
		default:
			return errQueue
		}
		if !filepath.IsAbs(g.Local) {
			return errQueue
		}
		b.groups[g.ID] = g
		return nil
	})
}

func (b *bulkWindows) saveGroup(g bulkGroup) error {
	onDisk := g
	switch g.SourcePolicy {
	case "":
	case bulkSourceV1:
		// Older clients ignore JSON fields they don't know. Leaving Local
		// blank makes their absolute-path check reject the bulk store rather
		// than resume this filtered task as an unfiltered upload.
		onDisk.Local, onDisk.SourceLocal = "", g.Local
	default:
		return errQueue
	}
	raw, err := b.store.seal("group."+g.ID, onDisk)
	if err != nil {
		return err
	}
	if err = b.store.db.exec("INSERT OR REPLACE INTO groups VALUES (?,?)", []byte(g.ID), raw); err != nil {
		return err
	}
	b.groups[g.ID] = g
	return nil
}

func (b *bulkWindows) groupIDs() []string {
	ids := make([]string, 0, len(b.groups))
	for id := range b.groups {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (b *bulkWindows) storeItem(t *transfer) error {
	return b.storeItemWithStats(t, b.stats)
}

// pending may be a transaction-local map. Do not publish a new count before
// a batch commits; a later row or the commit itself can still fail.
func (b *bulkWindows) storeItemWithStats(t *transfer, pending map[string]bulkSummary) error {
	counts, ok := pending[t.BulkID]
	if !ok {
		var err error
		counts, err = b.counts(t.BulkID)
		if err != nil {
			return err
		}
	}
	var before string
	err := b.store.db.selectBulk("SELECT st FROM items WHERE gid=? AND k=?", [][]byte{[]byte(t.BulkID), []byte(t.Key)}, func(s queueStmt) error {
		value, e := s.blob(0, 12)
		before = string(value)
		return e
	})
	if err != nil {
		return err
	}
	if !counts.addState(before, -1) || !counts.addState(t.State, 1) {
		return errQueue
	}
	raw, err := b.store.seal("item."+t.BulkID+"."+t.Key, t)
	if err != nil {
		return err
	}
	if err = b.store.db.exec("UPDATE items SET st=?, data=? WHERE gid=? AND k=?", []byte(t.State), raw, []byte(t.BulkID), []byte(t.Key)); err != nil {
		return err
	}
	pending[t.BulkID] = counts
	return nil
}

func (b *bulkWindows) insertBatch(g bulkGroup, rows []*transfer) error {
	if len(rows) == 0 {
		return nil
	}
	count, err := b.counts(g.ID)
	if err != nil {
		return err
	}

	limitHit := false
	err = b.store.tx(func() error {
		s, err := b.store.db.prepare("INSERT OR IGNORE INTO items(gid,k,st,data) VALUES (?,?,?,?)")
		if err != nil {
			return err
		}
		defer s.close()
		for _, t := range rows {
			if count.Total == maxBulkFiles {
				current, e := b.item(g.ID, t.Key)
				if errors.Is(e, fs.ErrNotExist) {
					// Retain rows from this batch that fit before stopping.
					// Revisiting only old rows need not fail the scan.
					limitHit = true
					return nil
				}
				if e != nil {
					return e
				}
				if current.Local != t.Local {
					return errDuplicate
				}
				continue
			}
			raw, err := b.store.seal("item."+g.ID+"."+t.Key, t)
			if err != nil {
				return err
			}
			if err = s.run([]byte(g.ID), []byte(t.Key), []byte(t.State), raw); err != nil {
				return err
			}
			if b.store.db.changedOne() {
				if !count.addState(t.State, 1) {
					return errQueue
				}
			} else {
				current, err := b.item(g.ID, t.Key)
				if err != nil {
					return err
				}
				if current.Local != t.Local {
					// Windows can enable case-sensitive directories. The cloud
					// name is case-insensitive; never silently combine sources.
					return errDuplicate
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	b.stats[g.ID] = count
	if limitHit {
		return errBulkLimit
	}
	return nil
}

func (b *bulkWindows) decodeItem(gid string, s queueStmt) (*transfer, error) {
	k, e := s.blob(0, 32)
	if e != nil {
		return nil, e
	}
	st, e := s.blob(1, 12)
	if e != nil {
		return nil, e
	}
	raw, e := s.blob(2, maxQueueRow)
	if e != nil {
		return nil, e
	}
	var t transfer
	g, ok := b.groups[gid]
	if !ok || b.store.read("item."+gid+"."+string(k), raw, &t) != nil ||
		string(k) != t.Key || string(st) != t.State || !validToken(t.Key) || !bulkIdentity(g, &t) {
		return nil, errQueue
	}
	return &t, nil
}

func (b *bulkWindows) item(gid, key string) (*transfer, error) {
	var t *transfer
	err := b.store.db.selectBulk("SELECT k,st,data FROM items WHERE gid=? AND k=?", [][]byte{[]byte(gid), []byte(key)}, func(s queueStmt) (err error) {
		t, err = b.decodeItem(gid, s)
		return
	})
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, fs.ErrNotExist
	}
	return t, nil
}

func (r *bulkSummary) addState(state string, delta int) bool {
	// Queued includes all active shadows. Only terminal results move counts.
	n := r.Total - r.Done - r.Failed - r.Conflict - r.Skipped
	var stateCount *int
	switch state {
	case "queued":
		stateCount = &n
	case "done":
		stateCount = &r.Done
	case "failed":
		stateCount = &r.Failed
	case "conflict":
		stateCount = &r.Conflict
	case "skipped":
		stateCount = &r.Skipped
	default:
		return false
	}
	if *stateCount+delta < 0 {
		return false
	}
	*stateCount += delta
	r.Total += delta
	r.Scanned = r.Total
	return true
}

func (b *bulkWindows) counts(id string) (bulkSummary, error) {
	if r, ok := b.stats[id]; ok {
		return r, nil
	}
	r := bulkSummary{}
	if b.store == nil {
		return r, nil
	}
	e := b.store.db.selectBulk("SELECT st, CAST(count(*) AS TEXT) FROM items WHERE gid=? GROUP BY st", [][]byte{[]byte(id)}, func(s queueStmt) error {
		st, err := s.blob(0, 12)
		if err != nil {
			return err
		}
		n, err := s.blob(1, 9)
		if err != nil {
			return err
		}
		count, err := strconv.Atoi(string(n))
		if err != nil || count < 0 {
			return errQueue
		}
		if !r.addState(string(st), count) {
			return errQueue
		}
		return nil
	})
	if r.Total > maxBulkFiles {
		return r, errQueue
	}
	if e == nil {
		b.stats[id] = r
	}
	return r, e
}

func (b *bulkWindows) summary(g bulkGroup) (bulkSummary, error) {
	r, e := b.counts(g.ID)
	if e != nil {
		return r, e
	}
	r.ID, r.Local, r.Family, r.Path, r.Name, r.Error = g.ID, g.Local, g.Family, g.Path, filepath.Base(g.Local), g.Error
	r.ScanLimit = g.ScanLimit
	r.SourceOnly = g.SourcePolicy == bulkSourceV1
	r.UploadBytes = b.q.traffic.bulkUpload[g.ID]
	switch {
	case b.storeErr != nil:
		r.State, r.Error = "failed", "无法保存批量清单，已暂停提交。"
	case g.Error != "" && g.ScanLimit == 0:
		r.State = "failed"
	case g.Paused:
		r.State = "paused"
		if b.scanning[g.ID] {
			r.State = "pausing"
		}
		for _, t := range b.q.items {
			if t.BulkID == g.ID && t.cancel != nil {
				r.State = "pausing"
				break
			}
		}
	case g.ScanLimit != 0:
		// A full manifest stops scanning, not already accepted uploads.
		r.State = "running"
		if r.Done+r.Failed+r.Conflict+r.Skipped >= r.Total {
			r.State = "failed"
		}
	case !g.ScanComplete:
		r.State = "scanning"
	case r.Done+r.Failed+r.Conflict+r.Skipped < r.Total:
		r.State = "running"
		if len(b.q.items) >= maxJobs {
			r.Error = "普通传输队列已满；清除已完成的普通记录后会自动续传。"
		}
	case r.Failed+r.Conflict > 0:
		r.State = "attention"
	default:
		r.State = "done"
	}
	return r, nil
}

func (b *bulkWindows) detail(g bulkGroup, r request) (bulkDetails, error) {
	res := bulkDetails{Items: []bulkDetailItem{}, NextOffset: -1}
	if r.Offset < 0 || r.Offset > maxBulkFiles || r.Count < 0 || r.Count > 100 {
		return res, fs.ErrInvalid
	}
	size := r.Count
	if size == 0 {
		size = 50
	}
	stats, e := b.counts(g.ID)
	if e != nil {
		return res, e
	}
	res.Total = stats.Total
	where := "gid=?"
	args := [][]byte{[]byte(g.ID)}
	switch r.StateFilter {
	case "":
	case "failed", "conflict":
		where = "gid=? AND st=?"
		args = append(args, []byte(r.StateFilter))
		if r.StateFilter == "failed" {
			res.Total = stats.Failed
		} else {
			res.Total = stats.Conflict
		}
	default:
		return res, fs.ErrInvalid
	}
	args = append(args, bulkNumber(size), bulkNumber(r.Offset))
	active := map[string]*transfer{}
	for _, t := range b.q.items {
		if t.BulkID == g.ID {
			active[t.Key] = t
		}
	}
	e = b.store.db.selectBulk("SELECT k,st,data FROM items WHERE "+where+" ORDER BY seq LIMIT CAST(? AS INTEGER) OFFSET CAST(? AS INTEGER)", args, func(s queueStmt) error {
		t, e := b.decodeItem(g.ID, s)
		if e != nil {
			return e
		}
		if child := active[t.Key]; child != nil && t.State == "queued" {
			t = child
		}
		res.Items = append(res.Items, bulkDetailItem{t.view(), bulkActions(t), t.BulkCommit != "" && (t.State == "failed" || t.State == "paused")})
		return nil
	})
	if r.Offset+len(res.Items) < res.Total {
		res.NextOffset = r.Offset + len(res.Items)
	}
	return res, e
}

// Caller holds the queue mutex. Check the original folder request before
// expanding it into ordinary jobs, so a filtered upload cannot be restarted
// through the unfiltered small-folder path.
func (b *bulkWindows) guardOrdinaryFolderUpload(tasks []transferSpec) error {
	for _, task := range tasks {
		if !task.Upload || !filepath.IsAbs(task.Local) {
			continue
		}
		for _, g := range b.groups {
			if g.SourcePolicy == "" || !strings.EqualFold(g.Local, filepath.Clean(task.Local)) ||
				g.Family != task.Family || !strings.EqualFold(g.Path, task.Path) {
				continue
			}
			sum, err := b.summary(g)
			if err != nil {
				return err
			}
			if sum.State != "done" {
				return errBulkSourceMode
			}
		}
	}
	return nil
}

func (b *bulkWindows) startGroup(r request) (bulkSummary, error) {
	fail := bulkSummary{}
	if !validToken(r.ID) || r.ID != strings.ToLower(r.ID) || !filepath.IsAbs(r.Local) ||
		!fs.ValidPath(r.Path) || strings.ContainsAny(r.Path, "\\\x00") || len(r.Family) > 64 ||
		strings.ContainsAny(r.Family, "/\\\x00") {
		return fail, fs.ErrInvalid
	}
	r.Local = filepath.Clean(r.Local)
	if r.Local == filepath.Dir(r.Local) || !safeComponent(filepath.Base(r.Local)) {
		return fail, errUnsafeTree
	}
	policy := ""
	if r.Op == "bulkSourceStart" {
		policy = bulkSourceV1
	} else if r.SourceOnly || r.PreviewIdentity != "" {
		return fail, fs.ErrInvalid
	}
	identity, e := backupIdentity(r.Local)
	if policy != "" && (e != nil || r.PreviewIdentity == "" || r.PreviewIdentity != identity) {
		return fail, errBulkSourcePreviewStale
	}
	if e != nil {
		return fail, e
	}
	same := func(g bulkGroup) bool {
		return strings.EqualFold(g.Local, r.Local) && g.Identity == identity && g.Family == r.Family && g.Path == r.Path
	}
	if g, ok := b.groups[r.ID]; ok {
		if !same(g) {
			return fail, fs.ErrInvalid
		}
		if g.SourcePolicy != policy {
			return fail, errBulkSourceMode
		}
		b.q.start()
		return b.summary(g)
	}
	for _, id := range b.groupIDs() {
		g := b.groups[id]
		sameTarget := strings.EqualFold(g.Local, r.Local) && g.Family == r.Family && strings.EqualFold(g.Path, r.Path)
		// A replaced local root must not make a conflicting-mode group
		// disappear from the guard while its old transfer is still active.
		if !same(g) && !(sameTarget && (g.SourcePolicy != "" || policy != "")) {
			continue
		}
		sum, e := b.summary(g)
		if e != nil {
			return fail, e
		}
		if sum.State != "done" {
			if !same(g) || g.SourcePolicy != policy {
				return fail, errBulkSourceMode
			}
			b.q.start()
			return sum, nil
		}
	}
	if policy != "" {
		// A small regular folder upload might already occupy this same
		// destination, despite not having a bulk group.
		for _, item := range b.q.items {
			if item.BulkID != "" || !item.Upload || item.finished() || item.Family != r.Family ||
				!strings.EqualFold(item.Base, r.Path) || !strings.EqualFold(item.Root, filepath.Dir(r.Local)) {
				continue
			}
			if rel, err := filepath.Rel(r.Local, item.Local); err == nil && filepath.IsLocal(rel) {
				return fail, errBulkSourceMode
			}
		}
	}
	if len(b.groups) >= maxBulkGroups {
		return fail, errBulkLimit
	}
	if b.store == nil {
		b.store, e = openBulkDB(b.file, true)
		if e != nil {
			return fail, e
		}
	}
	g := bulkGroup{ID: r.ID, Local: r.Local, Family: r.Family, Path: r.Path, Identity: identity, SourcePolicy: policy}
	if e = b.saveGroup(g); e != nil {
		return fail, e
	}
	b.q.start()
	return b.summary(g)
}

func (b *bulkWindows) command(r request) (any, error) {
	if r.Op == "bulkStart" || r.Op == "bulkSourceStart" {
		return b.startGroup(r)
	}
	if r.Op == "bulkList" {
		b.q.start()
		result := []bulkSummary{}
		for _, id := range b.groupIDs() {
			item, err := b.summary(b.groups[id])
			if err != nil {
				return nil, err
			}
			result = append(result, item)
		}
		return result, nil
	}
	g, ok := b.groups[r.ID]
	if !ok {
		return nil, fs.ErrNotExist
	}
	switch r.Op {
	case "bulkDetail":
		return b.detail(g, r)
	case "bulkDiscard":
		return true, b.discardGroup(g)
	case "bulkPause", "bulkResume":
		if r.Op == "bulkResume" && g.Paused {
			if b.scanning[g.ID] {
				return nil, errRunning
			}
			for _, t := range b.q.items {
				if t.BulkID == g.ID && t.cancel != nil {
					return nil, errRunning
				}
			}
		}
		g.Paused = r.Op == "bulkPause"
		if !g.Paused && g.ScanLimit < maxBulkFiles {
			g.Error = ""
			g.ScanLimit = 0
		}
		if e := b.saveGroup(g); e != nil {
			return nil, e
		}
		if g.Paused {
			b.cancelReceipts(g.ID, "")
		}
		for _, t := range b.q.items {
			if t.BulkID != g.ID {
				continue
			}
			if g.Paused && t.cancel != nil {
				t.State = "pausing"
				t.cancel()
			}
			if g.Paused && t.cancel == nil && t.State == "queued" {
				t.State = "paused"
			}
			if !g.Paused && t.cancel == nil && t.State == "paused" {
				t.State = "queued"
			}
		}
		if e := b.q.save(); e != nil {
			return nil, e
		}
	case "bulkItem":
		if e := b.changeItem(g, r); e != nil {
			return nil, e
		}
	default:
		return nil, fs.ErrInvalid
	}
	// A failed flush/admission may be retried after the operator frees disk.
	b.storeErr = nil
	b.q.start()
	return b.summary(b.groups[g.ID])
}

func (b *bulkWindows) discardGroup(g bulkGroup) error {
	sum, e := b.summary(g)
	if e != nil {
		return e
	}
	if b.scanning[g.ID] || sum.State == "running" || sum.State == "scanning" || sum.State == "pausing" {
		return errRunning
	}
	for _, t := range b.q.items {
		if t.BulkID == g.ID && t.cancel != nil {
			return errRunning
		}
	}
	// Remove all stopped shadows durably first, so a crash cannot leave
	// a runnable shadow without its parent. No user files are affected.
	old := b.q.items
	b.q.items = slices.DeleteFunc(slices.Clone(old), func(t *transfer) bool { return t.BulkID == g.ID })
	if len(old) != len(b.q.items) {
		if e = b.q.save(); e != nil {
			b.q.items = old
			return e
		}
	}
	e = b.store.tx(func() error {
		if e := b.store.db.exec("DELETE FROM items WHERE gid=?", []byte(g.ID)); e != nil {
			return e
		}
		return b.store.db.exec("DELETE FROM groups WHERE id=?", []byte(g.ID))
	})
	if e != nil {
		return e
	}
	b.cancelReceipts(g.ID, "")
	delete(b.groups, g.ID)
	delete(b.stats, g.ID)
	delete(b.q.traffic.bulkUpload, g.ID)
	if b.storeErr != nil {
		b.storeErr = nil
	}
	b.q.start()
	return nil
}

func (b *bulkWindows) changeItem(g bulkGroup, r request) error {
	if !validToken(r.ItemID) {
		return fs.ErrInvalid
	}
	for _, t := range b.q.items {
		if t.BulkID == g.ID && t.Key == r.ItemID {
			return errRunning
		}
	}
	t, e := b.item(g.ID, r.ItemID)
	if e != nil {
		return e
	}
	if t.State != "failed" && t.State != "conflict" {
		return fs.ErrInvalid
	}
	if !slices.Contains(bulkActions(t), r.Action) {
		if r.Action == "replace" && t.State == "conflict" && t.BulkConfirm == nil {
			return errBulkUnverified
		}
		return fs.ErrInvalid
	}
	t.Error = ""
	switch r.Action {
	case "skip":
		t.State = "skipped"
		t.Checkpoint = app.UploadCheckpoint{}
		t.Done = 0
	case "retry", "keepBoth", "replace":

		t.BulkReplace = r.Action == "replace"
		t.KeepBoth = r.Action == "keepBoth"
		if t.KeepBoth || t.BulkReplace {
			t.Checkpoint = app.UploadCheckpoint{}
			t.Done = 0
		}
		t.State = "queued"
	default:
		return fs.ErrInvalid
	}
	if err := b.storeItem(t); err != nil {
		return err
	}
	b.cancelReceipts(g.ID, t.Key)
	return nil
}

func (b *bulkWindows) scanRunnable(id string) bool {
	g, ok := b.groups[id]
	return ok && !g.Paused && g.ScanLimit == 0 && g.Error == "" && b.storeErr == nil
}

func (b *bulkWindows) transferRunnable(id string) bool {
	g, ok := b.groups[id]
	return ok && !g.Paused && (g.Error == "" || g.ScanLimit != 0) && b.storeErr == nil
}

func (b *bulkWindows) canLeave(forget bool) error {
	if b.store == nil {
		return nil
	}
	for _, id := range b.groupIDs() {
		if b.scanning[id] {
			return errRunning
		}
		g := b.groups[id]
		sum, e := b.summary(g)
		if e != nil {
			return e
		}
		if sum.State != "done" && (forget || sum.State == "running" || sum.State == "scanning") {
			return errRunning
		}
	}
	return nil
}

func (b *bulkWindows) leave(forget bool) error {
	b.cancelReceipts("", "")
	if b.store == nil {
		return nil
	}
	b.store.db.close()
	b.store = nil
	clear(b.stats)
	if forget {
		if e := bulkFileSafe(b.file); e != nil {
			return e
		}
		return os.Remove(b.file)
	}
	return nil
}

func (b *bulkWindows) verifySource(t *transfer) error {
	b.q.mu.Lock()
	g, ok := b.groups[t.BulkID]
	b.q.mu.Unlock()
	if !ok || !bulkIdentity(g, t) {
		return errUnsafeTree
	}
	id, e := backupIdentity(g.Local)
	if e != nil || id != g.Identity {
		return errBackupRoot
	}
	if g.SourcePolicy != "" && t.Local != g.Local {
		// Revalidate descendant ancestors before handing the file to the
		// worker; a directory replaced by a junction after scanning must
		// not redirect a staged path outside the selected tree.
		if _, e := backupIdentity(filepath.Dir(t.Local)); e != nil {
			return e
		}
	}
	p, e := syscall.UTF16PtrFromString(t.Local)
	if e != nil {
		return e
	}
	attr, e := syscall.GetFileAttributes(p)
	if e != nil {
		return e
	}
	if attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errUnsafeTree
	}
	return nil
}

// pump is called with q.mu held and never performs a network operation.
func (b *bulkWindows) pump() {
	if b.store == nil || b.storeErr != nil || b.q.ctx.Err() != nil {
		return
	}
	if e := b.flush(); e != nil {
		b.storeErr = e
		return
	}
	if len(b.q.credentials) == 0 {
		return
	}
	if len(b.scanning) == 0 {
		for _, id := range b.groupIDs() {
			g := b.groups[id]
			if b.scanRunnable(id) && !g.ScanComplete {
				b.scanning[id] = true
				go b.scan(g)
				break
			}
		}
	}
	if e := b.admit(); e != nil {
		b.storeErr = e
	}
}

// A queued manifest row is deliberately NOT advanced on admission. If the
// queue save was lost, it remains eligible. If saved, the stable key prevents
// admission again. Terminal state reaches the manifest before removing a job.
func (b *bulkWindows) admit() error {
	active := map[string]bool{}
	targets := map[queueTarget]bool{}
	for _, t := range b.q.items {
		if t.BulkID != "" {
			active[t.Key] = true
		}
		if !t.finished() {
			targets[t.destination()] = true
		}
	}
	room := min(maxJobs-len(b.q.items), bulkWindow-len(active))
	if room <= 0 {
		return nil
	}
	var add []*transfer
	for _, gid := range b.groupIDs() {
		if room <= 0 {
			break
		}
		if !b.transferRunnable(gid) {
			continue
		}
		var page []*transfer
		err := b.store.db.selectBulk("SELECT k,st,data FROM items WHERE gid=? AND st=? ORDER BY seq LIMIT CAST(? AS INTEGER)",
			[][]byte{[]byte(gid), []byte("queued"), bulkNumber(bulkWindow + room)}, func(s queueStmt) error {
				t, err := b.decodeItem(gid, s)
				if err != nil {
					return err
				}
				page = append(page, t)
				return nil
			})
		if err != nil {
			return err
		}
		for _, t := range page {
			if room <= 0 {
				break
			}
			if active[t.Key] {
				continue
			}
			if targets[t.destination()] {
				t.State, t.Error = "failed", "已有同一目标的未完成任务；可在该任务完成后重试。"
				if e := b.storeItem(t); e != nil {
					return e
				}
				continue
			}
			add = append(add, t)
			active[t.Key], targets[t.destination()] = true, true
			room--
		}
	}
	if len(add) == 0 {
		return nil
	}
	old := b.q.items
	b.q.items = append(slices.Clone(old), add...)
	if e := b.q.save(); e != nil {
		b.q.items = old
		return e
	}
	return nil
}

func (b *bulkWindows) flush() error {
	var finished []*transfer
	for _, t := range b.q.items {
		if t.BulkID != "" && (t.finished() || t.State == "failed" || t.State == "conflict") {
			finished = append(finished, t)
		}
	}
	if len(finished) == 0 {
		return nil
	}
	pending := make(map[string]bulkSummary)
	if e := b.store.tx(func() error {
		for _, t := range finished {
			if t.State == "conflict" && t.observed != nil {
				t.BulkConfirm = observeBulk(t.observed)
			}
			row, err := b.item(t.BulkID, t.Key)
			if err != nil {
				return err
			}
			// The prior process may have finalized this row before failing
			// to evict the queue entry. Its known outcome is authoritative.
			if row.State != "queued" {
				continue
			}
			if e := b.storeItemWithStats(t, pending); e != nil {
				return e
			}
		}
		return nil
	}); e != nil {
		return e
	}
	for id, counts := range pending {
		b.stats[id] = counts
	}
	drop := map[string]bool{}
	for _, t := range finished {
		drop[t.Key] = true
	}
	old := b.q.items
	b.q.items = slices.DeleteFunc(slices.Clone(old), func(t *transfer) bool { return t.BulkID != "" && drop[t.Key] })
	if e := b.q.save(); e != nil {
		b.q.items = old
		return e
	}
	return nil
}

func (b *bulkWindows) scan(g bulkGroup) {
	var rows []*transfer
	commit := func() error {
		b.q.mu.Lock()
		defer b.q.mu.Unlock()
		if b.q.ctx.Err() != nil || !b.scanRunnable(g.ID) {
			return errBulkPaused
		}
		if len(rows) == 0 {
			return nil
		}
		if e := b.insertBatch(g, rows); e != nil {
			return e
		}
		rows = rows[:0]
		b.q.start()
		return nil
	}
	add := func(t *transfer) error {
		rows = append(rows, t)
		if len(rows) >= bulkScanBatch {
			return commit()
		}
		return nil
	}
	check := func() error {
		b.q.mu.Lock()
		defer b.q.mu.Unlock()
		if b.q.ctx.Err() != nil || !b.scanRunnable(g.ID) {
			return errBulkPaused
		}
		return nil
	}
	e := scanBulkTree(g, add, check)
	if e == nil {
		e = commit()
	}
	b.q.mu.Lock()
	defer b.q.mu.Unlock()
	delete(b.scanning, g.ID)
	current, ok := b.groups[g.ID]
	if !ok {
		return
	}
	switch {
	case e == nil:
		current.ScanComplete = true
	case errors.Is(e, errBulkPaused):
		return
	case errors.Is(e, errBulkLimit):
		current.ScanLimit = maxBulkFiles
		current.Error = "本批达到 50 万项上限，仍会上传已收录的文件。其余文件可另选目录上传或先打包。"
	case errors.Is(e, errDuplicate):
		current.Error = "源目录有云盘无法区分大小写的同名文件，扫描已停止。"
	default:
		current.Error = "无法完整扫描或保存目录清单；已保留进度。"
	}
	if e := b.saveGroup(current); e != nil {
		b.storeErr = e
		return
	}
	b.q.start()
}

func scanBulkTree(g bulkGroup, add func(*transfer) error, tick func() error) error {
	return scanBulkTreeWithExclusions(g, add, tick, nil)
}

func scanBulkTreeWithExclusions(g bulkGroup, add func(*transfer) error, tick func() error, omitted func(string)) error {
	if g.SourcePolicy != "" && g.SourcePolicy != bulkSourceV1 {
		return fs.ErrInvalid
	}
	if identity, e := backupIdentity(g.Local); e != nil || identity != g.Identity {
		return errBackupRoot
	}
	sourceOnly := g.SourcePolicy == bulkSourceV1
	exclude := func(rel string) {
		if omitted != nil {
			omitted(filepath.ToSlash(rel))
		}
	}
	if sourceOnly && sourceExcluded(filepath.Base(g.Local), g.Local, true, false) {
		exclude(".")
		return tick()
	}
	visited := 0
	var walk func(string, string, int) error
	leaf := func(local, rel string, dir bool, info fs.FileInfo, m string) error {
		t := &transfer{BulkID: g.ID, transferView: transferView{Key: bulkChildKey(g.ID, rel), State: "queued", transferSpec: transferSpec{
			Upload: true, Dir: dir, Local: local, Family: g.Family, Path: path.Join(g.Path, filepath.Base(g.Local), filepath.ToSlash(filepath.Dir(rel))),
			Root: filepath.Dir(g.Local), Base: g.Path,
		}}}
		if rel == "." {
			t.Path = g.Path
		}
		if info != nil {
			t.Modified = info.ModTime().UnixNano()
			if !dir {
				t.Size = info.Size()
			}
		}
		if m != "" {
			t.State, t.Error = "failed", m
		}
		return add(t)
	}
	walk = func(local, rel string, depth int) error {
		if depth > 128 {
			return leaf(local, rel, true, nil, "目录层级超过限制。")
		}
		// Validate the handle path before recursion and refuse reparse points.
		if _, e := backupIdentity(local); e != nil {
			return leaf(local, rel, true, nil, "目录不可读或包含重解析点。")
		}
		before, e := os.Lstat(local)
		if e != nil || !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
			return leaf(local, rel, true, nil, "目录在扫描过程中变化，未读取。")
		}
		f, e := os.Open(local)
		if e != nil {
			return leaf(local, rel, true, nil, "无法读取目录。")
		}
		defer f.Close()
		opened, e := f.Stat()
		if e != nil || !os.SameFile(before, opened) {
			return leaf(local, rel, true, nil, "目录在扫描过程中变化，未读取。")
		}
		seen := false
		for {
			entries, readErr := f.ReadDir(128)
			for _, entry := range entries {
				seen = true
				child, childRel := filepath.Join(local, entry.Name()), filepath.Join(rel, entry.Name())
				if sourceOnly {
					visited++
					if visited > maxSourceScanVisits {
						return errBulkLimit
					}
					if sourceExcluded(entry.Name(), child, entry.IsDir(), entry.Type()&os.ModeSymlink != 0) {
						exclude(childRel)
						continue
					}
				}
				if !safeComponent(entry.Name()) || entry.Type()&os.ModeSymlink != 0 {
					if e := leaf(child, childRel, entry.IsDir(), nil, "不支持的名称或链接，未上传。"); e != nil {
						return e
					}
					continue
				}
				if entry.IsDir() {
					if e := walk(child, childRel, depth+1); e != nil {
						return e
					}
					continue
				}
				info, e := entry.Info()
				if e != nil || !info.Mode().IsRegular() {
					if e := leaf(child, childRel, false, nil, "无法读取普通文件，未上传。"); e != nil {
						return e
					}
					continue
				}
				if e := leaf(child, childRel, false, info, ""); e != nil {
					return e
				}
			}
			if e := tick(); e != nil {
				return e
			}
			if errors.Is(readErr, io.EOF) {
				break
			}
			if readErr != nil {
				return readErr
			}
		}
		if !seen {
			return leaf(local, rel, true, nil, "")
		}
		return nil
	}
	return walk(g.Local, ".", 0)
}
