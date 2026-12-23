package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	pkg "github.com/gowsp/cloud189/internal/app/upload"
	"github.com/gowsp/cloud189/pkg/drive"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type geometrySource struct {
	*staticUpload
	size, width int64
}

func (s geometrySource) Size() int64       { return s.size }
func (s geometrySource) SliceBytes() int64 { return s.width }
func (s geometrySource) SliceCount() int {
	if s.size == 0 {
		return 0
	}
	return int(1 + (s.size-1)/s.width)
}
func (s geometrySource) Part(i int64) pkg.Part { panic("unexpected payload") }

func TestPersonalGeometryOnWireAndRestart(t *testing.T) {
	const size int64 = 49150705091
	source := geometrySource{&staticUpload{parentID: "parent", name: "archive"}, size, 5 * pkg.SliceSize}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/keepUserSession.action":
			fmt.Fprint(w, "{}")
		case "/person/initMultiUpload":
			p := decryptUploadParams(t, r.FormValue("params"), "personal-secret-0123456789")
			if p.Get("fileSize") != "49150705091" || p.Get("sliceSize") != "52428800" || p.Get("fileMd5") != source.MD5() || p.Get("sliceMd5") != source.SliceMD5() {
				t.Errorf("unexpected init params %v", p)
			}
			fmt.Fprint(w, `{"code":"SUCCESS","data":{"uploadFileId":"synthetic"}}`)
		case "/person/commitMultiUploadFile":
			fmt.Fprint(w, `{"code":"SUCCESS"}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	u := newUploader(newTestFamilyAPI(t, srv.URL).base, personalUpload)
	u.uploadURL = srv.URL
	halt := errors.New("intentional local pause")
	var disk []byte
	u.ctx = TrackUpload(context.Background(), UploadCheckpoint{}, func(cp UploadCheckpoint) error { disk, _ = json.Marshal(cp); return halt })
	if err := u.Write(source); !errors.Is(err, halt) {
		t.Fatal(err)
	}
	var cp UploadCheckpoint
	if err := json.Unmarshal(disk, &cp); err != nil {
		t.Fatal(err)
	}
	// Old code deserializes the same fields and explicitly rejects Parts < 0
	// before uploadParts() and commitUpload(); unknown fields are ignored.
	var old struct {
		UploadID, MD5, Parent string
		Parts                 int
	}
	if err := json.Unmarshal(disk, &old); err != nil || old.UploadID == "" || old.Parts >= 0 {
		t.Fatal(old, err)
	}
	if !cp.validPlan(source, personalUpload) || cp.Scope != "/person" || cp.SourceBytes != size || cp.SliceBytes != source.width {
		t.Fatal(cp)
	}
	cp.Completed = 937
	if cp.ProgressBytes(size) != size-24919491 {
		t.Fatal(cp.ProgressBytes(size))
	}
	cp.Completed = 938
	if cp.ProgressBytes(size) != size || source.SliceCount() != 938 {
		t.Fatal(cp)
	}
	u.ctx = TrackUpload(context.Background(), cp, func(UploadCheckpoint) error { return nil })
	if err := u.Write(source); err != nil {
		t.Fatal(err)
	}
	// Every malformed resume is rejected before even a keepalive.
	for _, change := range []func(*UploadCheckpoint){func(c *UploadCheckpoint) { c.PlanVersion = 2 }, func(c *UploadCheckpoint) { c.MD5 = "wrong" }, func(c *UploadCheckpoint) { c.Parent = "other" }, func(c *UploadCheckpoint) { c.Scope = "/family" }, func(c *UploadCheckpoint) { c.SourceBytes-- }, func(c *UploadCheckpoint) { c.SourceName = "other" }, func(c *UploadCheckpoint) { c.SliceBytes++ }, func(c *UploadCheckpoint) { c.Completed++ }, func(c *UploadCheckpoint) { c.Parts = 0 }, func(c *UploadCheckpoint) { c.UploadID = "" }} {
		bad := cp
		change(&bad)
		before := calls.Load()
		u.ctx = TrackUpload(context.Background(), bad, func(UploadCheckpoint) error { t.Fatal("unexpected save"); return nil })
		if err := u.Write(source); !errors.Is(err, ErrSourceChanged) || calls.Load() != before {
			t.Fatal(bad, err)
		}
	}
	legacy := UploadCheckpoint{UploadID: "legacy", Parent: "parent", MD5: source.MD5(), Parts: 938}
	if legacy.validPlan(source, personalUpload) {
		t.Fatal("legacy silently relabelled")
	}
	source.width = pkg.SliceSize
	if source.SliceCount() != 4688 || !legacy.validPlan(source, personalUpload) || legacy.ProgressBytes(size) != 938*pkg.SliceSize {
		t.Fatal(legacy)
	}
	source.size = 200 << 30
	source.width = pkg.PersonalSliceBytes(source.size)
	if source.SliceCount() != 1862 {
		t.Fatal(source.SliceCount())
	}
}

type zeroSource struct{}

func (zeroSource) Read(b []byte) (int, error) { clear(b); return len(b), nil }

type finalTestPart struct {
	n    int
	size int64
}

func (p finalTestPart) Number() int     { return p.n }
func (p finalTestPart) Name() string    { return "synthetic" }
func (p finalTestPart) Data() io.Reader { return io.LimitReader(zeroSource{}, p.size) }

type tailSource struct{ geometrySource }

func (s tailSource) Part(i int64) pkg.Part {
	if i != int64(s.SliceCount()-1) {
		panic("replayed an acknowledged part")
	}
	return finalTestPart{int(i), s.size - i*s.width}
}
func TestFinalPartReplaysNeitherLegacyNorAdaptiveAcknowledgments(t *testing.T) {
	const size int64 = 49150705091
	for _, width := range []int64{pkg.SliceSize, 50 << 20} {
		s := tailSource{geometrySource{&staticUpload{parentID: "p", name: "f"}, size, width}}
		count := s.SliceCount()
		cp := UploadCheckpoint{UploadID: "retained-session", Parent: "p", MD5: s.MD5(), Parts: count - 1}
		if width != pkg.SliceSize {
			cp.PlanVersion = 1
			cp.SourceBytes = size
			cp.SourceName = "f"
			cp.Scope = "/person"
			cp.SliceBytes = width
			cp.Completed = count - 1
			cp.Parts = -1
		}
		var srv *httptest.Server
		var puts, commits, saves int
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/keepUserSession.action":
				fmt.Fprint(w, "{}")
			case "/person/getMultiUploadUrls":
				p := decryptUploadParams(t, r.URL.Query().Get("params"), "personal-secret-0123456789")
				if p.Get("uploadFileId") != cp.UploadID || !strings.HasPrefix(p.Get("partInfo"), fmt.Sprintf("%d-", count)) {
					t.Errorf("invalid part request %v", p)
				}
				fmt.Fprintf(w, `{"code":"SUCCESS","uploadUrls":{"partNumber_%d":{"requestURL":%q,"requestHeader":"Content-Type=application/octet-stream"}}}`, count, srv.URL+"/tail")
			case "/tail":
				puts++
				if n, err := io.Copy(io.Discard, r.Body); err != nil || n != size-int64(count-1)*width {
					t.Errorf("tail size=%d err=%v", n, err)
				}
			case "/person/commitMultiUploadFile":
				commits++
				fmt.Fprint(w, `{"code":"SUCCESS"}`)
			default:
				t.Errorf("unexpected %s", r.URL.Path)
			}
		}))
		u := newUploader(newTestFamilyAPI(t, srv.URL).base, personalUpload)
		u.uploadURL = srv.URL
		u.ctx = TrackUpload(context.Background(), cp, func(next UploadCheckpoint) error {
			saves++
			if next.UploadID != cp.UploadID || next.count() != count || next.ProgressBytes(size) != size {
				t.Fatal(next)
			}
			return nil
		})
		err := u.Write(s)
		srv.Close()
		if err != nil || saves != 1 || puts != 1 || commits != 1 {
			t.Fatal(err, saves, puts, commits)
		}
	}
}

func TestWriteReaderSelectsPlanBeforeStaging(t *testing.T) {
	const size int64 = 49150705091
	legacy := UploadCheckpoint{UploadID: "id", MD5: "8D777F385D3DFEC8815D20F7496026DC", Parent: "parent", Parts: 4687}
	next := UploadCheckpoint{UploadID: "id", MD5: legacy.MD5, Parent: "parent", Parts: -1, PlanVersion: 1, Scope: "/person", SourceName: "f", SourceBytes: size, SliceBytes: 50 << 20, Completed: 937}
	for _, tc := range []struct {
		cp           UploadCheckpoint
		p            uploadProfile
		size         int64
		adaptive, ok bool
	}{
		{UploadCheckpoint{}, personalUpload, size, true, true}, {UploadCheckpoint{}, familyUpload, size, false, true},
		{UploadCheckpoint{}, personalUpload, -1, true, true}, {legacy, personalUpload, size, false, true},
		{legacy, familyUpload, size, false, true}, {next, personalUpload, size, true, true}, {next, personalUpload, -1, true, true},
		{next, familyUpload, size, false, false}, {next, personalUpload, size - 1, false, false},
	} {
		adaptive, valid := tc.cp.planFor(tc.p, "parent", "f", tc.size)
		if adaptive != tc.adaptive || valid != tc.ok {
			t.Fatal(tc, adaptive, valid)
		}
	}
}
func TestFamilyResumedQuotaPrecedesReadOrHash(t *testing.T) {
	const size int64 = 49150705091
	calls := atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "unexpected request", 500) }))
	defer srv.Close()
	f := newTestFamilyAPI(t, srv.URL)
	f.maxFileSize = 4 << 30
	raw := &staticUpload{parentID: f.root.ID(), name: "f"}
	legacy := UploadCheckpoint{UploadID: "id", Parent: raw.parentID, MD5: raw.MD5(), Parts: 400}
	wrongScope := legacy
	wrongScope.Scope = "/person"
	wrongPlan := legacy
	wrongPlan.PlanVersion = 7
	wrongParent := legacy
	wrongParent.Parent = "changed"
	tooMany := legacy
	tooMany.Parts = 4689
	for _, tc := range []struct {
		cp    UploadCheckpoint
		quota bool
	}{{UploadCheckpoint{}, true}, {legacy, true}, {wrongScope, false}, {wrongPlan, false}, {wrongParent, false}, {tooMany, false}} {
		reader := new(badLocalReader)
		ctx := TrackUpload(context.Background(), tc.cp, func(UploadCheckpoint) error { t.Fatal("unexpected save"); return nil })
		err := (&familyBackend{family: f}).Put(ctx, f.root, "f", reader, size, drive.PutOptions{})
		var limit *FamilyFileLimitError
		if errors.As(err, &limit) != tc.quota || (!tc.quota && !errors.Is(err, ErrSourceChanged)) || reader.calls != 0 || calls.Load() != 0 {
			t.Fatalf("cp=%+v calls=%d reads=%d err=%v", tc.cp, calls.Load(), reader.calls, err)
		}
		// Unknown declared length reaches the Writer only after staging; its
		// actual size must still reject before computing the full-file digest.
		u := newTestFamilyUploader(f, srv.URL)
		u.ctx = ctx
		e := u.Write(noHashSource{geometrySource{raw, size, pkg.SliceSize}})
		if errors.As(e, &limit) != tc.quota || (!tc.quota && !errors.Is(e, ErrSourceChanged)) || calls.Load() != 0 {
			t.Fatal(e)
		}
	}
}

type noHashSource struct{ geometrySource }

func (noHashSource) MD5() string { panic("quota must precede whole-file hash") }
