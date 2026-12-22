package app

import (
	"context"
	"errors"
	"github.com/gowsp/cloud189/internal/invoker"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPortalHandoff(t *testing.T) {
	for _, tc := range []struct {
		name, target, location string
		status                 int
		want                   error
	}{
		{"success", portalURL + "/ok", "", 200, nil}, {"relative", portalURL + "/ok", "/next", 302, nil},
		{"foreign", "https://foreign.invalid", "", 200, ErrPortalRedirect},
		{"redirect", portalURL + "/ok", "https://foreign.invalid", 302, ErrPortalRedirect},
		{"loop", portalURL + "/ok", "/ok", 302, ErrPortalRedirect},
		{"unhandled redirect", portalURL + "/ok", "", 302, ErrPortalHTTP},
		{"forbidden", portalURL + "/ok", "", 403, ErrPortalHTTP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New("", "")
			c.conf.Session = &invoker.Session{LoginName: "fixture"}
			profile := 0
			calls := 0
			tr := webTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "cloud.189.cn" {
					t.Fatal("foreign request")
				}
				calls++
				status := tc.status
				body := ""
				h := make(http.Header)
				if r.URL.Path == "/api/open/user/getUserInfoForPortal.action" {
					profile++
					status = 200
					body = `{"res_code":0,"loginName":"fixture"}`
				} else if r.URL.Path == "/next" {
					status = 200
				} else if tc.location != "" {
					h.Set("Location", tc.location)
				}
				return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})
			err := c.finishPortal(context.Background(), tc.target, tr)
			if !errors.Is(err, tc.want) || c.HasPortal() != (tc.want == nil) {
				t.Fatalf("error %v", err)
			}
			if tc.want != nil && profile != 0 || tc.want == nil && profile != 1 || calls > 7 {
				t.Fatal("unexpected request flow")
			}
		})
	}
}
func TestPortalQRStages(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	expired, done := context.WithDeadline(context.Background(), time.Time{})
	defer done()
	if qrFailure(ctx, true) != ErrPortalCancelled || qrFailure(expired, true) != ErrPortalTimeout || qrFailure(context.Background(), true) != ErrPortalQRPoll || qrFailure(context.Background(), false) != ErrPortalQRInit {
		t.Fatal("incorrect stage")
	}
}
