package app

import (
	"context"
	"errors"
	"github.com/gowsp/cloud189/pkg/drive"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFamilyQuota200BusinessEnvelope(t *testing.T) {
	for _, tc := range []struct {
		body, expect string
		allowed      bool
	}{
		{`{"errorCode":"InvalidAccessToken","errorMsg":"SECRET","maxFilesize":99999999999}`, "InvalidAccessToken", false},
		{`{"res_code":-12,"res_message":"PASSWORD"}`, "HTTP 200", false},
		{`{"code":"SUCCESS","errorCode":"SECRET"}`, "云端拒绝", false},
		{`{"code":"0","res_code":0,"errorCode":"SUCCESS","maxFilesize":0}`, "读取本地", true},
		{`{}`, "读取本地", true},
	} {
		t.Run(tc.expect, func(t *testing.T) {
			var calls int
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/family/file/getUserInfo.action" {
					t.Error("unexpected request")
				}
				io.WriteString(w, tc.body)
			}))
			defer s.Close()
			f := newTestFamilyAPI(t, s.URL)
			reader := new(badLocalReader)
			err := (&familyBackend{family: f}).Put(context.Background(), f.root, "x", reader, 49150705091, drive.PutOptions{})
			if calls != 1 || reader.calls != 0 && !tc.allowed || reader.calls != 1 && tc.allowed || err == nil || !strings.Contains(err.Error(), tc.expect) || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "PASSWORD") {
				t.Fatalf("calls=%d reads=%d, error=%v", calls, reader.calls, err)
			}
		})
	}
}

func TestFamilyQuota403PreservesStatus(t *testing.T) {
	for _, tc := range []struct {
		name    string
		refresh error
		calls   int
		want    string
	}{{"exhaust", nil, 3, "HTTP 403"}, {"refresh", errors.New("SECRET"), 1, "刷新会话失败"}, {"cancel", context.Canceled, 1, "操作已取消"}} {
		t.Run(tc.name, func(t *testing.T) {
			var calls, refresh int
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; http.Error(w, "SECRET", 403) }))
			defer s.Close()
			f := newTestFamilyAPI(t, s.URL)
			f.base.invoker.Refresh = func(ctx context.Context) error { refresh++; return tc.refresh }
			reader := new(badLocalReader)
			err := (&familyBackend{family: f}).Put(context.Background(), f.root, "x", reader, 49150705091, drive.PutOptions{})
			if err == nil || calls != tc.calls || refresh != calls || reader.calls != 0 || !strings.Contains(err.Error(), "HTTP 403") || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "SECRET") || tc.refresh != nil && !errors.Is(err, tc.refresh) {
				t.Fatalf("calls=%d refresh=%d reads=%d err=%v", calls, refresh, reader.calls, err)
			}
		})
	}
}
