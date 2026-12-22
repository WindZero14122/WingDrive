package app

import (
	"context"
	"errors"
	"github.com/gowsp/cloud189/pkg/drive"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"syscall"
	"testing"
)

type forbiddenReader struct{ t *testing.T }

func (r forbiddenReader) Read([]byte) (int, error) {
	r.t.Fatal("source was read before single-file limit check")
	return 0, io.EOF
}
func TestLargeUploadEarlyFamilyLimit(t *testing.T) {
	const size int64 = 49150705091
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/family/file/getUserInfo.action" {
			t.Error("unexpected endpoint")
			http.Error(w, "no", 500)
			return
		}
		io.WriteString(w, `{"maxFilesize":4294967296}`)
	}))
	defer srv.Close()
	fam := newTestFamilyAPI(t, srv.URL)
	err := (&familyBackend{family: fam}).Put(context.Background(), fam.root, "private", forbiddenReader{t}, size, drive.PutOptions{})
	var limit *FamilyFileLimitError
	if !errors.As(err, &limit) || limit.Size != size || limit.Limit != 4294967296 || calls != 1 {
		t.Fatalf("got %v, calls %d", err, calls)
	}
	if err := newTestFamilyUploader(fam, srv.URL).validateSize(limit.Limit); err != nil {
		t.Fatal(err)
	}
}
func TestReadOnlyFamilyLimit(t *testing.T) {
	for _, tc := range []struct {
		json string
		want uint64
	}{{`{"maxFilesize":53687091200}`, 53687091200}, {`{}`, 0}, {`{"maxFilesize":0}`, 0}, {`{"maxFilesize":-1}`, 0}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/family/file/getUserInfo.action" {
				t.Error("unexpected endpoint")
			}
			io.WriteString(w, tc.json)
		}))
		fam := newTestFamilyAPI(t, srv.URL)
		got, err := fam.Space(context.Background())
		srv.Close()
		if err != nil || got.MaxFileSize != tc.want {
			t.Fatalf("%#v %v", got, err)
		}
	}
}
func TestDiagnosticUploadRejections(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{{200, `{"code":"InvalidArgument","msg":"SECRET"}`, "InvalidArgument"}, {200, `{"code":"SECRET"}`, "云端拒绝"}, {403, `{"errorCode":"SECRET","errorMsg":"PASSWORD"}`, "HTTP 403"}, {507, "SECRET", "存储不足"}, {503, "SECRET", "HTTP 503"}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) }))
		u := newTestFamilyUploader(newTestFamilyAPI(t, srv.URL), srv.URL)
		for _, endpoint := range []string{"initMultiUpload", "getMultiUploadUrls"} {
			err := u.request("POST", u.endpoint(endpoint), url.Values{}, new(initResp))
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "PASSWORD") {
				t.Fatal("wrong classification or leaked response")
			}
		}
		if tc.status != 200 {
			err := u.putPart(&staticUploadPart{data: "x"}, uploadTarget{RequestURL: srv.URL + "?token=SECRET", RequestHeader: "X=SECRET"})
			if err == nil || strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "HTTP") {
				t.Fatal("chunk status")
			}
		}
		srv.Close()
	}
}
func TestDiagnosticUploadCauses(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{{stageFailure("初始化上传", &url.Error{URL: "SECRET", Err: &net.DNSError{Name: "SECRET"}}), "域名解析"}, {stageFailure("初始化上传", context.DeadlineExceeded), "超时"}, {sourceFailure(errors.New("SECRET")), "读取本地"}, {preparationFailure(syscall.ENOSPC), "磁盘空间不足"}, {stageFailure("上传分片", errors.New("SECRET")), "未取得可识别"}} {
		if strings.Contains(tc.err.Error(), "SECRET") || !strings.Contains(tc.err.Error(), tc.want) {
			t.Fatal("wrong diagnostic")
		}
	}
}

type badLocalReader struct{ calls int }

func (r *badLocalReader) Read([]byte) (int, error) {
	r.calls++
	return 0, errors.New("SECRET source error")
}
func TestLargeUploadSufficientOrUnknownCapReadsLocalSource(t *testing.T) {
	for _, payload := range []string{`{"maxFilesize":53687091200}`, `{}`} {
		var calls int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.URL.Path != "/family/file/getUserInfo.action" {
				t.Error("unexpected request")
			}
			io.WriteString(w, payload)
		}))
		fam := newTestFamilyAPI(t, srv.URL)
		reader := new(badLocalReader)
		err := (&familyBackend{family: fam}).Put(context.Background(), fam.root, "fake", reader, 49150705091, drive.PutOptions{})
		srv.Close()
		if err == nil || reader.calls != 1 || calls != 1 || !strings.Contains(err.Error(), "读取本地") || strings.Contains(err.Error(), "SECRET") {
			t.Fatalf("wrong classification: %v, reads %d", err, reader.calls)
		}
	}
}
