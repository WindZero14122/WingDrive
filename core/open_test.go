package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalTarget(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"资料.PDF", "file.txt.exe", "test.cmd", "test.lnk", "test.ps1"} {
		file := filepath.Join(root, name)
		if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
		job := &transfer{transferView: transferView{Key: "k", State: "done", transferSpec: transferSpec{Local: file, Size: 4, Root: root}}}
		q := transferQueue{items: []*transfer{job}}
		check := func(key string, reveal, allowed bool) {
			t.Helper()
			path, err := q.localTarget(key, reveal)
			if (err == nil) != allowed || (allowed && path != file) {
				t.Fatalf("%s reveal=%v allowed=%v: %q %v", name, reveal, allowed, path, err)
			}
		}
		check("k", true, true)
		check("k", false, name == "资料.PDF")
		check(file, true, false)
		job.Size++
		check("k", false, false)
		job.Upload = true
		check("k", true, false)
		job.Upload = false
		job.State = "paused"
		check("k", true, false)
		job.State = "done"
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
		check("k", true, false)
	}
}
