//go:build windows

package main

import (
	"context"
	"fmt"
	"github.com/gowsp/cloud189/pkg/drive"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testStatus int

func (s testStatus) Error() string   { return "SECRET status text" }
func (s testStatus) HTTPStatus() int { return int(s) }

type targetLookupFixture struct {
	receiptFixture
	status int
}

func (b *targetLookupFixture) Stat(context.Context, string) (drive.Entry, error) {
	return nil, testStatus(b.status)
}
func (b *targetLookupFixture) List(context.Context, drive.Entry, drive.FileType) ([]drive.Entry, error) {
	return nil, testStatus(b.status)
}
func TestUploadLookupStatusPersists(t *testing.T) {
	for _, tc := range []struct {
		status              int
		phase               string
		family, unconfirmed bool
	}{{429, "识别家庭云", true, false}, {503, "检查上传目标", false, false}, {429, "未确认", true, true}} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			dir := t.TempDir()
			local := filepath.Join(dir, "test.txt")
			if err := os.WriteFile(local, []byte("test"), 0600); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(local)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			item := &transfer{transferView: transferView{transferSpec: transferSpec{Upload: true, Family: "7", Local: local, Path: "folder", Size: 4}, Key: strings.Repeat("1", 32), State: "running"}, Modified: info.ModTime().UnixNano(), ReceiptPending: tc.unconfirmed, cancel: func() {}}
			q := &transferQueue{file: filepath.Join(dir, "queue.dpapi"), ctx: ctx, items: []*transfer{item}}
			cloud := &targetLookupFixture{status: tc.status}
			var incoming error
			if tc.family {
				incoming = testStatus(tc.status)
			}
			q.workDrive(context.Background(), drive.New(cloud), item, incoming)
			q2 := &transferQueue{file: q.file}
			if err = q2.load(); err != nil {
				t.Fatal(err)
			}
			got := q2.items[0].Error
			if cloud.writes != 0 || q2.items[0].State != "failed" || !strings.Contains(got, tc.phase) || !tc.unconfirmed && !strings.Contains(got, fmt.Sprintf("HTTP %d", tc.status)) || strings.Contains(got, "SECRET") {
				t.Fatal(got)
			}
		})
	}
}

var _ fs.FileInfo = receiptEntry{}
