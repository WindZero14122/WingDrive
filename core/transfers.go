package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

var errQueue = errors.New("queue storage unavailable")
var errRunning = errors.New("active transfers")
var errDuplicate = errors.New("duplicate destination")
var errLocalUploadRead = errors.New("local upload source read failure")
var errLocalUploadMissing = errors.New("local upload source missing")

type transferSpec struct {
	backupSourceID          string
	backupSourceStamp       [2]int64
	backupSourceInfo        fs.FileInfo
	androidStagePreflight   string // derived locally; never serialized
	StagedIdentity          string `json:",omitempty"`
	StagedContentSha256     string `json:",omitempty"`
	Dir                     bool
	Root, Base              string
	Upload                  bool
	Family, Path, Local, ID string
	Size                    int64
}
type transferView struct {
	TwoWay  bool   `json:",omitempty"`
	CanOpen bool   `json:",omitempty"`
	NewName string `json:",omitempty"`
	transferSpec
	Key, State, Error string
	Done              int64
}
type transfer struct {
	BackupStampHeld              bool             `json:",omitempty"`
	BackupSourceID               string           `json:",omitempty"`
	StagedMD5                    string           `json:",omitempty"`
	BulkID                       string           `json:",omitempty"`
	BulkCommitParent             string           `json:",omitempty"`
	BulkCommit                   string           `json:",omitempty"`
	BulkConfirm                  *bulkObservation `json:",omitempty"`
	BulkReplace                  bool             `json:",omitempty"`
	SyncDigest                   string           `json:",omitempty"`
	BackupFolder, BackupIdentity string           `json:",omitempty"`
	BackupID                     string           `json:",omitempty"`
	observed, replace            fs.FileInfo
	ReceiptParent                string `json:",omitempty"`
	ReceiptPending               bool   `json:",omitempty"`
	KeepBoth                     bool   `json:",omitempty"`
	sent                         int64
	transferView
	Checkpoint app.UploadCheckpoint
	Modified   int64
	cancel     context.CancelFunc
}
type transferQueue struct {
	owner              string
	androidProofs      bool
	androidCompletions []androidCompletionRecord
	bulkErr            error
	bulk               bulkRuntime
	cursor             string
	previous           []transferView
	store              *queueStore
	legacyData         []byte
	backups            []*backupRule
	mkdir              sync.Mutex
	limits             limits
	up, down           pacer
	traffic            transferTraffic
	lock               *os.File
	mu                 sync.Mutex
	file               string
	items              []*transfer
	ctx                context.Context
	credentials        []byte
	dirty              bool
}

func validToken(s string) bool   { _, err := hex.DecodeString(s); return len(s) == 32 && err == nil }
func (t *transfer) part() string { return filepath.Join(filepath.Dir(t.Local), ".wing-"+t.Key+".part") }
func (q *transferQueue) load() error {
	saved, legacy, err := q.readSnapshot()
	if err != nil || !saved.Limits.valid() || len(saved.Items) > maxJobs || len(saved.Backups) > 8 {
		return errQueue
	}
	if !validAndroidCompletionLedger(q.owner, saved.AndroidCompletions) || !q.androidProofs && len(saved.AndroidCompletions) != 0 {
		return errQueue
	}
	q.androidCompletions = saved.AndroidCompletions
	q.items, q.limits, q.backups = saved.Items, saved.Limits, saved.Backups
	for _, b := range q.backups {
		if b == nil || !validToken(b.ID) || !filepath.IsAbs(b.Local) || b.Identity == "" || b.Files == nil {
			return errQueue
		}
	}
	q.up.set(q.limits.UpKiB)
	q.down.set(q.limits.DownKiB)
	for _, t := range q.items {
		if t == nil || !validToken(t.Key) || !filepath.IsAbs(t.Local) {
			return errQueue
		}
		if t.BulkID != "" {
			if t.State == "running" || t.State == "pausing" {
				t.State = "queued"
			}
		} else if !t.finished() && t.State != "failed" {
			t.State = "paused"
		}
		if !t.Upload && !t.Dir && !t.finished() {
			t.Done = 0
			if localParents(t, false) != nil {
				continue
			}
			if info, err := os.Lstat(t.part()); err == nil && info.Mode().IsRegular() {
				t.Done = info.Size()
			}
		}
	}
	if legacy {
		return q.save()
	}
	return nil
}

type queueSnapshot struct {
	AndroidCompletions []androidCompletionRecord `json:",omitempty"`
	Backups            []*backupRule             `json:",omitempty"`
	Items              []*transfer               `json:",omitempty"`
	Limits             limits
}

func (q *transferQueue) save() error {
	q.dirty = true
	if q.limits.Parallel == 0 {
		q.limits.Parallel = 3
	}
	if q.writeSnapshot(queueSnapshot{Items: q.items, Limits: q.limits, Backups: q.backups, AndroidCompletions: q.androidCompletions}) != nil {
		return errQueue
	}
	q.dirty = false
	return nil
}
func (q *transferQueue) release(forget bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if forget && q.bulkErr != nil {
		return errBulkStorage
	}
	for _, t := range q.items {
		if forget && !t.finished() {
			return errRunning
		}
	}
	if q.bulk != nil {
		if err := q.bulk.leave(forget); err != nil {
			return err
		}
	}
	clear(q.credentials)
	if q.lock != nil {
		defer q.lock.Close()
	}
	if forget {
		if err := os.Remove(q.file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return errQueue
		}
	}
	return nil
}
func (q *transferQueue) logout() error { return q.release(true) }
func (s *session) transfers(parent context.Context, r request) (any, error) {
	if s.queue == nil {
		if !validToken(s.store.queueID) {
			return nil, errQueue
		}
		q := &transferQueue{ctx: parent, owner: s.store.queueID, androidProofs: androidProofPlatform(), file: filepath.Join(filepath.Dir(s.store.file), "tasks-"+s.store.queueID+".dpapi")}
		lock, err := queueLock(q.file + ".lock")
		if err != nil {
			return nil, errQueue
		}
		q.lock = lock
		if err := q.load(); err != nil {
			lock.Close()
			return nil, err
		}
		q.bulk, q.bulkErr = openBulk(q)
		s.queue = q
	}
	q := s.queue
	if isAndroidCompletionRPC(r.Op) {
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.owner != s.store.queueID {
			return nil, errQueue
		}
		if q.androidProofs && q.dirty {
			if err := q.save(); err != nil {
				return nil, err
			}
		}
		return q.androidCompletionRPC(r, q.save)
	}
	if strings.HasPrefix(r.Op, "bulk") {
		if q.bulkErr != nil {
			return nil, errBulkStorage
		}
		if q.bulk == nil {
			return nil, fs.ErrInvalid
		}
		q.mu.Lock()
		defer q.mu.Unlock()
		if r.Op != "bulkDetail" {
			data, err := s.client.MarshalSession()
			if err != nil {
				return nil, err
			}
			clear(q.credentials)
			q.credentials = data
		}
		return q.bulk.command(r)
	}
	switch r.Op {
	case "backups", "addBackup", "pauseBackup", "resumeBackup", "removeBackup":
		return q.configureBackup(r)
	case "scanBackup":
		data, err := s.client.MarshalSession()
		if err != nil {
			return nil, err
		}
		q.mu.Lock()
		clear(q.credentials)
		q.credentials = data
		b := q.rule(r.ID)
		q.mu.Unlock()
		if b != nil && b.TwoWay {
			if b.Paused {
				return nil, errBackupRule
			}
			ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
			defer cancel()
			d := s.client.Personal()
			if b.Family != "" {
				d, err = s.client.Family(ctx, b.Family)
				if err != nil {
					return nil, err
				}
			}
			return q.scanSync(ctx, b, d)
		}
		if r.BackupScanDetails {
			return q.scanBackupReport(parent, r.ID)
		}
		return q.scanBackup(parent, r.ID)
	}
	if r.Op == "enqueue" {
		q.mu.Lock()
		capacity := maxJobs - len(q.items)
		var guardErr error
		if q.bulk != nil {
			guardErr = q.bulk.guardOrdinaryFolderUpload(r.Tasks)
		}
		q.mu.Unlock()
		if guardErr != nil {
			return nil, guardErr
		}
		ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
		defer cancel()
		expanded, err := s.expand(ctx, r.Tasks, capacity)
		if err != nil {
			return nil, err
		}
		if err := q.preflightAndroidStages(ctx, expanded); err != nil {
			return nil, err
		}
		r.Tasks = expanded
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if r.Op == "limits" {
		return q.limits, nil
	}
	if r.Op != "jobs" {
		data, err := s.client.MarshalSession()
		if err != nil {
			return nil, err
		}
		clear(q.credentials)
		q.credentials = data
		if err := q.command(r); err != nil {
			return nil, err
		}
		q.start()
	}
	if q.dirty {
		if err := q.save(); err != nil {
			return nil, err
		}
	}
	return q.jobReply(r), nil
}
func (q *transferQueue) enqueue(specs []transferSpec) error {
	return q.enqueueFor(specs, "")
}

// Canonicalize the same Unicode equivalence classes as strings.EqualFold.
func foldTarget(name string) string {
	return strings.Map(func(r rune) rune {
		for {
			next := unicode.SimpleFold(r)
			if next <= r {
				return next
			}
			r = next
		}
	}, name)
}

type queueTarget struct {
	upload            bool
	family, dir, name string
}

func (t *transfer) destination() queueTarget {
	if t.Upload {
		return queueTarget{true, t.Family, t.Path, foldTarget(t.targetName())}
	}
	return queueTarget{name: foldTarget(t.Local)}
}

func (q *transferQueue) enqueueFor(specs []transferSpec, backup string) error {
	if len(specs) == 0 || len(specs)+len(q.items) > maxJobs {
		return errFull
	}
	next := slices.Clone(q.items)
	reserved := make(map[queueTarget]bool, len(next)+len(specs))
	for _, old := range next {
		if !old.finished() {
			reserved[old.destination()] = true
		}
	}
	for _, spec := range specs {
		if !fs.ValidPath(spec.Path) || strings.ContainsAny(spec.Path, "\\\x00") || !filepath.IsAbs(spec.Local) || spec.Size < 0 {
			return fs.ErrInvalid
		}
		spec.Local = filepath.Clean(spec.Local)
		if q.androidProofs && q.androidStageReserved(next, spec) {
			return errDuplicate
		}
		t := &transfer{BackupID: backup, transferView: transferView{transferSpec: spec, State: "queued"}}
		if b := q.rule(backup); b != nil {
			t.BackupFolder, t.BackupIdentity = b.Local, b.Identity
			t.TwoWay = b.TwoWay
		}
		if t.Upload {
			var info fs.FileInfo
			var err error
			if backup != "" && !t.TwoWay && spec.backupSourceInfo != nil {
				info = spec.backupSourceInfo
				t.BackupSourceID = spec.backupSourceID
				t.backupSourceInfo = nil
			} else if backup != "" && !t.TwoWay {
				t.BackupSourceID = spec.backupSourceID
				f, key, e := backupSource(t)
				if e != nil {
					return e
				}
				info, err = f.Stat()
				f.Close()
				t.BackupSourceID = key
				if err == nil && spec.backupSourceID != "" && backupStamp(info) != spec.backupSourceStamp {
					return errBackupRoot
				}
			} else {
				info, err = os.Lstat(t.Local)
			}
			if err != nil {
				return err
			}
			if info.IsDir() != t.Dir || !t.Dir && !info.Mode().IsRegular() || !validLeaf(filepath.Base(t.Local)) {
				return fs.ErrInvalid
			}
			if t.StagedIdentity != "" || t.StagedContentSha256 != "" {
				if !q.androidProofs || backup != "" || t.Dir || spec.Size != info.Size() || !lowerHexToken(t.StagedIdentity, 64) || !lowerHexToken(t.StagedContentSha256, 64) || !q.acceptAndroidStage(t, info) {
					return fs.ErrInvalid
				}
			}
			t.androidStagePreflight = ""
			t.Size = info.Size()
			if t.Dir {
				t.Size = 0
			}
			t.Modified = info.ModTime().UnixNano()
		} else if t.ID == "" || t.Path == "." || t.StagedIdentity != "" || t.StagedContentSha256 != "" {
			return fs.ErrInvalid
		}
		target := t.destination()
		if reserved[target] {
			return errDuplicate
		}
		reserved[target] = true
		var token [16]byte
		rand.Read(token[:])
		t.Key = hex.EncodeToString(token[:])
		next = append(next, t)
	}
	old := q.items
	q.items = next
	if err := q.save(); err != nil {
		q.items = old
		return err
	}
	return nil
}
func (q *transferQueue) command(r request) error {
	switch r.Op {
	case "setLimits":
		if !r.Limits.valid() {
			return fs.ErrInvalid
		}
		old := q.limits
		q.limits = r.Limits
		if err := q.save(); err != nil {
			q.limits = old
			return err
		}
		q.up.set(q.limits.UpKiB)
		q.down.set(q.limits.DownKiB)
		return nil
	case "pauseAll", "resumeAll":
		for _, t := range q.items {
			if t.BulkID != "" {
				continue
			}
			if r.Op == "pauseAll" {
				if t.cancel != nil {
					t.State = "pausing"
					t.cancel()
				} else if t.State == "queued" {
					t.replace = nil
					t.State = "paused"
				}
			} else if t.State == "paused" {
				t.State = "queued"
			}
		}
		return q.save()
	case "retryFailedUploads":
		return q.retryFailedUploads()
	case "enqueue":
		return q.enqueue(r.Tasks)
	case "clearDone":
		q.items = slices.DeleteFunc(q.items, func(t *transfer) bool {
			return t.BulkID == "" && t.finished() && !(t.BackupStampHeld && q.rule(t.BackupID) != nil)
		})
		return q.save()
	}
	for i, t := range q.items {
		if t.Key != r.ID || t.BulkID != "" {
			continue
		}
		if t.cancel != nil {
			if r.Op != "pause" {
				return errRunning
			}
			t.State = "pausing"
			t.cancel()
			return nil
		}
		switch r.Op {
		case "reverseSync":
			return q.reverseSync(t)
		case "skip", "keepBoth", "replace":
			return q.resolve(t, r.Op)
		case "pause":
			if t.State == "queued" {
				t.replace = nil
				t.State = "paused"
			}
		case "resume", "restart":
			if t.State != "failed" && t.State != "paused" {
				return fs.ErrInvalid
			}
			if r.Op == "restart" && !t.ReceiptPending {
				if !t.Upload {
					if err := removePart(t); err != nil {
						return err
					}
				}
				t.Checkpoint = app.UploadCheckpoint{}
				t.Done = 0
				t.ReceiptPending = false
			}
			t.State = "queued"
			t.Error = ""
		case "discard":
			if t.BackupStampHeld && q.rule(t.BackupID) != nil {
				return errBackupStampLimit
			}
			if !t.Upload && !t.finished() {
				if err := removePart(t); err != nil {
					return err
				}
			}
			q.items = slices.Delete(q.items, i, i+1)
		default:
			return fs.ErrInvalid
		}
		return q.save()
	}
	return fs.ErrNotExist
}
func (q *transferQueue) retryFailedUploads() error {
	next := slices.Clone(q.items)
	changed := false
	for i, t := range next {
		if !t.Upload || t.State != "failed" || t.cancel != nil || t.BulkID != "" {
			continue
		}
		copy := *t
		copy.State, copy.Error = "queued", ""
		copy.replace = nil
		next[i] = &copy
		changed = true
	}
	if !changed {
		return nil
	}
	old, wasDirty := q.items, q.dirty
	q.items = next
	if err := q.save(); err != nil {
		q.items, q.dirty = old, wasDirty
		return err
	}
	return nil
}

func removePart(t *transfer) error {
	if t.Dir {
		return nil
	}
	if err := localParents(t, false); err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errUnsafeTree) {
			return nil
		}
		return err
	}
	info, err := os.Lstat(t.part())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	return os.Remove(t.part())
}

// Worker clients are independent: their token refresh must never race the UI vault.
func (q *transferQueue) start() {
	if q.ctx.Err() != nil {
		return
	}
	if q.bulk != nil {
		q.bulk.pump()
	}
	running := 0
	for _, t := range q.items {
		if t.cancel != nil {
			running++
		}
	}
	for _, t := range q.items {
		if running >= q.limits.Parallel {
			return
		}
		if t.State != "queued" || t.BulkID != "" && (q.bulk == nil || !q.bulk.transferRunnable(t.BulkID)) {
			continue
		}
		c, err := app.FromSession(q.credentials)
		if err != nil {
			t.State = "failed"
			t.Error = "请重新登录"
			q.dirty = true
			continue
		}
		c.OnRefresh(func() error { return nil })
		ctx, cancel := context.WithTimeout(q.ctx, 24*time.Hour)
		t.cancel = cancel
		t.sent = 0
		t.State = "running"
		running++
		go q.work(familyUploadTiming(ctx, t), c, t)
	}
}
func (q *transferQueue) work(ctx context.Context, c *app.Client, t *transfer) {
	d := c.Personal()
	var err error
	if t.Family != "" {
		d, err = c.Family(ctx, t.Family)
	}
	q.workDrive(ctx, d, t, err)
}

// Takes the selected account drive; tests use a read-only synthetic receipt backend.
func (q *transferQueue) workDrive(ctx context.Context, d *drive.FS, t *transfer, err error) {
	if t.Upload && t.Family != "" && err != nil {
		err = app.UploadCheckFailure(err, true)
	}
	var receiptID string
	if err == nil && t.BackupID != "" && !(t.ReceiptPending && t.Upload && !t.TwoWay && t.BulkID == "") {
		if identity, e := backupIdentity(t.BackupFolder); e != nil || identity != t.BackupIdentity {
			err = errBackupRoot
		}
	}
	// Old queues did not reserve stamp space before accepting work. Do not
	// grow a nearly-full legacy rule past the encrypted database row limit.
	if err == nil && t.Upload && !t.ReceiptPending && t.BackupID != "" && !t.TwoWay && t.BackupSourceID == "" {
		q.mu.Lock()
		if b := q.rule(t.BackupID); b != nil && !backupRowFits(b, q.items, []transferSpec{t.transferSpec}, backupStampRowBudget) {
			err = errBackupStampLimit
		}
		q.mu.Unlock()
	}
	// A possible remote commit is always reconciled read-only, even if the
	// source no longer exists. In particular, it may not recreate directories.
	if err == nil && t.BulkCommit != "" {
		if t.Family != "" && t.BulkCommitParent != "" {
			err = reconcileFamilyReceipt(ctx, d, t, familyReceiptDelays)
		} else {
			entry, statErr := d.StatContext(ctx, path.Join(t.Path, t.targetName()))
			if statErr != nil || !bulkCommitMatches(t, entry) {
				err = errBulkReceipt
			}
		}
	} else if err == nil && t.ReceiptPending {
		var receipt drive.Entry
		receipt, err = reconcileOrdinaryUploadReceipt(ctx, d, t)
		if err == nil {
			receiptID = receipt.ID()
		}
	} else {
		var pinned *os.File
		if err == nil && t.BackupID != "" && t.Upload && !t.TwoWay {
			pinned, _, err = backupSource(t)
			if err == nil {
				defer pinned.Close()
				i, e := pinned.Stat()
				if e != nil || i.IsDir() != t.Dir || (!t.Dir && !i.Mode().IsRegular()) || backupStamp(i) != [2]int64{t.Size, t.Modified} {
					err = app.ErrSourceChanged
				}
			}
		}
		if err == nil && t.BulkID != "" {
			err = q.bulk.verifySource(t)
		}
		if err == nil {
			finish := drive.TimeUploadStage(ctx, drive.UploadChecks)
			err = q.prepareFolder(ctx, d, t)
			finish()
		}
		if err == nil && !t.Dir && t.KeepBoth {
			err = q.chooseName(ctx, d, t)
		}
		if err == nil && !t.Dir {
			if t.Upload {
				err = q.uploadPinned(ctx, d, t, &receiptID, pinned)
			} else {
				err = q.download(ctx, d, t)
			}
		}
	}

	q.mu.Lock()
	defer q.mu.Unlock()
	t.cancel()
	t.cancel = nil
	t.replace = nil
	var conflict *collision
	switch {
	case err == nil:
		if receiptID != "" {
			q.retainAndroidCompletion(t, receiptID)
		}
		t.State = "done"
		if t.Upload && t.TwoWay && t.ReceiptPending {
			// Recovery proved the same digest as the normal upload path.
			t.SyncDigest = strings.ToLower(t.Checkpoint.MD5)
		}
		q.markBackup(t)
		t.Done = t.Size
		t.Checkpoint = app.UploadCheckpoint{}
		t.ReceiptPending = false
		t.ReceiptParent = ""
	case t.State == "pausing":
		t.State = "paused"
	case errors.As(err, &conflict):
		t.State = "conflict"
		t.observed = conflict.info
		if t.BulkID != "" {
			t.BulkConfirm = observeBulk(conflict.info)
		}
	default:
		t.State = "failed"
		if t.Upload && t.BulkID == "" && errors.Is(err, drive.ErrUploadUnconfirmed) {
			t.ReceiptPending = true
		}
		if t.Upload && t.BulkID == "" && t.ReceiptPending {
			// Once the send boundary is reached, a generic provider or transport
			// error does not prove that the commit did not happen.
			err = drive.ErrUploadUnconfirmed
		}
		t.Error = jobFailureMessage(t, err)
	}
	saved := q.save() == nil
	q.start()
	if saved && t.State == "failed" && t.BulkID != "" && t.Family != "" &&
		t.BulkCommitParent != "" && errors.Is(err, drive.ErrUploadUnconfirmed) && errors.Is(err, fs.ErrNotExist) {
		if b, ok := q.bulk.(interface {
			scheduleReceipt(*transfer, uploadTargetObserver)
		}); ok {
			b.scheduleReceipt(t, d)
		}
	}
}
func localUploadError(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return errLocalUploadMissing
	}
	return errors.Join(errLocalUploadRead, err)
}

func jobFailureMessage(t *transfer, err error) string {
	if !t.Upload {
		return transferMessage(err)
	}
	if errors.Is(err, errLocalUploadMissing) {
		return "本地源文件或目录不存在"
	}
	if errors.Is(err, drive.ErrUploadUnconfirmed) {
		return "文件已传输，但云端结果未确认；请先核对目标文件"
	}
	if errors.Is(err, errLocalUploadRead) {
		return "读取本地源文件或目录失败，请检查访问权限"
	}
	var limit *app.FamilyFileLimitError
	if errors.As(err, &limit) {
		return limit.Error()
	}
	var diagnosis *app.UploadFailure
	if errors.As(err, &diagnosis) {
		return diagnosis.Error()
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "云端找不到目标文件或目录；本地文件未必缺失"
	}
	var lookup *drive.UploadTargetLookupError
	if errors.As(err, &lookup) {
		annotated := app.UploadCheckFailure(err, false)
		if errors.As(annotated, &diagnosis) {
			return diagnosis.Error()
		}
	}
	return classifiedTransferMessage(err, "上传失败，无法确定原因")
}

func transferMessage(err error) string {
	return classifiedTransferMessage(err, "传输失败，请检查网络或重试")
}
func classifiedTransferMessage(err error, fallback string) string {
	switch {
	case errors.Is(err, errBulkReceipt):
		return "上传结果尚无法确认；重试只核对云端，不会重传。"
	case errors.Is(err, drive.ErrUploadParentChanged):
		return "云端目标目录已变化，未提交上传。请重新选择目标目录。"
	case errors.Is(err, errBackupStampLimit):
		return "本规则的文件记录已达安全上限；请按子目录拆分规则"
	case errors.Is(err, errBackupLink):
		return "备份源已变为链接，未上传"
	case errors.Is(err, errBackupRoot):
		return "备份源目录已变化，未上传"
	case errors.Is(err, errUnsafeTree):
		return "目录包含链接或不安全的名称，已停止传输"
	case errors.Is(err, fs.ErrExist):
		return "目标已存在，未覆盖"
	case errors.Is(err, app.ErrRange):
		return "云端未返回指定区间，请重新开始"
	case errors.Is(err, drive.ErrChanged), errors.Is(err, app.ErrSourceChanged):
		return "源文件已变化，请移除后重新添加"
	case errors.Is(err, fs.ErrNotExist):
		return "源文件或目录不存在"
	case errors.Is(err, errIntegrity):
		return "内容校验失败，请重新开始"
	case errors.Is(err, errQueue):
		return "无法保存断点"
	default:
		return fallback
	}
}

// A persisted ordinary commit intent is read-only until positively reconciled.
// Keep the digest immutable even if the uploader accidentally calls this twice.
func (q *transferQueue) recordUploadCommit(t *transfer, digest, parent string, staged ...string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !t.Upload || t.Dir || t.BulkID != "" || t.ReceiptPending || !validToken(digest) || !validReceiptParent(parent) {
		return errQueue
	}
	oldCheckpoint, oldParent, wasDirty := t.Checkpoint, t.ReceiptParent, q.dirty
	oldStage := t.StagedMD5
	if len(staged) > 0 {
		t.StagedMD5 = staged[0]
	}
	t.ReceiptPending, t.ReceiptParent = true, parent
	t.Checkpoint.MD5 = digest // Fast/instant uploads need not checkpoint their parts.
	if err := q.save(); err != nil {
		t.ReceiptPending, t.ReceiptParent, t.Checkpoint, q.dirty = false, oldParent, oldCheckpoint, wasDirty
		t.StagedMD5 = oldStage
		return err
	}
	return nil
}

func (q *transferQueue) upload(ctx context.Context, d *drive.FS, t *transfer, receiptID *string) error {
	return q.uploadPinned(ctx, d, t, receiptID, nil)
}
func (q *transferQueue) uploadPinned(ctx context.Context, d *drive.FS, t *transfer, receiptID *string, pinned *os.File) error {
	var info fs.FileInfo
	var err error
	if pinned != nil {
		info, err = pinned.Stat()
	} else {
		info, err = os.Lstat(t.Local)
	}
	if err != nil {
		return localUploadError(err)
	}
	if !info.Mode().IsRegular() || info.Size() != t.Size || info.ModTime().UnixNano() != t.Modified {
		return app.ErrSourceChanged
	}
	dest := path.Join(t.Path, t.targetName())
	if t.BulkID != "" && t.BulkReplace {
		entry, statErr := d.StatContext(ctx, dest)
		if statErr != nil {
			return statErr
		}
		if !t.BulkConfirm.matches(entry) {
			return &collision{entry}
		}
		t.replace = entry
	}
	var parentID string
	guardedTarget := t.BulkID == "" || t.Family != ""
	check := func() error { return t.checkTarget(d.StatContext(ctx, dest)) }
	if guardedTarget {
		check = func() error {
			defer drive.TimeUploadStage(ctx, drive.UploadChecks)()
			return t.checkFamilyUploadTarget(ctx, d, dest, &parentID)
		}
	}
	if !guardedTarget {
		if err := check(); err != nil {
			return err
		}
	}
	var stageDigest string
	ctx = app.BeforeUploadCommit(ctx, check)
	if t.BulkID != "" {
		ctx = app.OnUploadCommitIntent(ctx, func(digest string) error {
			q.mu.Lock()
			defer q.mu.Unlock()
			if !validToken(digest) || t.Family != "" && parentID == "" {
				return errQueue
			}
			old, oldParent := t.BulkCommit, t.BulkCommitParent
			t.BulkCommit, t.BulkCommitParent = digest, parentID
			if err := q.save(); err != nil {
				t.BulkCommit, t.BulkCommitParent = old, oldParent
				return err
			}
			return nil
		})
	} else {
		ctx = app.OnUploadCommitIntent(ctx, func(digest string) error {
			if t.StagedIdentity != "" && (stageDigest == "" || !strings.EqualFold(stageDigest, digest)) {
				return app.ErrSourceChanged
			}
			if t.replace != nil {
				// A previous same-content entry is not enough evidence that
				// a replacement committed. Keep this local stage.
				return q.recordUploadCommit(t, digest, parentID)
			}
			return q.recordUploadCommit(t, digest, parentID, stageDigest)
		})
	}
	ctx = app.TrackUpload(ctx, t.Checkpoint, func(cp app.UploadCheckpoint) error {
		q.mu.Lock()
		defer q.mu.Unlock()
		t.Checkpoint = cp
		t.sent = 0
		t.Done = min(t.Size, int64(cp.Parts)*app.UploadPartSize)
		return q.save()
	})
	ctx = app.WrapUploadBody(ctx, func(r io.Reader) io.Reader {
		return q.uploadBodyReader(ctx, t, r)
	})
	options := drive.PutOptions{Exclusive: true, Overwrite: t.replace != nil, ParentID: parentID}
	var entry drive.Entry
	file := pinned
	if file == nil {
		var openErr error
		file, openErr = os.Open(t.Local)
		if openErr != nil {
			return localUploadError(openErr)
		}
		defer file.Close()
	}
	opened, statErr := file.Stat()
	if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) ||
		opened.Size() != t.Size || opened.ModTime().UnixNano() != t.Modified {
		return app.ErrSourceChanged
	}
	if t.StagedIdentity != "" {
		var ok bool
		stageDigest, ok = q.androidStageDigest(ctx, t, file, opened)
		if !ok {
			return app.ErrSourceChanged
		}
	}
	if guardedTarget {
		entry, err = d.PutObserved(ctx, dest, file, opened.Size(), options,
			func(parent, leaf drive.Entry, statErr error) error {
				return t.checkFamilyUploadObservation(parent, leaf, statErr, &parentID)
			})
	} else {
		entry, err = d.Put(ctx, dest, file, opened.Size(), options)
	}
	if err != nil {
		return err
	}
	if t.BulkID == "" {
		// The result of Put is looked up by name. Prove the pinned parent
		// and current receipt together, including for family-root aliases.
		entry, err = reconcileOrdinaryUploadReceipt(ctx, d, t)
		if err != nil {
			return err
		}
	}
	if entry.Size() != t.Size || t.Checkpoint.MD5 != "" && contentMD5(entry) != "" && !strings.EqualFold(t.Checkpoint.MD5, contentMD5(entry)) {
		return errIntegrity
	}
	if t.BulkID == "" && receiptID != nil {
		*receiptID = entry.ID()
	}
	if t.TwoWay {
		q.mu.Lock()
		t.SyncDigest = strings.ToLower(contentMD5(entry))
		if t.SyncDigest == "" {
			t.SyncDigest = strings.ToLower(t.Checkpoint.MD5)
		}
		q.mu.Unlock()
	}
	return nil
}
