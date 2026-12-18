package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/gowsp/cloud189/pkg/app"
)

func sourceTestFile(t *testing.T, root, rel string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestBulkSourcePreviewMatchesScan(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	for _, name := range []string{"NODE_MODULES/link/hidden", "src/.dart_tool/nested", ".git", "foo/Dist/release", "build/not-selected", "src/main.go", "build.rs", "assets/distinct/image.png", "docs/cache/data", "src/dist"} {
		sourceTestFile(t, root, name)
	}
	if e := os.MkdirAll(filepath.Join(root, "empty"), 0700); e != nil {
		t.Fatal(e)
	}

	before, e := os.ReadFile(filepath.Join(root, ".git"))
	if e != nil {
		t.Fatal(e)
	}
	// Account-dependent wrapper must not create a queue, clear unrelated
	// read-only state or request anything from this unconnected client.
	s := session{client: app.New("", "")}
	raw, e := s.run(context.Background(), request{Op: "bulkSourcePreview", Local: root})
	if e != nil {
		t.Fatal(e)
	}
	identity, e := backupIdentity(root)
	if e != nil {
		t.Fatal(e)
	}
	want := bulkSourcePreview{PreviewIdentity: identity, Included: 6, Excluded: 5, Examples: []string{".git", "NODE_MODULES", "build", "foo/Dist", "src/.dart_tool"}}
	got := raw.(bulkSourcePreview)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("preview %+v != %+v", got, want)
	}
	after, e := os.ReadFile(filepath.Join(root, ".git"))
	if e != nil || !reflect.DeepEqual(before, after) || s.queue != nil {
		t.Fatalf("preview modified disk or created queue: %v", e)
	}
	if _, e := (&session{}).run(context.Background(), request{Op: "bulkSourcePreview", Local: root}); !errors.Is(e, fs.ErrPermission) {
		t.Fatalf("preview called without account: %v", e)
	}
	g := bulkGroup{ID: bulkTestID, Local: root, Identity: identity, Path: "projects", SourcePolicy: bulkSourceV1}
	var included []string
	scan := func() error {
		included = nil
		return scanBulkTree(g, func(row *transfer) error {
			rel, err := filepath.Rel(root, row.Local)
			if err != nil {
				return err
			}
			included = append(included, filepath.ToSlash(rel))
			return nil
		}, func() error { return nil })
	}
	if e := scan(); e != nil {
		t.Fatal(e)
	}
	slices.Sort(included)
	if !reflect.DeepEqual(included, []string{"assets/distinct/image.png", "build.rs", "docs/cache/data", "empty", "src/dist", "src/main.go"}) {
		t.Fatalf("filtered scan: %v", included)
	}
	g.SourcePolicy = ""
	if e := scan(); e != nil {
		t.Fatal(e)
	}
	if len(included) != 11 || !slices.Contains(included, "NODE_MODULES/link/hidden") || !slices.Contains(included, ".git") {
		t.Fatalf("full scan changed: %v", included)
	}
}

func TestBulkSourceEveryChildOmittedAndPreviewBounds(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	for i := 0; i < 24; i++ {
		sourceTestFile(t, root, string(rune('a'+i))+"/node_modules/ignored")
	}
	raw, e := previewBulkSource(context.Background(), root)
	if e != nil {
		t.Fatal(e)
	}
	got := raw.(bulkSourcePreview)
	if got.Included != 0 || got.Excluded != 24 || got.Unsupported != 0 || len(got.Examples) != maxSourceExamples {
		t.Fatalf("all excluded: %+v", got)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, e := previewBulkSource(ctx, root); !errors.Is(e, context.Canceled) {
		t.Fatalf("canceled: %v", e)
	}
	// Exact exclusion roots are skipped without inspection, including reparse points.
	if !sourceExcluded("NoDe_MoDuLeS", "", false, true) || sourceExcluded("node_modules_backup", "", true, false) {
		t.Fatal("exact-name rule not enforced")
	}
	raw, e = previewBulkSource(context.Background(), filepath.Join(root, "a", "node_modules"))
	if e != nil {
		t.Fatal(e)
	}
	got = raw.(bulkSourcePreview)
	if got.Included != 0 || got.Excluded != 1 || !reflect.DeepEqual(got.Examples, []string{"."}) {
		t.Fatalf("selected folder itself excluded: %+v", got)
	}
}

func TestBulkSourcePolicyPersistsAndRejectsMixing(t *testing.T) {
	_, b := testBulkQueue(t)
	r := request{Op: "bulkSourceStart", ID: bulkTestID, Local: filepath.Join(filepath.Dir(b.file), "project"), Path: "target"}
	sourceTestFile(t, r.Local, "src/main.go")
	sourceTestFile(t, r.Local, "node_modules/ignored.txt")
	r.PreviewIdentity, _ = backupIdentity(r.Local)
	defer func() { closeBulk(t, b) }()
	opened, e := b.startGroup(r)
	if e != nil || !opened.SourceOnly {
		t.Fatalf("starting filtered: %+v %v", opened, e)
	}
	r.Op, r.PreviewIdentity = "bulkStart", ""
	if _, e = b.startGroup(r); !errors.Is(e, errBulkSourceMode) {
		t.Fatalf("mixed replay: %v", e)
	}
	r.ID = bulkSecondID
	if _, e = b.startGroup(r); !errors.Is(e, errBulkSourceMode) {
		t.Fatalf("mixed active group: %v", e)
	}
	r.Op = "bulkSourceStart"
	r.PreviewIdentity, _ = backupIdentity(r.Local)
	again, e := b.startGroup(r)
	if e != nil || again.ID != opened.ID || len(b.groups) != 1 {
		t.Fatalf("filtered idempotency: %+v %v", again, e)
	}

	if e = b.guardOrdinaryFolderUpload([]transferSpec{{Upload: true, Dir: true, Local: r.Local, Family: r.Family, Path: r.Path}}); !errors.Is(e, errBulkSourceMode) {
		t.Fatalf("ordinary enqueue crossed active filtered group: %v", e)
	}
	if e = b.guardOrdinaryFolderUpload([]transferSpec{{Upload: true, Dir: true, Local: r.Local, Family: r.Family, Path: "other"}}); e != nil {
		t.Fatalf("unrelated ordinary enqueue blocked: %v", e)
	}
	// This models the relevant fields surviving decoding by older builds.
	// They reject a manifest row with a nonabsolute Local before scanning.
	e = b.store.db.selectBulk("SELECT data FROM groups WHERE id=?", [][]byte{[]byte(bulkTestID)}, func(stmt queueStmt) error {
		raw, readErr := stmt.blob(0, maxQueueRow)
		if readErr != nil {
			return readErr
		}
		var legacy struct{ Local string }
		var encoded bulkGroup
		if readErr = b.store.read("group."+bulkTestID, raw, &legacy); readErr != nil {
			return readErr
		}
		if readErr = b.store.read("group."+bulkTestID, raw, &encoded); readErr != nil {
			return readErr
		}
		if filepath.IsAbs(legacy.Local) || encoded.SourceLocal != r.Local || encoded.SourcePolicy != bulkSourceV1 {
			t.Fatalf("filtered record is downgrade-unsafe: %+v", encoded)
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	_, b = reopenBulk(t, b)
	g := b.groups[bulkTestID]
	if g.SourcePolicy != bulkSourceV1 {
		t.Fatalf("policy lost: %+v", g)
	}
	var paths []string
	if e := scanBulkTree(g, func(row *transfer) error { paths = append(paths, row.Local); return nil }, func() error { return nil }); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(paths, []string{filepath.Join(r.Local, "src", "main.go")}) {
		t.Fatalf("restored scan: %v", paths)
	}
}

func TestBulkSourceRejectsExistingOrdinaryFolder(t *testing.T) {
	_, b := testBulkQueue(t)
	defer closeBulk(t, b)
	root := filepath.Join(filepath.Dir(b.file), "project")
	sourceTestFile(t, root, "src/main.go")
	b.q.items = []*transfer{{transferView: transferView{State: "queued", transferSpec: transferSpec{
		Local: filepath.Join(root, "src", "main.go"), Root: filepath.Dir(root), Path: "target/project/src", Base: "target", Upload: true,
	}}}}
	identity, _ := backupIdentity(root)
	if _, e := b.startGroup(request{Op: "bulkSourceStart", ID: bulkTestID, Local: root, Path: "target", PreviewIdentity: identity}); !errors.Is(e, errBulkSourceMode) {
		t.Fatalf("source start crossed ordinary folder: %v", e)
	}
	if b.store != nil || len(b.groups) != 0 {
		t.Fatal("conflicting request mutated manifest")
	}
}

func TestBulkSourcePreviewRejectsRootReplacementAndOldFlag(t *testing.T) {
	_, b := testBulkQueue(t)
	defer closeBulk(t, b)
	root := filepath.Join(filepath.Dir(b.file), "project")
	sourceTestFile(t, root, "source.txt")
	raw, err := previewBulkSource(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	identity := raw.(bulkSourcePreview).PreviewIdentity
	invalid := request{Op: "bulkStart", ID: bulkTestID, Local: root, Path: "target", SourceOnly: true}
	if _, err = b.startGroup(invalid); !errors.Is(err, fs.ErrInvalid) {
		t.Fatalf("ignored flag: %v", err)
	}
	if err = os.Rename(root, root+"-previous"); err != nil {
		t.Fatal(err)
	}
	sourceTestFile(t, root, "new.txt")
	r := request{Op: "bulkSourceStart", ID: bulkTestID, Local: root, Path: "target", PreviewIdentity: identity}
	if _, err = b.startGroup(r); !errors.Is(err, errBulkSourcePreviewStale) {
		t.Fatalf("stale root: %v", err)
	}
	r.PreviewIdentity = ""
	if _, err = b.startGroup(r); !errors.Is(err, errBulkSourcePreviewStale) {
		t.Fatalf("missing root identity: %v", err)
	}
	if b.store != nil || len(b.groups) != 0 {
		t.Fatal("stale preview wrote manifest")
	}
}
