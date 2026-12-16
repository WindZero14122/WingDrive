package main

import (
	"crypto/rand"
	"encoding/hex"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestWindowsReadOnlyDrive(t *testing.T) {
	if os.Getenv("WING_TEST_MAPPING") != "1" {
		t.Skip("opt-in temporary Windows mapping")
	}
	h := fakeDisk()
	var token [24]byte
	rand.Read(token[:])
	h.prefix = "/" + hex.EncodeToString(token[:])
	srv := httptest.NewUnstartedServer(h)
	h.host = srv.Listener.Addr().String()
	srv.Start()
	defer srv.Close()
	remote := `\\127.0.0.1@` + strings.Split(h.host, ":")[1] + `\DavWWWRoot\` + h.prefix[1:]
	letters := freeLetters()
	if len(letters) == 0 {
		t.Fatal("no free drive")
	}
	letter := letters[0]
	if err := connectDisk(letter, remote); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := disconnectDisk(letter, remote, true); err != nil {
			t.Error(err)
		}
	}()
	entries, err := os.ReadDir(letter + `:\`)
	entries = slices.DeleteFunc(entries, func(e os.DirEntry) bool { return e.Name() == "." || e.Name() == ".." })
	if err != nil || len(entries) != 1 || entries[0].Name() != "资料 & a.txt" {
		t.Fatal(err, len(entries))
	}
	data, err := os.ReadFile(letter + `:\资料 & a.txt`)
	if err != nil || string(data) != "hello" {
		t.Fatal(err, len(data))
	}
	if err := disconnectDisk(letter, remote, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(freeLetters(), ""), letter) {
		t.Fatal("drive not released")
	}
}
