package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	drivepkg "github.com/gowsp/cloud189/pkg/drive"
)

func TestObservedFamilyPutSharesFreshInitialObservation(t *testing.T) {
	const dest = "target/file.txt"
	var parent, leaf atomic.Int32
	var exists atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/family/file/listFiles.action" {
			t.Error("rejected preflight reached a write")
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("folderId") {
		case "":
			parent.Add(1)
			fmt.Fprint(w, "{\"fileListAO\":{\"count\":1,\"fileList\":[],\"folderList\":[{\"id\":10,\"parentId\":99,\"name\":\"target\"}]}}")
		case "10":
			leaf.Add(1)
			if exists.Load() {
				fmt.Fprint(w, "{\"fileListAO\":{\"count\":1,\"fileList\":[{\"id\":20,\"parentId\":10,\"name\":\"file.txt\",\"size\":4}],\"folderList\":[]}}")
			} else {
				fmt.Fprint(w, "{\"fileListAO\":{\"count\":0,\"fileList\":[],\"folderList\":[]}}")
			}
		default:
			t.Error("unexpected parent scope")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	d := drivepkg.New(&familyBackend{newTestFamilyAPI(t, server.URL)})
	ctx := context.Background()
	opts := drivepkg.PutOptions{Exclusive: true}
	exists.Store(true)
	pin, _, err := d.ObserveTarget(ctx, dest)
	if err != nil {
		t.Fatal(err)
	}
	old := opts
	old.ParentID = pin.ID()
	if _, err = d.Put(ctx, dest, strings.NewReader("data"), 4, old); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	if parent.Load() != 2 || leaf.Load() != 2 {
		t.Fatalf("old double preflight: parent=%d leaf=%d", parent.Load(), leaf.Load())
	}
	parent.Store(0)
	leaf.Store(0)
	exists.Store(false)
	halt := errors.New("fixture stops before upload")
	var pinned string
	_, err = d.PutObserved(ctx, dest, strings.NewReader("data"), 4, opts, func(folder, child drivepkg.Entry, e error) error {
		if folder.ID() != "10" || child != nil || !errors.Is(e, fs.ErrNotExist) {
			t.Fatalf("wrong first observation: %v/%v/%v", folder, child, e)
		}
		pinned = folder.ID()
		return halt
	})
	if !errors.Is(err, halt) || parent.Load() != 1 || leaf.Load() != 1 {
		t.Fatalf("shared preflight: err=%v parent=%d leaf=%d", err, parent.Load(), leaf.Load())
	}
	exists.Store(true)
	current, child, err := d.ObserveTarget(ctx, dest)
	if err != nil || current.ID() != pinned || child.ID() != "20" || parent.Load() != 2 || leaf.Load() != 2 {
		t.Fatalf("fresh precommit observation missed a newly appeared leaf: %v/%v/%v", current, child, err)
	}
}
