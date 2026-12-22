package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func scanFixture(t *testing.T) (*transferQueue, string, string) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	stop()
	q := &transferQueue{ctx: ctx, file: filepath.Join(t.TempDir(), "queue.dpapi")}
	root := t.TempDir()
	rules, e := q.configureBackup(request{Op: "addBackup", Local: root, Path: "dest"})
	if e != nil {
		t.Fatal(e)
	}
	return q, root, rules[0].ID
}
func makeJunction(t *testing.T, target, link string) {
	t.Helper()
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop';New-Item -ItemType Junction -Path $env:WING_TEST_LINK -Target $env:WING_TEST_TARGET | Out-Null")
	cmd.Env = append(os.Environ(), "WING_TEST_LINK="+link, "WING_TEST_TARGET="+target)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("fixture junction: %v %s", e, out)
	}
}
func TestBackupMixedAndRootLink(t *testing.T) {
	q, root, id := scanFixture(t)
	outside := t.TempDir()
	if e := os.WriteFile(filepath.Join(outside, "never-upload"), []byte("outside"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, n := range []string{"empty", "linksOnly"} {
		if e := os.Mkdir(filepath.Join(root, n), 0700); e != nil {
			t.Fatal(e)
		}
	}
	makeJunction(t, outside, filepath.Join(root, "linksOnly", "alias"))
	file := filepath.Join(root, "ordinary")
	if e := os.WriteFile(file, []byte("ok"), 0600); e != nil {
		t.Fatal(e)
	}
	r, e := q.scanBackupReport(context.Background(), id)
	if e != nil || r.Added != 2 || r.Links != 1 || r.Pending {
		t.Fatal(r, e)
	}
	for _, item := range q.items {
		if !slices.Contains([]string{"ordinary", "empty"}, filepath.Base(item.Local)) {
			t.Fatal(item.Local)
		}
	}
	// Same source substitution after enqueue is not authorized by matching timestamps.
	old := filepath.Join(root, "old")
	if e = os.Rename(file, old); e != nil {
		t.Fatal(e)
	}
	makeJunction(t, outside, file)
	for _, it := range q.items {
		if it.Local == file {
			f, _, e := backupSource(it)
			if e == nil {
				f.Close()
				t.Fatal("substituted source was opened")
			}
		}
	}
	if e = os.Rename(root, root+"-old"); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = os.Remove(root); _ = os.Rename(root+"-old", root) })
	makeJunction(t, outside, root)
	if _, e = q.scanBackupReport(context.Background(), id); e == nil {
		t.Fatal("root link accepted")
	}
}
func TestBackupFoldedNamesSkipBoth(t *testing.T) {
	var r backupScanReport
	got := backupSafeNames([]string{"OK", "nested", "Foo", "foo", "name.", "K", "K"}, &r)
	if !slices.Equal(got, []string{"OK", "nested"}) || r.Conflicts != 4 || r.Names != 1 {
		t.Fatal(got, r)
	}
}
func TestBackupBoundedResume(t *testing.T) {
	q, root, id := scanFixture(t)
	// The first 5000 leaves include successful stamps, a pending transfer and
	// an unchanged duplicate target. An additional 257 files require two scans.
	b := q.rule(id)
	for i := 0; i < maxJobs+backupBatch+1; i++ {
		n := fmt.Sprintf("%05d", i)
		p := filepath.Join(root, n)
		if e := os.WriteFile(p, []byte("x"), 0600); e != nil {
			t.Fatal(e)
		}
		if i < maxJobs {
			fi, e := os.Stat(p)
			if e != nil {
				t.Fatal(e)
			}
			s := backupStamp(fi)
			b.Files[n] = s
			q.items = append(q.items, &transfer{BackupID: id, transferView: transferView{transferSpec: transferSpec{Upload: true, Local: p, Path: "dest/" + filepath.Base(root), Size: s[0]}, State: "done", Key: fmt.Sprintf("%032x", i+1)}, Modified: s[1]})
		}
	}
	r, e := q.scanBackupReport(context.Background(), id)
	if e != nil || r.Added != backupBatch || !r.Pending || len(q.items) != maxJobs {
		t.Fatal(r, e, len(q.items))
	}
	for _, it := range q.items {
		if !it.finished() {
			it.State = "done"
			q.markBackup(it)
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
	if e != nil || r.Added != 1 || r.Pending {
		t.Fatal(r, e)
	}
	r, e = q2.scanBackupReport(context.Background(), id)
	if e != nil || r.Added != 0 || r.Pending {
		t.Fatal(r, e)
	}
}
