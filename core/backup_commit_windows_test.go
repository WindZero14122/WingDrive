package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func observedBackupLeaf(t *testing.T, root *os.File, b *backupRule, n string) backupLeaf {
	t.Helper()
	f, id, e := backupOpenAt(root, n, true)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	i, e := f.Stat()
	if e != nil {
		t.Fatal(e)
	}
	stamp := backupStamp(i)
	return backupLeaf{transferSpec{Upload: true, Local: filepath.Join(b.Local, n), Root: filepath.Dir(b.Local), Path: "dest/" + filepath.Base(b.Local), Base: "dest", Dir: i.IsDir(), backupSourceID: id, backupSourceStamp: stamp}, stamp}
}
func TestBackupMovingLeafDoesNotBlockAndRenameReservesSource(t *testing.T) {
	q, local, id := scanFixture(t)
	b := q.rule(id)
	for _, n := range []string{"stable", "deleted", "changed"} {
		if e := os.WriteFile(filepath.Join(local, n), []byte("start"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	root, e := backupOpenRoot(local, b.Identity)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	batch := []backupLeaf{observedBackupLeaf(t, root, b, "deleted"), observedBackupLeaf(t, root, b, "stable"), observedBackupLeaf(t, root, b, "changed")}
	if e = os.Remove(filepath.Join(local, "deleted")); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(local, "changed"), []byte("longer than before"), 0600); e != nil {
		t.Fatal(e)
	}
	r, e := q.commitBackupBatch(context.Background(), b, root, batch, backupScanReport{})
	if e != nil || r.SourceChanged != 2 || r.Added != 1 || filepath.Base(q.items[0].Local) != "stable" {
		t.Fatal(r, e)
	}
	q.items[0].NewName = "stable-copy"
	q.items[0].State = "running"
	if e = os.WriteFile(filepath.Join(local, "stable-copy"), []byte("different"), 0600); e != nil {
		t.Fatal(e)
	}
	r, e = q.scanBackupReport(context.Background(), id)
	if e != nil || r.Added != 1 || len(q.items) != 2 || filepath.Base(q.items[1].Local) != "changed" {
		t.Fatal(r, e, q.items)
	}
}
func TestBackupStampBudgetIncludesOutstandingEscapedNames(t *testing.T) {
	b := &backupRule{backupView: backupView{ID: "rule", Local: t.TempDir()}, Files: map[string][2]int64{"already": {1, 2}}}
	local := filepath.Join(b.Local, "A&B")
	active := &transfer{BackupID: "rule", transferView: transferView{transferSpec: transferSpec{Upload: true, Local: local}, State: "paused"}}
	raw, _ := json.Marshal(b)
	limit := len(raw) + 64
	if !backupRowFits(b, nil, nil, limit) || backupRowFits(b, []*transfer{active}, nil, limit) || backupRowFits(b, nil, []transferSpec{{Local: local}}, limit) {
		t.Fatal("missing/new escaped stamp not budgeted")
	}
	if len(b.Files) != 1 {
		t.Fatal("sizing mutated live stamps")
	}
	// A legacy rule can be near its real serialized limit without any huge file.
	q, tree, id := scanFixture(t)
	rule := q.rule(id)
	rule.Files[strings.Repeat("x", backupStampRowBudget)] = [2]int64{1, 2}
	if e := os.WriteFile(filepath.Join(tree, "eligible"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	r, e := q.scanBackupReport(context.Background(), id)
	if e != nil || !r.StampLimit || r.Added != 0 || len(q.items) != 0 || r.Pending {
		t.Fatal(r, e)
	}
	// Rule unchanged, unrelated queue mutations remain usable.
	if e = q.save(); e != nil {
		t.Fatal(e)
	}
}
