package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPortalLive(t *testing.T) {
	if os.Getenv("WING_TEST_PORTAL") != "1" {
		t.Skip()
	}
	v := defaultVault()
	c, err := v.load()
	if err != nil {
		t.Fatal("no local session")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	raw, err := c.MarshalSession()
	var account struct{ LoginName string }
	if err != nil || json.Unmarshal(raw, &account) != nil || account.LoginName == "" || strings.Contains(account.LoginName, "*") {
		t.Fatal("no comparable account name")
	}
	defer cancel()
	shown := false
	_ = c.AuthorizePortal(ctx, func(url string) { shown = len(url) > 0; cancel() })
	if !shown || c.HasPortal() {
		t.Fatal("QR start/cancel failed")
	}
}
