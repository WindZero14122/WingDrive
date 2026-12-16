package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gowsp/cloud189/pkg/app"
)

// Optional package-to-package check. Use a synthetic login and no cloud calls.
func TestPackagedQueueMigration(t *testing.T) {
	old, current := os.Getenv("WING_OLD_CORE"), os.Getenv("WING_NEW_CORE")
	if old == "" || current == "" {
		t.Skip("requires pre-SQLite and current packaged helpers")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	vault := defaultVault()
	if err := vault.save(fakeAccount(t, "13000000001")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(filepath.Dir(vault.file), "tasks-"+vault.queueID+".dpapi")
	local := t.TempDir()
	var ruleID string
	for i, exe := range []string{old, current, current} {
		cmd := exec.CommandContext(t.Context(), exe)
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		enc, dec := json.NewEncoder(in), json.NewDecoder(out)
		call := func(req request, dest any) {
			t.Helper()
			var reply struct {
				Error  string
				Result json.RawMessage
			}
			if enc.Encode(req) != nil || dec.Decode(&reply) != nil || reply.Error != "" || dest != nil && json.Unmarshal(reply.Result, dest) != nil {
				t.Fatalf("%d %s: %s", i, req.Op, reply.Error)
			}
		}
		var restored bool
		call(request{Op: "restore"}, &restored)
		if !restored {
			t.Fatal("restore")
		}
		var rules []backupView
		want := limits{4, 321, 234}
		if i == 0 {
			call(request{Op: "setLimits", Limits: want}, nil)
			call(request{Op: "addBackup", Local: local, Path: "Agent Space", TwoWay: true}, &rules)
			if len(rules) != 1 {
				t.Fatal("legacy rule")
			}
			ruleID = rules[0].ID
			call(request{Op: "pauseBackup", ID: ruleID}, nil)
		} else {
			var got limits
			call(request{Op: "limits"}, &got)
			call(request{Op: "backups"}, &rules)
			if got != want || len(rules) != 1 || !rules[0].Paused || !rules[0].TwoWay || rules[0].ID != ruleID || rules[0].Local != local {
				t.Fatal("settings or rule lost")
			}
		}
		in.Close()
		if err = cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(file)
		if err != nil || bytes.HasPrefix(data, []byte(sqliteHeader)) != (i > 0) {
			t.Fatal("unexpected queue format", i, err)
		}
	}
}

func queueRows(t *testing.T, file string) map[string][]byte {
	t.Helper()
	db, err := openQueueDB(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	rows, err := db.readRows()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestSQLiteMigration(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "tasks-test.dpapi")
	rule := &backupRule{backupView: backupView{ID: strings.Repeat("b", 32), TwoWay: true, Local: dir, Family: "12", Path: "Agent Space"}, Identity: "private-marker", Files: map[string][2]int64{"private.bin": {123, 456}}, Common: map[string]string{"private.bin": "private-digest"}}
	item := &transfer{transferView: transferView{Key: strings.Repeat("f", 32), State: "running", Done: app.UploadPartSize, transferSpec: transferSpec{Upload: true, Local: filepath.Join(dir, "private.bin"), Path: "Agent Space", Size: 2 * app.UploadPartSize}}, BackupID: rule.ID, Checkpoint: app.UploadCheckpoint{Parts: 1, UploadID: "private-upload"}}
	saved := queueSnapshot{Items: []*transfer{item}, Limits: limits{2, 100, 200}, Backups: []*backupRule{rule}}
	raw, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := cryptSession(raw, true)
	if err != nil || os.WriteFile(file, sealed, 0600) != nil {
		t.Fatal("fixture")
	}
	for range 2 {
		q := transferQueue{file: file}
		if err = q.load(); err != nil {
			t.Fatal(err)
		}
		if len(q.items) != 1 || q.items[0].State != "paused" || q.items[0].Done != item.Done || q.items[0].Checkpoint != item.Checkpoint || q.limits != saved.Limits || q.rule(rule.ID).Common["private.bin"] != "private-digest" || q.rule(rule.ID).Files["private.bin"][1] != 456 {
			t.Fatal("lost migration state")
		}
	}
	dbBytes, err := os.ReadFile(file)
	if err != nil || !bytes.HasPrefix(dbBytes, []byte(sqliteHeader)) || bytes.Contains(dbBytes, []byte("private")) || bytes.Contains(dbBytes, []byte("Agent Space")) {
		t.Fatal("invalid storage")
	}
	other := filepath.Join(dir, "tasks-other.dpapi")
	if os.WriteFile(other, dbBytes, 0600) != nil {
		t.Fatal("copy")
	}
	if (&transferQueue{file: other}).load() == nil {
		t.Fatal("accepted foreign queue")
	}
	db, err := openQueueDB(file)
	if err != nil {
		t.Fatal(err)
	}
	err = db.exec("DELETE FROM records WHERE id=?", []byte("t"+item.Key))
	db.close()
	if err != nil || (&transferQueue{file: file}).load() == nil {
		t.Fatal("missing record accepted", err)
	}
}

func TestSQLiteFailurePreservesQueue(t *testing.T) {
	file := filepath.Join(t.TempDir(), "tasks-invalid.dpapi")
	sealed, err := cryptSession([]byte(`{"Limits":{"Parallel":3},"Items":[null]}`), true)
	if err != nil || os.WriteFile(file, sealed, 0600) != nil {
		t.Fatal("fixture")
	}
	if (&transferQueue{file: file}).load() == nil {
		t.Fatal("corrupt legacy queue accepted")
	}
	actual, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(sealed, actual) {
		t.Fatal("overwrote invalid input")
	}
	q := transferQueue{file: file}
	if q.save() == nil {
		t.Fatal("new queue overwrote existing file")
	}
	q.legacyData = []byte("earlier version")
	if q.save() == nil {
		t.Fatal("stale migration overwrote existing file")
	}
	actual, err = os.ReadFile(file)
	if err != nil || !bytes.Equal(sealed, actual) {
		t.Fatal("source changed")
	}
}

func TestSQLiteCapacityAndRollback(t *testing.T) {
	dir := t.TempDir()
	q := transferQueue{file: filepath.Join(dir, "queue.dpapi")}
	specs := make([]transferSpec, maxJobs)
	for i := range specs {
		name := fmt.Sprintf("private-long-name-%05d.bin", i)
		specs[i] = transferSpec{Local: filepath.Join(dir, name), Path: name, ID: name}
	}
	start := time.Now()
	if err := q.enqueue(specs); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d jobs first commit and verification: %v", len(specs), time.Since(start))
	if !errors.Is(q.enqueue(specs[:1]), errFull) {
		t.Fatal("exceeded capacity")
	}
	before := queueRows(t, q.file)
	first, second := q.items[0], q.items[1]
	first.Error = "updated"
	first.State = "failed"
	start = time.Now()
	if err := q.save(); err != nil {
		t.Fatal(err)
	}
	t.Logf("single change: %v", time.Since(start))
	after := queueRows(t, q.file)
	for id, raw := range before {
		if bytes.Equal(raw, after[id]) == (id == "index" || id == "t"+first.Key) {
			t.Fatal("unexpected rewrite", id)
		}
	}
	first.Error = "uncommitted"
	old := second.Key
	second.Key = first.Key
	if q.save() == nil {
		t.Fatal("duplicate id accepted")
	}
	second.Key = old
	restored := transferQueue{file: q.file}
	if err := restored.load(); err != nil || len(restored.items) != maxJobs || restored.items[0].Error != "updated" || restored.items[1].Key != old {
		t.Fatal("rollback failed", err)
	}
	if restored.save() != nil || q.save() == nil {
		t.Fatal("stale writer accepted")
	}
}
