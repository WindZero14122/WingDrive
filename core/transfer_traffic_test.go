package main

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"strings"
	"testing"
	"testing/iotest"
)

func TestTransferTrafficDeltaCountsOnlyBodyBytes(t *testing.T) {
	q := transferQueue{}
	ctx := context.Background()
	normal := &transfer{transferView: transferView{
		Key: "normal", State: "running", Done: 8128,
		transferSpec: transferSpec{Upload: true, Size: 10000},
	}}
	bulk := &transfer{BulkID: "group-one"}
	otherBulk := &transfer{BulkID: "group-two"}
	q.items = []*transfer{normal, bulk}
	poll := func(cursor string) jobDelta {
		return q.jobReply(request{Op: "jobs", Delta: true, Cursor: cursor}).(jobDelta)
	}
	initial := poll("")
	if initial.UploadBytes != 0 || initial.DownloadBytes != 0 || initial.Count != 1 {
		t.Fatalf("job progress or hidden rows affected traffic: %+v", initial)
	}
	read := func(r io.Reader) {
		t.Helper()
		if _, err := io.Copy(io.Discard, r); err != nil {
			t.Fatal(err)
		}
	}
	read(q.uploadBodyReader(ctx, normal, strings.NewReader("01234")))
	read(q.uploadBodyReader(ctx, bulk, strings.NewReader("0123456")))
	// The visible job's checkpoint starts a new progress slice, but already
	// sent bytes and a repeated body are still traffic.
	normal.sent = 0
	read(q.uploadBodyReader(ctx, normal, strings.NewReader("01234")))
	read(q.uploadBodyReader(ctx, otherBulk, strings.NewReader("012")))
	read(q.downloadBodyReader(ctx, iotest.DataErrReader(strings.NewReader("response"))))
	normal.Done = normal.Size
	normal.State = "done"
	sample := poll(initial.Cursor)
	if sample.UploadBytes != 20 || sample.DownloadBytes != 8 {
		t.Fatalf("uploaded=%d downloaded=%d, want 20/8", sample.UploadBytes, sample.DownloadBytes)
	}
	if q.traffic.bulkUpload["group-one"] != 7 || q.traffic.bulkUpload["group-two"] != 3 {
		t.Fatalf("group accounting: %#v", q.traffic.bulkUpload)
	}
	// Only a hidden bulk worker made progress. Its traffic must still be in
	// the response even though there is no visible job delta.
	read(q.uploadBodyReader(ctx, bulk, strings.NewReader("9")))
	next := poll(sample.Cursor)
	if next.UploadBytes != 21 || next.Cursor != sample.Cursor || len(next.Changes) != 0 || next.Full != nil {
		t.Fatalf("hidden traffic without a job mutation: %+v", next)
	}
	legacy, err := json.Marshal(q.jobReply(request{Op: "jobs"}))
	if err != nil || !strings.HasPrefix(string(legacy), "[") || strings.Contains(string(legacy), "UploadBytes") {
		t.Fatalf("legacy job reply changed: %s, %v", legacy, err)
	}
	fresh := (&transferQueue{}).jobReply(request{Op: "jobs", Delta: true}).(jobDelta)
	if fresh.UploadBytes != 0 || fresh.DownloadBytes != 0 {
		t.Fatal("other queue inherited traffic")
	}
}

func TestAddTransferBytesSaturates(t *testing.T) {
	if got := addTransferBytes(math.MaxInt64-1, 42); got != math.MaxInt64 {
		t.Fatalf("nonmonotonic counter %d", got)
	}
}
