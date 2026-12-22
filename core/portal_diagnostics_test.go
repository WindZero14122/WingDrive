package main

import (
	"fmt"
	"github.com/gowsp/cloud189/pkg/app"
	"strings"
	"testing"
)

func TestPortalDiagnosticWire(t *testing.T) {
	for _, tc := range []struct {
		op   string
		err  error
		code string
	}{
		{"authorizePortal", app.ErrPortalQRInit, "portal_qr_init"}, {"authorizePortal", app.ErrPortalQRPoll, "portal_qr_poll"}, {"authorizePortal", app.ErrPortalCancelled, "portal_cancelled"}, {"authorizePortal", app.ErrPortalTimeout, "portal_timeout"}, {"authorizePortal", app.ErrPortalRedirect, "portal_redirect"}, {"authorizePortal", app.ErrPortalHTTP, "portal_http"}, {"authorizePortal", app.ErrPortalProfile, "portal_profile"}, {"authorizePortal", app.ErrMismatch, "portal_account_mismatch"}, {"authorizePortal", app.ErrPortalIdentityUnavailable, "portal_identity_unavailable"}, {"recycle", app.ErrRecycle, "portal_recycle_list"}, {"addAccount", app.ErrMismatch, ""},
	} {
		code, msg := portalDiagnostic(tc.op, fmt.Errorf("private_fixture: %w", tc.err))
		if code != tc.code || code != "" && msg == "" || strings.Contains(msg, "private_fixture") {
			t.Fatal(tc.code, code)
		}
	}
}
