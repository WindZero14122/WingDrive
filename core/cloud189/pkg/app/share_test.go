package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type webTransport func(*http.Request) (*http.Response, error)

func (fn webTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func fakePortal(t *testing.T, fn func(*http.Request) string) portal {
	return portal{&http.Client{Transport: webTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "cloud.189.cn" || r.Header.Get("SessionKey") != "" {
			t.Fatal("wrong origin")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fn(r)))}, nil
	})}}
}

func TestShareURLs(t *testing.T) {
	for _, s := range []string{"https://cloud.189.cn/t/abcd1234", "https://cloud.189.cn/web/share?code=abcd1234"} {
		if linkCode(s) != "abcd1234" {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"https://cloud.189.cn.fake/t/abcd1234", "https://user@cloud.189.cn/t/abcd1234", "file:///t/abcd1234", "https://cloud.189.cn/t/abcd%2f1234"} {
		if linkCode(s) != "" {
			t.Fatal(s)
		}
	}
}
func TestPrivateLink(t *testing.T) {
	p := fakePortal(t, func(r *http.Request) string {
		q := r.URL.Query()
		if q.Get("shareType") != "3" || q.Get("expireTime") != "7" || q.Get("fileId") != "123" {
			t.Fatal("incorrect share")
		}
		return `{"res_code":0,"shareLinkList":[{"fileId":123,"url":"https://cloud.189.cn/t/abcd1234","accessCode":"8x7a"}]}`
	})
	ctx := context.Background()
	link, err := p.create(ctx, "123", 7)
	if err != nil || link.Password != "8x7a" {
		t.Fatal(err)
	}
	for _, response := range []string{`{"res_code":0}`, `{"res_code":0,"shareLinkList":[{"fileId":123,"url":"https://cloud.189.cn/t/abcd1234"}]}`, `{"res_code":1}`} {
		p := fakePortal(t, func(*http.Request) string { return response })
		if _, err := p.create(ctx, "123", 7); !errors.Is(err, ErrShareCreate) {
			t.Fatal("unconfirmed link returned")
		}
	}
}

func TestShareInspectAndSave(t *testing.T) {
	p := fakePortal(t, func(r *http.Request) string {
		if r.URL.Path == "/api/open/share/getShareInfoByCode.action" {
			return `{"res_code":0,"shareId":9007199254740993,"fileId":"456","isFolder":true,"needAccessCode":1}`
		}
		q := r.URL.Query()
		if q.Get("accessCode") != "1234" || q.Get("shareDirFileId") != "456" {
			t.Fatal("incorrect access")
		}
		if q.Get("pageNum") == "1" {
			return `{"res_code":0,"fileListAO":{"count":2,"folderList":[{"id":91,"name":"folder"}]}}`
		}
		return `{"res_code":0,"fileListAO":{"count":2,"fileList":[{"id":"92","name":"test.txt"}]}}`
	})
	ctx := context.Background()
	if _, err := p.inspect(ctx, "abcd1234", "", "-11"); err == nil {
		t.Fatal("missing password")
	}
	preview, err := p.inspect(ctx, "abcd1234", "1234", "-11")
	if err != nil || len(preview.Items) != 2 || !preview.Items[0].Dir {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/listFiles.action":
			io.WriteString(w, `{"res_code":0,"fileListAO":{"count":0}}`)
		case "/batch/createBatchTask.action":
			if r.FormValue("shareId") != "9007199254740993" || r.FormValue("type") != "SHARE_SAVE" || r.FormValue("targetFolderId") != "-11" || !strings.Contains(r.FormValue("taskInfos"), `"isFolder":1`) {
				t.Error("incorrect task")
			}
			io.WriteString(w, `{"res_code":0,"taskId":"1"}`)
		case "/batch/checkBatchTask.action":
			io.WriteString(w, `{"res_code":0,"taskStatus":4,"subTaskCount":2,"successedCount":2}`)
		default:
			t.Error("unexpected operation")
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := newTestFamilyAPI(t, server.URL).base
	if err := c.SaveShare(ctx, preview, "."); err != nil {
		t.Fatal(err)
	}
	preview.destination = "77"
	if err := c.SaveShare(ctx, preview, "."); err == nil {
		t.Fatal("destination changed")
	}
}
