package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

var errBackupRoot = errors.New("backup root changed")
var errBackupRule = errors.New("invalid backup rule")

type backupView struct {
	TwoWay                  bool
	ID, Local, Family, Path string
	Paused                  bool
}
type backupRule struct {
	ScanAfter string            `json:",omitempty"` // persisted traversal cursor, atomically committed with accepted work
	Common    map[string]string `json:",omitempty"`
	backupView
	Identity string
	Files    map[string][2]int64
}

func within(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	return err == nil && filepath.IsLocal(rel)
}

func (q *transferQueue) configureBackup(r request) ([]backupView, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	next := slices.Clone(q.backups)
	switch r.Op {
	case "backups":
	case "addBackup":
		local := filepath.Clean(r.Local)
		if len(next) >= 8 || !fs.ValidPath(r.Path) || strings.ContainsAny(r.Path, "\\\x00") {
			return nil, errBackupRule
		}
		if !filepath.IsAbs(local) || filepath.Dir(local) == local || !safeComponent(filepath.Base(local)) || within(local, q.file) || within(filepath.Dir(q.file), local) {
			return nil, errBackupRoot
		}
		for _, b := range next {
			if b.TwoWay || r.TwoWay {
				a, c := path.Join(b.Path, filepath.Base(b.Local)), path.Join(r.Path, filepath.Base(local))
				if within(b.Local, local) || within(local, b.Local) || b.Family == r.Family && (within(a, c) || within(c, a)) {
					return nil, errBackupRule
				}
			}
			if strings.EqualFold(b.Local, local) && b.Family == r.Family && b.Path == r.Path {
				return nil, errBackupRule
			}
		}
		identity, err := backupIdentity(local)
		if err != nil {
			return nil, errBackupRoot
		}
		var token [16]byte
		rand.Read(token[:])
		next = append(next, &backupRule{backupView: backupView{ID: hex.EncodeToString(token[:]), Local: local, Family: r.Family, Path: r.Path, TwoWay: r.TwoWay}, Identity: identity, Files: map[string][2]int64{}})
	default:
		i := slices.IndexFunc(next, func(b *backupRule) bool { return b.ID == r.ID })
		if i < 0 {
			return nil, errBackupRule
		}
		switch r.Op {
		case "removeBackup":
			next = slices.Delete(next, i, i+1)
		case "pauseBackup", "resumeBackup":
			copyRule := *next[i]
			copyRule.Paused = r.Op == "pauseBackup"
			next[i] = &copyRule
		default:
			return nil, errBackupRule
		}
	}
	if r.Op != "backups" {
		old := q.backups
		q.backups = next
		if err := q.save(); err != nil {
			q.backups = old
			return nil, err
		}
	}
	views := make([]backupView, 0, len(next))
	for _, b := range next {
		views = append(views, b.backupView)
	}
	return views, nil
}

func (q *transferQueue) rule(id string) *backupRule {
	for _, b := range q.backups {
		if b.ID == id {
			return b
		}
	}
	return nil
}

// The transfer and its successful source stamp are committed in one snapshot.
func (q *transferQueue) markBackup(t *transfer) {
	if b := q.rule(t.BackupID); b != nil && t.State == "done" {
		rel, err := filepath.Rel(b.Local, t.Local)
		if err == nil && filepath.IsLocal(rel) {
			if b.TwoWay {
				if t.SyncDigest != "" && t.NewName == "" && (t.Upload || filepath.Base(t.Local) == path.Base(t.Path)) {
					if b.Common == nil {
						b.Common = map[string]string{}
					}
					b.Common[rel] = t.SyncDigest
				}
				return
			}
			stamp := [2]int64{t.Size, t.Modified}
			if prev, ok := b.Files[rel]; ok && prev == stamp {
				return
			}
			if t.ReceiptPending && t.BackupSourceID == "" && !backupRowFits(b, q.items, []transferSpec{t.transferSpec}, backupStampRowBudget) {
				// The receipt is confirmed; never retry it merely because the
				// old, already-full rule cannot hold another success stamp.
				// Retain this small done row as a durable stop marker.
				t.BackupStampHeld = true
				return
			}
			b.Files[rel] = stamp
		}
	}
}
