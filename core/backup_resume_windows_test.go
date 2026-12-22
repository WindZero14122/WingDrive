package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
)

func TestBackupChurningPrefixCannotStarveStaticTailAcrossRestarts(t *testing.T) {
	q, root, id := scanFixture(t)
	for i := 0; i < backupBatch+1; i++ {
		p := filepath.Join(root, fmt.Sprintf("%04d", i))
		if e := os.WriteFile(p, []byte("first"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	r, e := q.scanBackupReport(context.Background(), id)
	if e != nil || r.Added != backupBatch || !r.Pending || q.rule(id).ScanAfter == "" {
		t.Fatal(r, e)
	}
	for _, it := range q.items {
		it.State = "done"
		q.markBackup(it)
		if e = os.WriteFile(it.Local, []byte("regularly changed"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e = q.save(); e != nil {
		t.Fatal(e)
	}
	q2 := &transferQueue{ctx: q.ctx, file: q.file}
	if e = q2.load(); e != nil {
		t.Fatal(e)
	}
	r, e = q2.scanBackupReport(context.Background(), id)
	if e != nil || r.Added != 1 || !r.Pending || filepath.Base(q2.items[len(q2.items)-1].Local) != fmt.Sprintf("%04d", backupBatch) || q2.rule(id).ScanAfter != "" {
		t.Fatal(r, e)
	}
	r, e = q2.scanBackupReport(context.Background(), id)
	if e != nil || r.Added != backupBatch {
		t.Fatal(r, e)
	}
}
func TestBackupConfirmedLegacyReceiptWithFullRuleRemainsReadOnly(t *testing.T) {
	q, root, id := scanFixture(t)
	b := q.rule(id)
	b.Files[strings.Repeat("x", backupStampRowBudget)] = [2]int64{1, 2}
	const name = "receipt.txt"
	digest := strings.Repeat("a", 32)
	item := &transfer{BackupID: id, BackupFolder: root, BackupIdentity: b.Identity, ReceiptPending: true, ReceiptParent: ".", Checkpoint: app.UploadCheckpoint{MD5: digest}, transferView: transferView{transferSpec: transferSpec{Upload: true, Local: filepath.Join(root, name), Path: ".", Size: 19}, Key: strings.Repeat("b", 32), State: "failed"}}
	q.items = []*transfer{item}
	if e := q.save(); e != nil {
		t.Fatal(e)
	}
	reload := func() *transferQueue {
		q2 := &transferQueue{ctx: q.ctx, file: q.file}
		if e := q2.load(); e != nil {
			t.Fatal(e)
		}
		return q2
	}
	q = reload()
	if e := q.command(request{Op: "retryFailedUploads"}); e != nil {
		t.Fatal(e)
	}
	item = q.items[0]
	ctx, cancel := context.WithCancel(context.Background())
	item.cancel = cancel
	item.State = "running"
	cloud := &receiptFixture{visible: receiptEntry{name: name, size: 19, digest: digest}}
	q.workDrive(ctx, drive.New(cloud), item, nil)
	if cloud.reads == 0 || cloud.writes != 0 || item.State != "done" || item.ReceiptPending || !item.BackupStampHeld || len(q.rule(id).Files) != 1 {
		t.Fatal(item.State, item.Error, cloud.reads, cloud.writes)
	}
	q = reload()
	if e := q.command(request{Op: "clearDone"}); e != nil || len(q.items) != 1 {
		t.Fatal(e)
	}
	if e := q.command(request{Op: "discard", ID: item.Key}); !errors.Is(e, errBackupStampLimit) {
		t.Fatal(e)
	}
	r, e := q.scanBackupReport(context.Background(), id)
	if e != nil || r.Added != 0 || !r.StampLimit || len(q.items) != 1 || q.items[0].State != "done" {
		t.Fatal(r, e)
	}
	if _, e = q.configureBackup(request{Op: "removeBackup", ID: id}); e != nil {
		t.Fatal(e)
	}
	if e = q.command(request{Op: "clearDone"}); e != nil || len(q.items) != 0 {
		t.Fatal(e)
	}
}
