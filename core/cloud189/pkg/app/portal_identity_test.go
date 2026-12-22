package app

import (
	"context"
	"errors"
	"github.com/gowsp/cloud189/internal/invoker"
	"net/http"
	"testing"
)

func TestPortalAccountIdentityMismatchesAndMissingProof(t *testing.T) {
	for _, test := range []struct {
		name, desktop, response string
		want                    error
	}{
		{"exact", "fixture-account", `{"res_code":0,"loginName":"fixture-account"}`, nil},
		{"missing web", "fixture-account", `{"res_code":0}`, ErrPortalIdentityUnavailable},
		{"masked web", "fixture-account", `{"res_code":0,"loginName":"fixture-***"}`, ErrPortalIdentityUnavailable},
		{"missing desktop", "", `{"res_code":0,"loginName":"fixture-account"}`, ErrPortalIdentityUnavailable},
		{"masked desktop", "fixture-＊", `{"res_code":0,"loginName":"fixture-account"}`, ErrPortalIdentityUnavailable},
		{"same mask", "fixture-***", `{"res_code":0,"loginName":"fixture-***"}`, ErrPortalIdentityUnavailable},
		{"distinct", "fixture-other", `{"res_code":0,"loginName":"fixture-account"}`, ErrMismatch},
		{"no case folding", "Fixture-account", `{"res_code":0,"loginName":"fixture-account"}`, ErrMismatch},
		{"profile unavailable", "fixture-account", `{"res_code":1}`, ErrPortalProfile},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := New("", "")
			client.conf.Session = &invoker.Session{LoginName: test.desktop}
			candidate := fakePortal(t, func(r *http.Request) string {
				if r.URL.Path != "/api/open/user/getUserInfoForPortal.action" {
					t.Fatal("unexpected profile endpoint")
				}
				return test.response
			})
			for _, old := range []*http.Client{nil, {}} {
				client.web.client = old
				if err := client.confirmPortalAccount(context.Background(), candidate); !errors.Is(err, test.want) {
					t.Fatalf("expected %v, got %v", test.want, err)
				}
				if test.want == nil && client.web.client != candidate.client {
					t.Fatal("exact match did not grant authorization")
				}
				if test.want != nil && client.web.client != old {
					t.Fatal("failed validation changed authorization")
				}
				if client.conf.Session.LoginName != test.desktop {
					t.Fatal("validation changed desktop session")
				}
			}
		})
	}
}
