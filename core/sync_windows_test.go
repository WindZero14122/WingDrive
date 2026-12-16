package main

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

type syncEntry struct {
	treeEntry
	text string
}

func (e syncEntry) ContentMD5() string { return fmt.Sprintf("%x", md5.Sum([]byte(e.text))) }
func (e syncEntry) Size() int64        { return int64(len(e.text)) }

func TestSyncPlanAndConflict(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	stop()
	q := &transferQueue{ctx: ctx, file: filepath.Join(t.TempDir(), "queue.dpapi")}
	root := t.TempDir()
	remote := "Agent Space/" + filepath.Base(root)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("local.txt", "ours")
	write("both.txt", "common")
	add := request{Op: "addBackup", TwoWay: true, Local: root, Path: "Agent Space"}
	if _, err := q.configureBackup(add); err != nil {
		t.Fatal(err)
	}
	add.Family = "other"
	if _, err := q.configureBackup(add); !errors.Is(err, errBackupRule) {
		t.Fatal(err)
	}
	b := q.backups[0]
	both := syncEntry{treeEntry{name: "both.txt"}, "common"}
	d := treeSource{remote: {both, syncEntry{treeEntry{name: "cloud.txt"}, "theirs"}}}
	scan := func(want int) {
		t.Helper()
		n, err := q.scanSync(context.Background(), b, d)
		if err != nil || n != want {
			t.Fatal(n, err)
		}
	}
	scan(2)
	if !q.items[0].Upload || q.items[1].Upload || !q.items[1].TwoWay || q.items[1].Path != remote+"/cloud.txt" || b.Common["both.txt"] != both.ContentMD5() {
		t.Fatal(q.items, b)
	}
	scan(0)
	both.text = "cloud edit"
	d[remote][0] = both
	scan(1)
	download := q.items[2]
	if download.Upload {
		t.Fatal("cloud-only change must be inbound")
	}
	download.observed, _ = os.Lstat(download.Local)
	download.State = "conflict"
	if err := q.reverseSync(download); err != nil {
		t.Fatal(err)
	}
	upload := q.items[2]
	if !upload.Upload || upload.replace != nil || upload.Path != remote {
		t.Fatal(upload)
	}
	upload.observed = both
	upload.State = "conflict"
	if err := q.reverseSync(upload); err != nil {
		t.Fatal(err)
	}
	if q.items[2].Upload || q.items[2].replace != nil || q.items[2].ID != both.ID() {
		t.Fatal(q.items[2])
	}
	q.items = q.items[:2]
	write("both.txt", "our edit")
	scan(1)
	if !q.items[2].Upload || q.items[2].replace != nil {
		t.Fatal("unsafe concurrent change")
	}
	d[remote] = []fs.DirEntry{syncEntry{treeEntry{name: "BOTH.txt"}, "case conflict"}}
	if _, err := q.scanSync(context.Background(), b, d); !errors.Is(err, errUnsafeTree) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "both.txt"))
	if err != nil || string(data) != "our edit" {
		t.Fatal(err)
	}
}
