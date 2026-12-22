package main

import (
	"errors"
	"github.com/gowsp/cloud189/pkg/app"
	"github.com/gowsp/cloud189/pkg/drive"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUploadFailureQueueRoundTrip(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI")
	}
	item := &transfer{}
	item.Upload = true
	item.Key = strings.Repeat("a", 32)
	item.State = "failed"
	item.Local = filepath.Join(t.TempDir(), "fake.7z")
	limit := &app.FamilyFileLimitError{Size: 49150705091, Limit: 4294967296}
	if v := jobFailureMessage(item, errors.Join(drive.ErrUploadUnconfirmed, limit)); !strings.Contains(v, "未确认") {
		t.Fatal(v)
	}
	item.Error = jobFailureMessage(item, limit)
	q := &transferQueue{file: filepath.Join(t.TempDir(), "queue.dpapi"), items: []*transfer{item}}
	if err := q.save(); err != nil {
		t.Fatal(err)
	}
	next := &transferQueue{file: q.file}
	if err := next.load(); err != nil {
		t.Fatal(err)
	}
	if len(next.items) != 1 || next.items[0].State != "failed" || next.items[0].Error != limit.Error() || !strings.Contains(item.Error, "49150705091") {
		t.Fatal("lost exact safe cause")
	}
	if v := jobFailureMessage(item, errors.New("private")); strings.Contains(v, "网络") || strings.Contains(v, "private") {
		t.Fatal(v)
	}
}
