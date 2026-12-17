package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gowsp/cloud189/pkg/drive"
)

func TestUploadFolderPlan(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "tree")
	if err := os.MkdirAll(filepath.Join(src, "sub", "empty"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{src, filepath.Join(src, "sub")} {
		if err := os.WriteFile(filepath.Join(dir, "one.txt"), []byte(dir), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := session{}
	tasks := []transferSpec{{Upload: true, Path: "parent", Local: src, Family: "123"}}
	result, err := s.expand(context.Background(), tasks, 3)
	if err != nil || len(result) != 3 {
		t.Fatal(result, err)
	}
	for i, task := range result {
		if task.Root != root || task.Base != "parent" || task.Family != "123" || task.Dir != (i == 1) || task.Path != []string{"parent/tree", "parent/tree/sub", "parent/tree/sub"}[i] {
			t.Fatal(task)
		}
	}
	if partial, err := s.expand(context.Background(), tasks, 2); !errors.Is(err, errFull) || partial != nil {
		t.Fatal("partial batch", partial, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.expand(ctx, tasks, 3); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type treeEntry struct {
	drive.Entry
	name string
	dir  bool
}

func (e treeEntry) Name() string { return e.name }
func (e treeEntry) ID() string   { return e.name }
func (e treeEntry) IsDir() bool  { return e.dir }
func (e treeEntry) Size() int64  { return 5 }

type treeSource map[string][]fs.DirEntry

func (f treeSource) StatContext(_ context.Context, name string) (drive.Entry, error) {
	return treeEntry{name: filepath.Base(name), dir: true}, nil
}
func (f treeSource) ReadDirContext(_ context.Context, name string) ([]fs.DirEntry, error) {
	return f[name], nil
}

func TestDownloadFolderPlan(t *testing.T) {
	root := t.TempDir()
	src := transferSpec{Dir: true, Root: root, Local: filepath.Join(root, "tree"), ID: "tree", Path: "tree"}
	d := treeSource{"tree": {treeEntry{name: "empty", dir: true}, treeEntry{name: "one.txt"}}}
	p := folderPlan{remaining: 3}
	if err := p.download(context.Background(), d, src, 0); err != nil || len(p.tasks) != 2 {
		t.Fatal(err, p.tasks)
	}
	if p.tasks[1].ID != "one.txt" || p.tasks[1].Size != 5 || p.tasks[1].Path != "tree/one.txt" {
		t.Fatal(p.tasks)
	}
	if _, err := os.Stat(src.Local); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("planning created directory")
	}
	empty := &transfer{transferView: transferView{transferSpec: p.tasks[0]}}
	if err := localParents(empty, true); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(src.Local, "empty")); err != nil || !info.IsDir() {
		t.Fatal(err)
	}
	for _, bad := range []string{"..", "../file", "a\\b", "file.", "a:b", "one.TXT", "a\x00b"} {
		d["tree"] = []fs.DirEntry{treeEntry{name: "one.txt"}, treeEntry{name: bad}}
		p.tasks = nil
		if err := p.download(context.Background(), d, src, 0); !errors.Is(err, errUnsafeTree) {
			t.Fatal(bad, err)
		}
	}
	src.ID = "old"
	if err := p.download(context.Background(), d, src, 0); !errors.Is(err, drive.ErrChanged) {
		t.Fatal(err)
	}
}

func TestFolderLinkRefused(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(out, link); err != nil {
		t.Skip(err)
	}
	s := session{}
	if _, err := s.expand(context.Background(), []transferSpec{{Path: ".", Local: root, Upload: true}}, 10); !errors.Is(err, errUnsafeTree) {
		t.Fatal(err)
	}
	item := &transfer{transferView: transferView{transferSpec: transferSpec{Root: root, Local: filepath.Join(link, "file")}, Key: "sample"}}
	if err := localParents(item, true); !errors.Is(err, errUnsafeTree) {
		t.Fatal(err)
	}
	if err := os.WriteFile(item.part(), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := removePart(item); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(item.part()); err != nil {
		t.Fatal("removed through link")
	}
}

type mockFolderPreparer struct {
	stat func(context.Context, string) (drive.Entry, error)
	make func(context.Context, string, fs.FileMode) error
}

func (f mockFolderPreparer) StatContext(ctx context.Context, name string) (drive.Entry, error) {
	return f.stat(ctx, name)
}
func (f mockFolderPreparer) Mkdir(ctx context.Context, name string, mode fs.FileMode) error {
	return f.make(ctx, name, mode)
}

func TestFamilyFolderAlreadyExistsWhileCreationLockHeld(t *testing.T) {
	root := t.TempDir()
	task := &transfer{transferView: transferView{transferSpec: transferSpec{
		Upload: true, Family: "scope", Root: root, Local: filepath.Join(root, "one.txt"), Base: ".", Path: "existing",
	}}}
	var q transferQueue
	q.mkdir.Lock()
	result := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		result <- q.prepareFolder(ctx, mockFolderPreparer{stat: func(_ context.Context, path string) (drive.Entry, error) {
			if path != task.Path {
				return nil, fs.ErrInvalid
			}
			return treeEntry{name: path, dir: true}, nil
		}, make: func(context.Context, string, fs.FileMode) error { return fs.ErrExist }}, task)
	}()
	select {
	case err := <-result:
		q.mkdir.Unlock()
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		q.mkdir.Unlock()
		<-result
		t.Fatal("an existing family's folder was blocked by the creation lock")
	}
}

func TestFamilyFolderChecksAgainAfterMissAndRejectsFileCollision(t *testing.T) {
	root := t.TempDir()
	task := &transfer{transferView: transferView{transferSpec: transferSpec{
		Upload: true, Family: "scope", Root: root, Local: filepath.Join(root, "one.txt"), Base: ".", Path: "new",
	}}}
	for _, isDir := range []bool{true, false} {
		calls := 0
		var q transferQueue
		err := q.prepareFolder(context.Background(), mockFolderPreparer{stat: func(_ context.Context, path string) (drive.Entry, error) {
			calls++
			if calls == 1 {
				return nil, fs.ErrNotExist
			}
			return treeEntry{name: path, dir: isDir}, nil
		}, make: func(context.Context, string, fs.FileMode) error {
			t.Fatal("miss must be rechecked before making any folder")
			return nil
		}}, task)
		if calls != 2 || (isDir && err != nil) || (!isDir && !errors.Is(err, fs.ErrExist)) {
			t.Fatalf("dir=%t, stat calls=%d, err=%v", isDir, calls, err)
		}
	}
}
