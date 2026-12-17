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

func TestGuardedFamilyPutAvoidsAnotherAncestorWalk(t *testing.T) {
	var paths, leaves, remoteParent atomic.Int32
	remoteParent.Store(10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/family/file/listFiles.action" || r.URL.Query().Get("familyId") != "123" {
			t.Error("unexpected endpoint or family scope")
			http.NotFound(w, r)
			return
		}
		switch r.URL.Query().Get("folderId") {
		case "":
			paths.Add(1)
			fmt.Fprintf(w, "{\"fileListAO\":{\"count\":1,\"fileList\":[],\"folderList\":[{\"id\":%d,\"parentId\":99,\"name\":\"target\"}]}}", remoteParent.Load())
		case "10":
			leaves.Add(1)
			fmt.Fprint(w, "{\"fileListAO\":{\"count\":1,\"fileList\":[{\"id\":20,\"parentId\":\"10\",\"name\":\"file.txt\",\"size\":4}],\"folderList\":[]}}")
		default:
			t.Error("lookup left the previously observed parent")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	family := newTestFamilyAPI(t, server.URL)
	d := drivepkg.New(&familyBackend{family})
	ctx := context.Background()
	put := func(id string) error {
		_, err := d.Put(ctx, "target/file.txt", strings.NewReader("data"), 4, drivepkg.PutOptions{Exclusive: true, ParentID: id})
		return err
	}
	if err := put(""); !errors.Is(err, fs.ErrExist) || paths.Load() != 2 || leaves.Load() != 1 {
		t.Fatalf("old path: stat paths=%d, leaves=%d, err=%v", paths.Load(), leaves.Load(), err)
	}
	paths.Store(0)
	leaves.Store(0)
	if err := put("10"); !errors.Is(err, fs.ErrExist) || paths.Load() != 1 || leaves.Load() != 1 {
		t.Fatalf("guarded path: stat paths=%d, leaves=%d, err=%v", paths.Load(), leaves.Load(), err)
	}
	paths.Store(0)
	leaves.Store(0)
	remoteParent.Store(11)
	if err := put("10"); !errors.Is(err, drivepkg.ErrUploadParentChanged) || paths.Load() != 1 || leaves.Load() != 0 {
		t.Fatalf("rebound path: stat paths=%d, leaves=%d, err=%v", paths.Load(), leaves.Load(), err)
	}
}

func TestConcurrentFamilyObservationsRemainScoped(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		family := q.Get("familyId")
		if r.URL.Path != "/family/file/listFiles.action" || (family != "123" && family != "456") {
			t.Error("unexpected endpoint or family scope")
			http.NotFound(w, r)
			return
		}
		parentID := family + "0"
		switch q.Get("folderId") {
		case "":
			fmt.Fprintf(w, "{\"fileListAO\":{\"count\":1,\"fileList\":[],\"folderList\":[{\"id\":%s,\"parentId\":99,\"name\":\"shared\"}]}}", parentID)
		case parentID:
			fmt.Fprintf(w, "{\"fileListAO\":{\"count\":1,\"fileList\":[{\"id\":%s1,\"parentId\":\"%s\",\"name\":\"file.txt\",\"size\":4}],\"folderList\":[]}}", family, parentID)
		default:
			t.Error("looked up a folder belonging to another family")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	one := newTestFamilyAPI(t, server.URL)
	two := &familyAPI{base: one.base, selector: "456", familyID: "456", root: newFamilyRoot("456")}
	answer := make(chan error, 12)
	for i := 0; i < 6; i++ {
		for _, scope := range []*familyAPI{one, two} {
			scope := scope
			go func() {
				d := drivepkg.New(&familyBackend{scope})
				dir, file, err := d.ObserveTarget(context.Background(), "shared/file.txt")
				if err == nil && (dir.ID() != scope.id()+"0" || file.ID() != scope.id()+"1") {
					err = errors.New("wrong parent/file identity")
				}
				answer <- err
			}()
		}
	}
	for i := 0; i < cap(answer); i++ {
		if err := <-answer; err != nil {
			t.Fatal(err)
		}
	}
}

func TestFamilyFreshParentGuardAbortsBeforeIntentOrCommit(t *testing.T) {
	var commits, remoteParent atomic.Int32
	remoteParent.Store(10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/family/file/listFiles.action":
			if r.URL.Query().Get("familyId") != "123" {
				t.Error("unexpected family scope")
			}
			if r.URL.Query().Get("folderId") == "" {
				fmt.Fprintf(w, "{\"fileListAO\":{\"count\":1,\"fileList\":[],\"folderList\":[{\"id\":%d,\"parentId\":99,\"name\":\"target\"}]}}", remoteParent.Load())
			} else {
				fmt.Fprint(w, "{\"fileListAO\":{\"count\":0,\"fileList\":[],\"folderList\":[]}}")
			}
		case "/family/commitMultiUploadFile":
			commits.Add(1)
			fmt.Fprint(w, "{\"code\":\"SUCCESS\"}")
		default:
			t.Error("unexpected operation")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	family := newTestFamilyAPI(t, server.URL)
	d := drivepkg.New(&familyBackend{family})
	ctx := context.Background()
	original, _, err := d.ObserveTarget(ctx, "target/file.txt")
	if !errors.Is(err, fs.ErrNotExist) || original == nil || original.ID() != "10" {
		t.Fatalf("preflight expected an empty folder 10, got %v, %v", original, err)
	}
	remoteParent.Store(11)
	u := newTestFamilyUploader(family, server.URL)
	intent := false
	u.ctx = OnUploadCommitIntent(BeforeUploadCommit(ctx, func() error {
		current, _, err := d.ObserveTarget(ctx, "target/file.txt")
		if current == nil || current.ID() != original.ID() {
			return drivepkg.ErrUploadParentChanged
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}), func(string) error {
		intent = true
		return nil
	})
	if err := u.commitUpload(&staticUpload{parentID: "10", name: "file.txt", data: "data"}, "unit-test", true); !errors.Is(err, drivepkg.ErrUploadParentChanged) || intent || commits.Load() != 0 {
		t.Fatalf("changed target: err=%v intent=%t commits=%d", err, intent, commits.Load())
	}
}
