package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSignedRelease(t *testing.T) {
	ctx := t.Context()
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pub := base64.StdEncoding.EncodeToString(der)
	src, dst := t.TempDir(), t.TempDir()
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(src, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const manifest = "wingdrive-update.json"
	const zip = "WingDrive-windows-x64.zip"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("data")))
	plan := updatePlan{Version: "0.10.0+17", Product: "WingDrive-windows-x64", Files: []updateFile{{"WingDrive-0.10.0-windows-x64-setup.exe", digest, 4}, {zip, digest, 4}}}
	sign := func(forge bool) {
		payload, _ := json.Marshal(plan)
		h := sha256.Sum256(payload)
		sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
		if e != nil {
			t.Fatal(e)
		}
		if forge {
			sig[0] ^= 1
		}
		envelope, _ := json.Marshal(map[string][]byte{"Payload": payload, "Signature": sig})
		write(manifest, string(envelope))
	}
	check := func(current string) (*updatePlan, error) { return checkUpdate(ctx, src, "", pub, current, nil) }
	const old = "0.9.9+99"
	sign(true)
	if _, e := check(old); !errors.Is(e, errManifest) {
		t.Fatal("forgery", e)
	}
	plan.Files[1].Name = "../bad.zip"
	sign(false)
	if _, e := check(old); !errors.Is(e, errManifest) {
		t.Fatal("path", e)
	}
	plan.Files[1].Name = zip
	sign(false)
	for _, v := range []string{"0.10.0+17", "1.0.0+1"} {
		p, e := check(v)
		if e != nil || p.Newer || len(p.Files) != 0 {
			t.Fatal("downgrade", e)
		}
	}
	p, e := check(old)
	if e != nil || !p.Newer {
		t.Fatal(e)
	}
	for _, body := range []string{"bad!", "dat", "data!"} {
		write(zip, body)
		if _, e := p.save(ctx, zip, dst); !errors.Is(e, errPackage) {
			t.Fatal(body, e)
		}
		if files, e := os.ReadDir(dst); e != nil || len(files) != 0 {
			t.Fatal("leftovers", files, e)
		}
	}
	write(zip, "data")
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := p.save(stopped, zip, dst); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e := p.save(ctx, zip, dst); e != nil {
		t.Fatal(e)
	}
	if _, e := p.save(ctx, zip, dst); !errors.Is(e, os.ErrExist) {
		t.Fatal("overwrite", e)
	}
	mux := http.NewServeMux()
	mux.Handle("/feed/", http.StripPrefix("/feed", http.FileServer(http.Dir(src))))
	mux.Handle("/redirect/", http.RedirectHandler("/feed/"+manifest, 302))
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	online := func(feed string) (*updatePlan, error) {
		return checkUpdate(ctx, "", feed, pub, old, server.Client().Transport)
	}
	for _, feed := range []string{server.URL + "/redirect/", strings.Replace(server.URL, "https:", "http:", 1) + "/feed/"} {
		if _, e := online(feed); e == nil {
			t.Fatal(feed)
		}
	}
	next, e := online(server.URL + "/feed/")
	if e != nil {
		t.Fatal(e)
	}
	if _, e := next.save(ctx, zip, t.TempDir()); e != nil {
		t.Fatal(e)
	}
}
