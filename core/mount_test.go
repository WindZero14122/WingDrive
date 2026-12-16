package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gowsp/cloud189/pkg/drive"
)

type diskEntry struct{ treeEntry }

func (d diskEntry) ModTime() time.Time { return time.Unix(1700000000, 0) }

type testDisk struct{}

func (testDisk) StatContext(_ context.Context, p string) (drive.Entry, error) {
	switch p {
	case "test":
		return diskEntry{treeEntry{name: "test", dir: true}}, nil
	case "test/资料 & a.txt":
		return diskEntry{treeEntry{name: "资料 & a.txt"}}, nil
	}
	return nil, fs.ErrNotExist
}
func (testDisk) ReadDirContext(_ context.Context, p string) ([]fs.DirEntry, error) {
	if p != "test" {
		return nil, fs.ErrNotExist
	}
	return []fs.DirEntry{diskEntry{treeEntry{name: "资料 & a.txt"}}}, nil
}
func (testDisk) OpenRange(_ context.Context, e drive.Entry, off int64) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("hello"[off:])), nil
}
func fakeDisk() *diskServer {
	return &diskServer{host: "127.0.0.1:1234", prefix: "/secret", root: "test", source: func(context.Context) (mountSource, error) { return testDisk{}, nil }}
}
func TestDiskProtocol(t *testing.T) {
	h := fakeDisk()
	for _, tc := range []struct {
		method, p, header, value string
		code                     int
		body                     string
	}{
		{"PROPFIND", "/secret/", "Depth", "1", 207, "资料 &amp; a.txt"},
		{"PROPFIND", "/secret/", "Depth", "infinity", 403, ""},
		{"GET", "/secret/资料%20%26%20a.txt", "Range", "bytes=1-3", 206, "ell"},
		{"HEAD", "/secret/资料%20%26%20a.txt", "", "", 200, ""},
		{"GET", "/secret/资料%20%26%20a.txt", "", "", 200, "hello"},
		{"GET", "/secret/资料%20%26%20a.txt", "Origin", "http://example.org", 403, ""},
		{"GET", "/secret/%2e%2e/other", "", "", 404, ""},
		{"GET", "/secret/a%5cb", "", "", 404, ""},
		{"GET", "/secret2/test", "", "", 404, ""},
		{"PUT", "/secret/test", "", "", 405, ""},
		{"DELETE", "/secret/test", "", "", 405, ""},
	} {
		req := httptest.NewRequest(tc.method, "http://"+h.host+tc.p, nil)
		if tc.header != "" {
			req.Header.Set(tc.header, tc.value)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.code || !strings.Contains(w.Body.String(), tc.body) {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
}

func TestMountedSessionPreventsAccountChanges(t *testing.T) {
	s := session{disk: &mountedDisk{Letter: "X"}}
	for _, op := range []string{"addAccount", "login", "restore", "logout", "switchAccount"} {
		if _, err := s.run(context.Background(), request{Op: op}); !errors.Is(err, errMounted) {
			t.Fatal(op, err)
		}
	}
}
