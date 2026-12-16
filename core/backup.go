package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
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
	Common map[string]string `json:",omitempty"`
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
			b.Files[rel] = [2]int64{t.Size, t.Modified}
		}
	}
}

func (q *transferQueue) scanBackup(ctx context.Context, id string) (int, error) {
	q.mu.Lock()
	b := q.rule(id)
	q.mu.Unlock()
	if b == nil || b.Paused || b.TwoWay {
		return 0, errBackupRule
	}
	if identity, err := backupIdentity(b.Local); err != nil || identity != b.Identity {
		return 0, errBackupRoot
	}
	plan := folderPlan{remaining: maxJobs}
	spec := transferSpec{Upload: true, Dir: true, Root: filepath.Dir(b.Local), Local: b.Local, Family: b.Family, Path: b.Path, Base: b.Path}
	if err := plan.upload(ctx, spec, 0); err != nil {
		return 0, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.rule(id) != b {
		return 0, errBackupRule
	}
	todo := make([]transferSpec, 0, len(plan.tasks))
	for _, s := range plan.tasks {
		name := filepath.Base(s.Local)
		if strings.HasPrefix(name, ".wing-") && strings.HasSuffix(name, ".part") {
			continue
		}
		if slices.ContainsFunc(q.items, func(t *transfer) bool {
			return !t.finished() && t.Upload && t.Family == s.Family && t.Path == s.Path && strings.EqualFold(filepath.Base(t.Local), name)
		}) {
			continue
		}
		info, err := os.Lstat(s.Local)
		if err != nil {
			return 0, err
		}
		size := info.Size()
		if s.Dir {
			size = 0
		}
		rel, err := filepath.Rel(b.Local, s.Local)
		if err != nil || !filepath.IsLocal(rel) {
			return 0, errBackupRoot
		}
		if prev, ok := b.Files[rel]; ok && prev == [2]int64{size, info.ModTime().UnixNano()} {
			continue
		}
		todo = append(todo, s)
	}
	if len(todo) == 0 {
		return 0, nil
	}
	if err := q.enqueueFor(todo, id); err != nil {
		return 0, err
	}
	q.start()
	return len(todo), nil
}
